import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { MemoryRouter, Route, createMemoryHistory } from '@solidjs/router'
import { setLocale } from '@/i18n'
import { resetSubscriptionsStoreForTesting } from '@/stores/subscriptions'
import { resetAuthStoreForTesting } from '@/stores/auth'
import Subscriptions from '../Subscriptions'
import type { PipelineStep, Subscription } from '@/types/domain'

setLocale('zh-CN')

const hk: Subscription = {
  id: 'hk', name: 'HK', token: 'tok', sources: ['ss://p:p@1.2.3.4:8389#A'],
  pipeline: [], enabled: true, created_at: 1, updated_at: 2,
}

function json(payload: unknown) {
  return { ok: true, status: 200, text: () => Promise.resolve(JSON.stringify(payload)) }
}

describe('Subscriptions page', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    resetSubscriptionsStoreForTesting()
    resetAuthStoreForTesting()
  })

  it('keeps an added pipeline step in the operator modal', async () => {
    global.fetch = vi.fn().mockImplementation((path: string) => {
      const target = String(path)
      if (target.endsWith('/nodes')) return Promise.resolve(json({ id: 'hk', count: 1, nodes: [] }))
      return Promise.resolve(json([hk]))
    })

    render(() => (
      <MemoryRouter>
        <Route path="*" component={Subscriptions} />
      </MemoryRouter>
    ))

    await waitFor(() => expect(screen.queryAllByLabelText('编排算子 · hk').length).toBeGreaterThan(0))
    fireEvent.click(screen.getAllByLabelText('编排算子 · hk')[0])
    await waitFor(() => expect(screen.getByText('添加算子')).toBeTruthy())

    fireEvent.click(screen.getByText('添加算子'))

    await waitFor(() => expect(screen.queryAllByLabelText('移除')).toHaveLength(1))
  })

  // Stored data can name an operator this build does not know (older binary,
  // hand-edited JSON). The chain must degrade to the raw type - while known
  // steps in the same chain keep translating.
  it('shows the raw type for an unknown stored operator', async () => {
    const odd: Subscription = {
      ...hk,
      id: 'odd',
      pipeline: [{ type: 'quantum' } as unknown as PipelineStep, { type: 'filter' }],
    }
    global.fetch = vi.fn().mockImplementation((path: string) => {
      const target = String(path)
      if (target.endsWith('/nodes')) return Promise.resolve(json({ id: 'odd', count: 0, nodes: [], uris: [] }))
      return Promise.resolve(json([odd]))
    })

    render(() => (
      <MemoryRouter>
        <Route path="*" component={Subscriptions} />
      </MemoryRouter>
    ))

    await waitFor(() => {
      const chip = screen.getByText('quantum → 过滤节点')
      expect(chip).toBeTruthy()
    })
  })

  it('masks tokens on subscription cards and skips previewing disabled subscriptions', async () => {
    const secretTok = '1234567890abcdef1234567890abcdef'
    const disabled: Subscription = { ...hk, id: 'off', name: 'OffSub', token: secretTok, enabled: false }
    const fetchMock = vi.fn().mockImplementation((path: string) => {
      if (String(path).includes('/nodes')) return Promise.resolve(json({ id: 'off', count: 0, nodes: [] }))
      return Promise.resolve(json([disabled]))
    })
    global.fetch = fetchMock

    render(() => (
      <MemoryRouter>
        <Route path="*" component={Subscriptions} />
      </MemoryRouter>
    ))

    await waitFor(() => expect(screen.getByText('OffSub')).toBeTruthy())
    expect(screen.queryByText(`key: ${secretTok}`)).toBeNull()
    expect(screen.getByText('key: 12345678…cdef')).toBeTruthy()
    const nodeCalls = fetchMock.mock.calls.filter(c => String(c[0]).includes('/nodes'))
    expect(nodeCalls).toHaveLength(0)
  })

  it('opens the sources modal for ?edit=<id> once async subscription load settles', async () => {
    const gate = Promise.withResolvers<unknown>()
    global.fetch = vi.fn().mockImplementation((path: string) => {
      if (String(path).includes('/nodes')) return Promise.resolve(json({ id: 'hk', count: 0, nodes: [] }))
      if (String(path) === '/api/admin/keys') return Promise.resolve(json([]))
      return gate.promise
    })

    const history = createMemoryHistory()
    history.set({ value: '/subscriptions?edit=hk' })
    render(() => (
      <MemoryRouter history={history}>
        <Route path="/subscriptions" component={Subscriptions} />
      </MemoryRouter>
    ))

    gate.resolve(json([hk]))
    await waitFor(() => expect(screen.getByText('订阅源 · hk')).toBeTruthy())
  })
})

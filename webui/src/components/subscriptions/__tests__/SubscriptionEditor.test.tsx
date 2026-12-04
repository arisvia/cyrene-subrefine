import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@solidjs/testing-library'
import { setLocale } from '@/i18n'
import { SubscriptionEditor } from '../SubscriptionEditor'
import type { Subscription } from '@/types/domain'

setLocale('zh-CN')

const base: Subscription = {
  id: 'hk',
  name: 'HK',
  token: 'tok',
  keys: [{ id: 'k1' }],
  sources: ['ss://p:p@1.2.3.4:8389#A', 'trojan://q@5.6.7.8:443#B'],
  pipeline: [],
  enabled: true,
  created_at: 1,
  updated_at: 2,
}

describe('SubscriptionEditor', () => {
  it('keeps a pipeline step after adding it', () => {
    render(() => (
      <SubscriptionEditor
        open
        initial={base}
        knownIds={['hk']}
        saving={false}
        onClose={() => {}}
        onSubmit={() => {}}
      />
    ))
    expect(screen.queryAllByLabelText('移除')).toHaveLength(0)

    fireEvent.click(screen.getByText('添加算子'))

    expect(screen.queryAllByLabelText('移除')).toHaveLength(1)
  })

  it('toggles single sources and strict mode and blocks saving with zero active sources', () => {
    const onSubmit = vi.fn()
    render(() => (
      <SubscriptionEditor
        open
        initial={base}
        knownIds={['hk']}
        saving={false}
        onClose={() => {}}
        onSubmit={onSubmit}
      />
    ))

    // Pause source #2 and enable strict failure handling.
    fireEvent.click(screen.getByRole('switch', { name: 'trojan://q@5.6.7.8:443#B' }))
    fireEvent.click(screen.getByRole('switch', { name: '严格校验所有启用源' }))
    fireEvent.click(screen.getByRole('button', { name: '保存' }))

    expect(onSubmit).toHaveBeenCalledTimes(1)
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      sources: ['ss://p:p@1.2.3.4:8389#A', 'trojan://q@5.6.7.8:443#B'],
      disabled_sources: ['trojan://q@5.6.7.8:443#B'],
      strict_sources: true,
    })

    // Pausing the remaining source triggers validation and skips submit.
    onSubmit.mockClear()
    fireEvent.click(screen.getByRole('switch', { name: 'ss://p:p@1.2.3.4:8389#A' }))
    fireEvent.click(screen.getByRole('button', { name: '保存' }))
    expect(onSubmit).not.toHaveBeenCalled()
    expect(screen.getByText('至少保持一条订阅源处于启用状态')).toBeTruthy()
  })
})

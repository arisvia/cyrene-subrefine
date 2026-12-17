import { beforeEach, describe, expect, it, vi } from 'vitest'
import { resetKeysStoreForTesting, useKeysStore } from '../keys'

function json(payload: unknown) {
  return { ok: true, status: 200, text: () => Promise.resolve(JSON.stringify(payload)) }
}

const attached = [{ id: 'k1', name: 'me', token: 'tok', in_use: ['firefly'] }]
const detached = [{ id: 'k1', name: 'me', token: 'tok', in_use: [] }]

describe('keys store', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    resetKeysStoreForTesting()
  })

  // in_use is derived server-side from subscription key references, so any
  // attach/detach has to refetch. A plain load() after the first one returns
  // the stale list, which is what made the checkbox look unresponsive.
  it('refetches on a forced load instead of returning the cached list', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(json(attached))
    global.fetch = fetchMock

    const store = useKeysStore()
    await store.load()
    expect(store.keys()[0].in_use).toEqual(['firefly'])

    fetchMock.mockResolvedValueOnce(json(detached))
    await store.load(true)
    expect(store.keys()[0].in_use).toEqual([])
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('serves a repeated plain load from cache', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json(attached))
    global.fetch = fetchMock

    const store = useKeysStore()
    await store.load()
    await store.load()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('refetches on plain load after invalidate()', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(json(attached))
    global.fetch = fetchMock

    const store = useKeysStore()
    await store.load()
    store.invalidate()

    fetchMock.mockResolvedValueOnce(json(detached))
    await store.load()
    expect(store.keys()[0].in_use).toEqual([])
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})

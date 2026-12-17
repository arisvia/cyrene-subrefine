import { createRoot, createSignal } from 'solid-js'
import { api, apiDelete, apiPost } from '@/lib/api'
import { useSubscriptionsStore } from './subscriptions'
import type { AdminKey } from '@/types/domain'

export interface KeysStore {
  keys: () => AdminKey[]
  loading: () => boolean
  error: () => string
  byId: (id: string) => AdminKey | undefined
  load: (force?: boolean) => Promise<void>
  invalidate: () => void
  create: (name: string, token?: string) => Promise<AdminKey | null>
  update: (id: string, patch: { name?: string; token?: string }) => Promise<AdminKey | null>
  remove: (id: string, cascade?: boolean) => Promise<boolean>
  /** Drop all credential-bearing state (logout / revoked session). */
  clear: () => void
}

function createKeysStore(): KeysStore {
  const [keys, setKeys] = createSignal<AdminKey[]>([])
  const [loading, setLoading] = createSignal(false)
  const [loaded, setLoaded] = createSignal(false)
  const [error, setError] = createSignal('')
  let storeEpoch = 0
  let inFlight: Promise<void> | null = null

  async function load(force = false) {
    if (loaded() && !force) return
    if (inFlight && !force) return inFlight
    const epoch = storeEpoch
    const run = (async () => {
      setLoading(true)
      setError('')
      try {
        const list = await api<AdminKey[]>('/api/admin/keys')
        if (epoch !== storeEpoch) return
        setKeys(list)
        setLoaded(true)
      } catch (err) {
        if (epoch !== storeEpoch) return
        setError(err instanceof Error ? err.message : 'keys load failed')
      } finally {
        if (epoch === storeEpoch) setLoading(false)
      }
    })()
    inFlight = run
    return run.finally(() => {
      if (inFlight === run) inFlight = null
    })
  }

  async function create(name: string, token?: string) {
    try {
      const created = await apiPost<AdminKey>('/api/admin/keys', { name, token: token ?? '' })
      setKeys(prev => [...prev, created])
      return created
    } catch {
      return null
    }
  }

  async function update(id: string, patch: { name?: string; token?: string }) {
    try {
      const next = await api<AdminKey>(`/api/admin/keys/${id}`, { method: 'PUT', body: patch })
      setKeys(prev => prev.map(k => (k.id === id ? next : k)))
      // Token rotation updates mirrored primary tokens on attaching subscriptions.
      if (patch.token !== undefined) {
        useSubscriptionsStore().invalidate()
      }
      return next
    } catch {
      return null
    }
  }

  async function remove(id: string, cascade = false) {
    try {
      await apiDelete(`/api/admin/keys/${id}${cascade ? '?cascade=1' : ''}`)
      setKeys(prev => prev.filter(k => k.id !== id))
      if (cascade) {
        // Server detaches the key and may auto-issue a fresh Default key.
        useSubscriptionsStore().invalidate()
        await load(true)
      }
      return true
    } catch {
      return false
    }
  }

  function invalidate() {
    storeEpoch++
    inFlight = null
    setLoaded(false)
  }

  function clear() {
    storeEpoch++
    inFlight = null
    setLoaded(false)
    setKeys([])
    setError('')
  }

  return { keys, loading, error, byId: id => keys().find(k => k.id === id), load, invalidate, create, update, remove, clear }
}

let store: KeysStore | undefined

export function useKeysStore(): KeysStore {
  if (!store) store = createRoot(createKeysStore)
  return store
}

export function resetKeysStoreForTesting(): void {
  store = undefined
}

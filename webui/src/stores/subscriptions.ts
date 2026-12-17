import { createRoot, createSignal, createMemo, untrack, type Accessor } from 'solid-js'
import { api, apiDelete, apiPost } from '@/lib/api'
import type { NodePreview, PipelineCompare, ProxyNode, SourceInfo, Subscription, SubscriptionInfo } from '@/types/domain'
import { useKeysStore } from './keys'

export interface PreviewState {
  loading: boolean
  error: string
  nodes: ProxyNode[]
  /** Share URIs index-aligned with nodes, from the /nodes response. */
  uris: string[]
  /** Stable identities index-aligned with nodes, for per-key blacklists. */
  ids: string[]
  /** Merged account metadata (expiry/traffic); null when none reported. */
  info: SubscriptionInfo | null
  /** Per-source account breakdown. */
  sources: SourceInfo[]
  /** Pipeline before/after comparison summary. */
  compare: PipelineCompare | null
}

const EMPTY_PREVIEW: PreviewState = { loading: false, error: '', nodes: [], uris: [], ids: [], info: null, sources: [], compare: null }

export interface SubscriptionsStore {
  subs: Accessor<Subscription[]>
  loading: Accessor<boolean>
  error: Accessor<string>
  byId: (id: string) => Subscription | undefined
  preview: (id: string) => PreviewState
  load: (force?: boolean) => Promise<void>
  invalidate: () => void
  save: (sub: Subscription) => Promise<boolean>
  remove: (id: string) => Promise<boolean>
  runPreview: (id: string, force?: boolean) => Promise<void>
  warmPreviews: (list?: Subscription[]) => Promise<void>
  totals: Accessor<{ subs: number; enabled: number; sources: number; operators: number }>
  /** Drop all credential-bearing state (logout / revoked session). */
  clear: () => void
}

function createSubscriptionsStore(): SubscriptionsStore {
  const [subs, setSubs] = createSignal<Subscription[]>([])
  const [loading, setLoading] = createSignal(false)
  const [error, setError] = createSignal('')
  const [previews, setPreviews] = createSignal<Record<string, PreviewState>>({})

  const inFlight = new Map<string, { promise: Promise<void>; forced: boolean; gen: number }>()
  const previewGen = new Map<string, number>()
  let storeEpoch = 0
  let loaded = false

  // The overview fans previews out across every subscription at once; cap the
  // upstream work in the store so any caller gets the same protection and a
  // big list never opens one connection per row.
  const MAX_CONCURRENT_PREVIEWS = 2
  let activePreviews = 0
  const previewQueue: Array<() => void> = []

  function acquireSlot(): Promise<void> {
    if (activePreviews < MAX_CONCURRENT_PREVIEWS) {
      activePreviews++
      return Promise.resolve()
    }
    return new Promise<void>(res => previewQueue.push(res))
  }

  function releaseSlot() {
    const next = previewQueue.shift()
    // Hand-off keeps the count: the waiter inherits this slot.
    if (next) next()
    else activePreviews--
  }

  const byId = (id: string) => subs().find(s => s.id === id)
  const preview = (id: string): PreviewState => previews()[id] ?? EMPTY_PREVIEW

  const totals = createMemo(() => {
    const list = subs()
    return {
      subs: list.length,
      enabled: list.filter(s => s.enabled).length,
      sources: list.reduce((n, s) => n + (s.sources?.length ?? 0), 0),
      operators: list.reduce((n, s) => n + (s.pipeline?.length ?? 0), 0),
    }
  })

  async function load(force = false) {
    if (loaded && !force) return
    const epoch = storeEpoch
    setLoading(true)
    setError('')
    try {
      const list = await api<Subscription[]>('/api/admin/subscriptions')
      if (epoch !== storeEpoch) return
      setSubs(Array.isArray(list) ? list : [])
      loaded = true
    } catch (err) {
      if (epoch !== storeEpoch) return
      setError(err instanceof Error ? err.message : 'load failed')
    } finally {
      setLoading(false)
    }
  }

  function invalidate() {
    storeEpoch++
    inFlight.clear()
    setPreviews({})
    loaded = false
    if (untrack(subs).length > 0) {
      void load(true)
    }
  }

  async function save(sub: Subscription): Promise<boolean> {
    try {
      await apiPost('/api/admin/subscriptions', sub)
      // Any definition change invalidates the node cache server-side; bump the
      // epoch so in-flight pre-edit previews cannot repopulate stale nodes.
      storeEpoch++
      inFlight.clear()
      setPreviews({})
      useKeysStore().invalidate()
      await load(true)
      return true
    } catch {
      return false // the api layer already surfaced the failure as a toast
    }
  }

  async function remove(id: string): Promise<boolean> {
    try {
      await apiDelete(`/api/admin/subscriptions/${encodeURIComponent(id)}`)
      previewGen.set(id, (previewGen.get(id) ?? 0) + 1)
      inFlight.delete(id)
      const next = { ...previews() }
      delete next[id]
      setPreviews(next)
      useKeysStore().invalidate()
      await load(true)
      return true
    } catch {
      return false
    }
  }

  async function runPreview(id: string, force = false) {
    // Callers trigger this from createEffect, so nothing here may leave a
    // tracked read of `previews` behind: writing it would re-run the effect
    // that just read it, recursing until the stack dies.
    const existing = untrack(() => preview(id))
    if (!force && !existing.error && existing.nodes.length) return
    // Coalesce duplicate non-forced or duplicate forced calls, but never let a
    // force-refresh ride an older non-forced in-flight request.
    const pending = inFlight.get(id)
    if (pending && (!force || pending.forced)) return pending.promise

    const epoch = storeEpoch
    const gen = (previewGen.get(id) ?? 0) + 1
    previewGen.set(id, gen)
    setPreviews(p => ({ ...p, [id]: { ...(p[id] ?? EMPTY_PREVIEW), loading: true, error: '' } }))
    const promise = (async () => {
      await acquireSlot()
      try {
        const res = await api<NodePreview>(
          `/api/admin/subscriptions/${encodeURIComponent(id)}/nodes${force ? '?refresh=1' : ''}`,
          { silent: true },
        )
        if (epoch !== storeEpoch || previewGen.get(id) !== gen) return
        setPreviews(p => ({ ...p, [id]: {
          loading: false, error: '',
          nodes: res.nodes ?? [], uris: res.uris ?? [], ids: res.ids ?? [],
          info: res.userinfo ?? null, sources: res.sources ?? [], compare: res.compare ?? null,
        } }))
      } catch (err) {
        if (epoch !== storeEpoch || previewGen.get(id) !== gen) return
        const msg = err instanceof Error ? err.message : 'preview failed'
        setPreviews(p => ({ ...p, [id]: { loading: false, error: msg, nodes: [], uris: [], ids: [], info: null, sources: [], compare: null } }))
      } finally {
        releaseSlot()
        if (inFlight.get(id)?.gen === gen) {
          inFlight.delete(id)
        }
      }
    })()
    inFlight.set(id, { promise, forced: force, gen })
    return promise
  }

  // Logout must not leave delivery tokens and node credentials resident in
  // memory, and the loaded latch must reset so the next login refetches.
  function clear() {
    storeEpoch++
    inFlight.clear()
    setSubs([])
    setPreviews({})
    setError('')
    loaded = false
  }

  async function warmPreviews(list: Subscription[] = subs()) {
    const queue = list.filter(s => s.enabled)
    const workers = Array.from({ length: Math.min(4, queue.length) }, async () => {
      while (queue.length) {
        const next = queue.shift()
        if (next) await runPreview(next.id)
      }
    })
    await Promise.all(workers)
  }

  return { subs, loading, error, byId, preview, load, invalidate, save, remove, runPreview, warmPreviews, totals, clear }
}

let store: SubscriptionsStore | undefined

export function useSubscriptionsStore(): SubscriptionsStore {
  if (!store) store = createRoot(createSubscriptionsStore)
  return store
}

export function resetSubscriptionsStoreForTesting(): void {
  store = undefined
}

import { type Component, For, Show, createEffect, createMemo, createSignal, on, onMount } from 'solid-js'
import { useSearchParams } from '@solidjs/router'
import { useI18n } from '@/i18n'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import {
  Badge, Button, Card, Empty, Input, PageHeader, Skeleton,
  IconSparkles, IconSearch,
  modal, toast,
} from 'cyrene-ui'
import type { DeliveryTarget } from '@/lib/sublinks'
import { SourcesModal } from '@/components/subscriptions/SourcesModal'
import { PipelineModal } from '@/components/subscriptions/PipelineModal'
import { KeysModal } from '@/components/subscriptions/KeysModal'
import { SubscriptionCard } from '@/components/subscriptions/SubscriptionCard'
import { DeliveryModal } from '@/components/subscriptions/DeliveryModal'
import { NodePreviewModal } from '@/components/subscriptions/NodePreviewModal'
import type { Subscription } from '@/types/domain'

const Subscriptions: Component = () => {
  const { t } = useI18n()
  const store = useSubscriptionsStore()
  const [params, setParams] = useSearchParams<{ new?: string; edit?: string }>()

  // Three independent editors, one per concern: upstream sources, operator
  // chain, delivery keys. Each carries the other two fields through untouched,
  // so saving one never rewrites the others.
  const [sourcesOpen, setSourcesOpen] = createSignal(false)
  const [sourcesTarget, setSourcesTarget] = createSignal<Subscription | null>(null)
  const [pipelineTarget, setPipelineTarget] = createSignal<Subscription | null>(null)
  const [keysTarget, setKeysTarget] = createSignal<Subscription | null>(null)
  const [saving, setSaving] = createSignal(false)
  const [query, setQuery] = createSignal('')
  const [previewId, setPreviewId] = createSignal('')
  const [delivery, setDelivery] = createSignal<{ sub: Subscription; target: DeliveryTarget } | null>(null)

  onMount(() => {
    void store.load()
    if (params.new !== undefined) openCreate()
  })

  // Open ?edit=<id> once subscriptions finish loading (e.g. deep-link from Home).
  createEffect(() => {
    const editId = params.edit
    if (!editId || sourcesOpen()) return
    if (store.byId(editId)) openSources(editId)
  })

  // Account status (expiry/traffic) rides the node preview; fan it out once
  // per loaded list. on() keeps the handler untracked so resolved previews
  // never re-trigger this loop, and the store caps upstream concurrency.
  createEffect(on(() => store.subs(), list => {
    void store.warmPreviews(list)
  }))

  const closeOverlays = () => {
    setSourcesOpen(false)
    setSourcesTarget(null)
    setPipelineTarget(null)
    setKeysTarget(null)
    setPreviewId('')
    if (params.new !== undefined || params.edit) setParams({})
  }

  const openCreate = () => {
    setSourcesTarget(null)
    setSourcesOpen(true)
  }

  const openSources = (id: string) => {
    const sub = store.byId(id)
    if (!sub) return
    setSourcesTarget(sub)
    setSourcesOpen(true)
  }

  const openPipeline = (id: string) => {
    const sub = store.byId(id)
    if (sub) setPipelineTarget(sub)
  }

  const openKeys = (id: string) => {
    const sub = store.byId(id)
    if (sub) setKeysTarget(sub)
  }

  const filtered = createMemo(() => {
    const q = query().trim().toLowerCase()
    const list = store.subs()
    if (!q) return list
    return list.filter(s =>
      `${s.id} ${s.name} ${(s.sources ?? []).join(' ')}`.toLowerCase().includes(q))
  })

  const submit = async (sub: Subscription) => {
    setSaving(true)
    const ok = await store.save(sub)
    setSaving(false)
    if (!ok) return
    toast.success(t('subs.saved'))
    closeOverlays()
    // Warm the preview so the card shows real node counts immediately.
    if (sub.enabled) void store.runPreview(sub.id, true)
  }

  const remove = async (sub: Subscription) => {
    const ok = await modal.confirm({
      title: t('common.confirmDelete'),
      message: t('subs.deleteConfirm', { name: sub.name || sub.id }),
      variant: 'danger',
    })
    if (!ok) return
    if (await store.remove(sub.id)) toast.success(t('subs.deleted'))
  }

  const toggleEnabled = async (sub: Subscription) => {
    if (await store.save({ ...sub, enabled: !sub.enabled })) {
      toast.success(sub.enabled ? t('common.disabled') : t('common.enabled'))
    }
  }

  const previewState = createMemo(() => (previewId() ? store.preview(previewId()) : { loading: false, error: '', nodes: [], uris: [], ids: [], info: null, sources: [], compare: null }))

  return (
    <>
      {/* Modals stay OUTSIDE the stagger div: space-y margins would shift fixed overlays. */}
      <div class="space-y-5 stagger">
      <PageHeader
        title={t('subs.title')}
        subtitle={t('subs.subtitle')}
        badge={<Badge tone="indigo">{store.subs().length}</Badge>}
        actions={
          <div class="flex items-center gap-2">
            <div class="relative">
              <Input
                size="sm"
                class="pl-8 w-52"
                ariaLabel={t('subs.searchPlaceholder')}
                placeholder={t('subs.searchPlaceholder')}
                value={query()}
                onInput={setQuery}
              />
              <span class="absolute left-2.5 top-1/2 -translate-y-1/2 text-faint pointer-events-none">
                <IconSearch size={14} />
              </span>
            </div>
            <Button size="sm" variant="primary" onClick={openCreate}>
              <IconSparkles size={14} />
              {t('subs.create')}
            </Button>
          </div>
        }
      />

      <Show when={store.loading() && !store.subs().length} fallback={
        <Show when={!store.error()} fallback={
          <Card class="p-6"><Empty title={t('common.loadFailed')} description={store.error()} action={
            <Button size="sm" variant="secondary" onClick={() => store.load(true)}>{t('common.retry')}</Button>
          } /></Card>
        }>
          <Show when={filtered().length} fallback={
            <Card class="p-8">
              <Empty
                title={query() ? t('subs.noMatch') : t('subs.emptyTitle')}
                description={query() ? undefined : t('subs.emptyDesc')}
                action={query() ? undefined : (
                  <Button size="sm" variant="primary" onClick={openCreate}><IconSparkles size={14} />{t('subs.create')}</Button>
                )}
              />
            </Card>
          }>
            <div class="space-y-3">
              <For each={filtered()}>
                {sub => (
                  <SubscriptionCard
                    sub={sub}
                    onPreview={id => { setPreviewId(id); void store.runPreview(id) }}
                    onSources={openSources}
                    onPipeline={openPipeline}
                    onKeys={openKeys}
                    onToggleEnabled={toggleEnabled}
                    onRemove={remove}
                    onDelivery={(s, target) => setDelivery({ sub: s, target })}
                  />
                )}
              </For>
            </div>
          </Show>
        </Show>
      }>
        <div class="space-y-3" role="status" aria-busy="true" aria-label={t('common.loading')}>
          <For each={[0, 1, 2]}>{() => <Skeleton class="h-28 w-full" />}</For>
        </div>
      </Show>
      </div>

      <SourcesModal
        open={sourcesOpen()}
        initial={sourcesTarget()}
        knownIds={store.subs().map(s => s.id)}
        saving={saving()}
        onClose={closeOverlays}
        onSubmit={submit}
      />

      <PipelineModal
        open={!!pipelineTarget()}
        sub={pipelineTarget()}
        saving={saving()}
        onClose={closeOverlays}
        onSubmit={submit}
      />

      <KeysModal
        open={!!keysTarget()}
        sub={keysTarget()}
        saving={saving()}
        onClose={closeOverlays}
        onSubmit={submit}
      />

      <Show when={previewId()}>
        <NodePreviewModal
          open={!!previewId()}
          id={previewId()}
          loading={previewState().loading}
          error={previewState().error}
          nodes={previewState().nodes}
          uris={previewState().uris}
          ids={previewState().ids}
          compare={previewState().compare}
          onClose={() => setPreviewId('')}
          onRefresh={() => void store.runPreview(previewId(), true)}
        />
      </Show>

      <DeliveryModal
        sub={delivery()?.sub ?? null}
        initialTarget={delivery()?.target ?? 'sing-box'}
        onClose={() => setDelivery(null)}
      />
    </>
  )
}

export default Subscriptions

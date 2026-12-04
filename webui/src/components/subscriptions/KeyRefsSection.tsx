import { type Component, For, Index, Show, createMemo } from 'solid-js'
import { useI18n } from '@/i18n'
import { useKeysStore } from '@/stores/keys'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { maskKey } from '@/lib/format'
import { Button, Checkbox } from 'cyrene-ui'

export interface KeyRefsSectionProps {
  subId: string
  editing: boolean
  refIds: string[]
  disabledById: Record<string, string[]>
  expandedRef: string | null
  onToggleExpand: (refId: string) => void
  onCopyLink: (refId: string) => void
  onDetach: (refId: string) => void
  onToggleNode: (refId: string, identity: string, on: boolean) => void
}

interface KeyRefCardProps {
  subId: string
  refId: string
  editing: boolean
  canDetach: boolean
  disabled: string[]
  expanded: boolean
  onToggleExpand: () => void
  onCopyLink: () => void
  onDetach: () => void
  onToggleNode: (identity: string, on: boolean) => void
}

const KeyRefCard: Component<KeyRefCardProps> = props => {
  const { t } = useI18n()
  const keysPool = useKeysStore()
  const subs = useSubscriptionsStore()

  const key = () => keysPool.byId(props.refId)
  const preview = () => subs.preview(props.subId)
  const stale = createMemo(() => {
    const p = preview()
    if (p.loading || p.error || !p.ids.length) return 0
    const known = new Set(p.ids)
    return props.disabled.filter(d => !known.has(d)).length
  })

  return (
    <div class="rounded-control border border-glass-border/60 bg-surface/40 p-2.5 space-y-2">
      <div class="flex flex-wrap items-center gap-2">
        <span class="text-sm font-medium text-foreground">{key()?.name ?? props.refId}</span>
        <Show when={key()}>
          <span class="text-xs font-mono text-faint">{maskKey(key()!.token)}</span>
        </Show>
        <span class="ml-auto flex items-center gap-3 text-xs">
          <Show when={props.editing && key()}>
            <button type="button" class="text-accent hover:underline" onClick={props.onCopyLink}>
              {t('subs.copyKeyLink')}
            </button>
          </Show>
          <button
            type="button"
            class="text-muted hover:text-foreground"
            onClick={props.onToggleExpand}
          >
            {t('subs.keyNodes')}
            <Show when={props.disabled.length}>
              <span class="text-warning"> · {t('subs.keyOffCount', { count: props.disabled.length })}</span>
            </Show>
          </button>
          <Show when={props.canDetach}>
            <Button size="sm" variant="ghost" onClick={props.onDetach}>{t('subs.detachKey')}</Button>
          </Show>
        </span>
      </div>
      <Show when={props.expanded}>
        <Show when={props.editing} fallback={
          <div class="border-t border-glass-border/50 pt-2 text-xs text-faint">{t('subs.keyNodesNeedSave')}</div>
        }>
          <div class="space-y-1.5 border-t border-glass-border/50 pt-2">
            <div class="text-2xs text-faint">{t('subs.keyNodesHint')}</div>
            <Show when={preview().loading}>
              <div class="text-xs text-faint">{t('preview.loading')}</div>
            </Show>
            <Show when={!preview().loading && preview().error}>
              <div class="text-xs text-danger">{preview().error}</div>
            </Show>
            <Show when={!preview().loading && !preview().error && !preview().nodes.length}>
              <div class="text-xs text-faint">{t('preview.emptyAll')}</div>
            </Show>
            <div class="max-h-56 space-y-1.5 overflow-y-auto pr-1">
              <Index each={preview().nodes}>
                {(node, idx) => {
                  const nodeId = () => preview().ids[idx] ?? ''
                  return (
                    <Checkbox
                      checked={nodeId() !== '' && !props.disabled.includes(nodeId())}
                      onChange={v => props.onToggleNode(nodeId(), v)}
                      label={
                        <span class="text-xs">
                          <span class="text-foreground">{node().tag}</span>{' '}
                          <span class="text-faint">({node().type})</span>
                        </span>
                      }
                    />
                  )
                }}
              </Index>
            </div>
            <Show when={stale() > 0}>
              <div class="text-2xs text-faint">{t('subs.keyStale', { count: stale() })}</div>
            </Show>
          </div>
        </Show>
      </Show>
    </div>
  )
}

export const KeyRefsSection: Component<KeyRefsSectionProps> = props => {
  const { t } = useI18n()

  return (
    <>
      <Show when={!props.refIds.length}>
        <div class="text-xs text-warning">{t('subs.noKeysYet')}</div>
      </Show>
      <div class="space-y-2.5">
        <For each={props.refIds}>
          {refId => (
            <KeyRefCard
              subId={props.subId}
              refId={refId}
              editing={props.editing}
              canDetach={props.refIds.length > 1}
              disabled={props.disabledById[refId] ?? []}
              expanded={props.expandedRef === refId}
              onToggleExpand={() => props.onToggleExpand(refId)}
              onCopyLink={() => props.onCopyLink(refId)}
              onDetach={() => props.onDetach(refId)}
              onToggleNode={(identity, on) => props.onToggleNode(refId, identity, on)}
            />
          )}
        </For>
      </div>
    </>
  )
}

import { type Component, For, Show, createMemo, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import {
  Badge, Button, Empty, IconButton, Input, Modal, Segmented, Skeleton,
  IconClipboard, IconRotateCcw, toast, copyToClipboard,
} from 'cyrene-ui'
import { PROTOCOL_LABELS, PROTOCOL_TONES, type PipelineCompare, type ProxyNode } from '@/types/domain'

export interface NodePreviewModalProps {
  open: boolean
  id: string
  loading: boolean
  error: string
  nodes: ProxyNode[]
  /** Share URIs index-aligned with nodes; missing entries fall back to JSON. */
  uris?: string[]
  /** Node identities index-aligned with nodes for exact rename matching. */
  ids?: string[]
  /** Pipeline before/after diff metadata when returned by the backend. */
  compare?: PipelineCompare | null
  onClose: () => void
  onRefresh: () => void
}

type PreviewView = 'final' | 'compare'

/** Live view of what a subscription actually serves: sources + pipeline output. */
export const NodePreviewModal: Component<NodePreviewModalProps> = props => {
  const { t } = useI18n()
  const [query, setQuery] = createSignal('')
  const [view, setView] = createSignal<PreviewView>('final')

  const renamedMap = createMemo(() => {
    const byID = new Map<string, string>()
    const byTag = new Map<string, string>()
    for (const r of props.compare?.renamed ?? []) {
      if (r.id) byID.set(r.id, r.before)
      byTag.set(`${r.type}|${r.after}`, r.before)
    }
    return { byID, byTag }
  })

  const visible = createMemo(() => {
    const q = query().trim().toLowerCase()
    const map = renamedMap()
    const pairs = props.nodes.map((node, i) => {
      const nodeId = props.ids?.[i]
      const beforeTag = (nodeId ? map.byID.get(nodeId) : undefined) ?? map.byTag.get(`${node.type}|${node.tag}`)
      return {
        node,
        uri: props.uris?.[i] ?? '',
        beforeTag,
      }
    })
    if (!q) return pairs
    return pairs.filter(({ node, beforeTag }) =>
      `${node.tag} ${beforeTag ?? ''} ${node.type} ${node.server} ${node.port}`.toLowerCase().includes(q))
  })

  const filteredRenamed = createMemo(() => {
    const q = query().trim().toLowerCase()
    const list = props.compare?.renamed ?? []
    if (!q) return list
    return list.filter(item => `${item.before} ${item.after} ${item.type}`.toLowerCase().includes(q))
  })

  const filteredDropped = createMemo(() => {
    const q = query().trim().toLowerCase()
    const list = props.compare?.dropped ?? []
    if (!q) return list
    return list.filter(item => `${item.tag} ${item.type} ${item.server} ${item.port} ${item.reason}`.toLowerCase().includes(q))
  })

  const mix = createMemo(() => {
    const counts = new Map<string, number>()
    for (const n of props.nodes) counts.set(n.type, (counts.get(n.type) ?? 0) + 1)
    return [...counts.entries()].sort((a, b) => b[1] - a[1])
  })

  const hasDiff = createMemo(() =>
    (props.compare?.renamed?.length ?? 0) > 0 || (props.compare?.dropped?.length ?? 0) > 0)

  return (
    <Modal
      open={props.open}
      onClose={props.onClose}
      size="2xl"
      title={t('preview.title', { id: props.id })}
      footer={
        <div class="flex items-center justify-between gap-3 w-full">
          <span class="text-xs text-faint tabular-nums">{t('preview.total', { count: props.nodes.length })}</span>
          <div class="flex items-center gap-2">
            <Button size="sm" variant="secondary" onClick={props.onRefresh}>
              <IconRotateCcw size={13} />
              {t('subs.refreshCache')}
            </Button>
            <Button size="sm" onClick={props.onClose}>{t('common.close')}</Button>
          </div>
        </div>
      }
    >
      <div class="space-y-3">
        <Show when={props.compare}>
          {cmp => (
            <div class="rounded-xl bg-surface-inset/70 border border-subtle/60 px-3 py-2.5 space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span class="font-medium text-foreground tabular-nums">
                  {t('preview.compareSummary', { raw: cmp().raw_count, final: cmp().final_count })}
                </span>
                <div class="flex items-center gap-1.5">
                  <Show when={(cmp().renamed?.length ?? 0) > 0}>
                    <Badge tone="blue">{t('preview.renamedBadge', { count: cmp().renamed!.length })}</Badge>
                  </Show>
                  <Show when={(cmp().dropped?.length ?? 0) > 0}>
                    <Badge tone="amber">{t('preview.droppedBadge', { count: cmp().dropped!.length })}</Badge>
                  </Show>
                </div>
              </div>
              <Show when={(cmp().steps ?? []).length > 0}>
                <div class="flex flex-wrap items-center gap-1.5">
                  <For each={cmp().steps}>
                    {st => (
                      <span class="inline-flex items-center gap-1 rounded-md bg-surface-inset px-2 py-0.5 text-2xs font-mono text-muted border border-subtle/50">
                        <span>#{st.index + 1}</span>
                        <span>{t(`pipeline.type.${st.type}` as Parameters<typeof t>[0]) || st.type}</span>
                        <span class="text-foreground tabular-nums">{st.in}→{st.out}</span>
                      </span>
                    )}
                  </For>
                </div>
              </Show>
            </div>
          )}
        </Show>

        <div class="flex flex-wrap items-center gap-2">
          <Show when={hasDiff()}>
            <Segmented
              size="sm"
              value={view()}
              onChange={setView}
              options={[
                { value: 'final', label: t('preview.viewFinal') },
                { value: 'compare', label: t('preview.viewCompare') },
              ]}
            />
          </Show>
          <For each={mix()}>
            {([proto, count]) => (
              <Badge tone={(PROTOCOL_TONES[proto as keyof typeof PROTOCOL_TONES] ?? 'gray')}>
                {PROTOCOL_LABELS[proto as keyof typeof PROTOCOL_LABELS] ?? proto} · {count}
              </Badge>
            )}
          </For>
          <div class="ml-auto w-56 max-w-full">
            <Input size="sm" ariaLabel={t('preview.searchPlaceholder')} placeholder={t('preview.searchPlaceholder')}
              value={query()} onInput={setQuery} />
          </div>
        </div>

        <Show when={props.loading}>
          <div class="space-y-2" role="status" aria-busy="true" aria-label={t('preview.loading')}>
            <For each={[0, 1, 2, 3]}>{() => <Skeleton class="h-12 w-full" />}</For>
          </div>
        </Show>

        <Show when={!props.loading && props.error}>
          <Empty title={t('preview.failed', { reason: props.error })} />
        </Show>

        <Show when={!props.loading && !props.error}>
          <Show
            when={view() === 'final'}
            fallback={
              <div class="space-y-4">
                <Show when={filteredRenamed().length > 0}>
                  <div class="space-y-1.5">
                    <div class="text-xs font-medium text-muted">{t('preview.renamedSection')}</div>
                    <For each={filteredRenamed()}>
                      {item => (
                        <div class="flex items-center justify-between gap-3 rounded-control border border-glass-border bg-surface-inset/50 px-3 py-2 text-xs">
                          <div class="min-w-0 flex-1 space-y-0.5">
                            <div class="truncate text-faint line-through">{item.before}</div>
                            <div class="truncate font-medium text-foreground">{item.after}</div>
                          </div>
                          <Badge tone={PROTOCOL_TONES[item.type] ?? 'gray'}>{item.type}</Badge>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>

                <Show when={filteredDropped().length > 0}>
                  <div class="space-y-1.5">
                    <div class="text-xs font-medium text-muted">{t('preview.droppedSection')}</div>
                    <For each={filteredDropped()}>
                      {item => (
                        <div class="flex items-center justify-between gap-3 rounded-control border border-glass-border bg-surface-inset/50 px-3 py-2 text-xs">
                          <div class="min-w-0 flex-1">
                            <div class="truncate font-medium text-foreground">{item.tag}</div>
                            <div class="truncate text-2xs text-faint font-mono">{item.server}:{item.port}</div>
                          </div>
                          <div class="flex items-center gap-1.5 shrink-0">
                            <Badge tone={PROTOCOL_TONES[item.type] ?? 'gray'}>{item.type}</Badge>
                            <Badge tone={item.reason === 'duplicate' ? 'purple' : 'amber'}>
                              #{item.step_index + 1} · {item.reason === 'duplicate' ? t('preview.reasonDuplicate') : t('preview.reasonFilter')}
                            </Badge>
                          </div>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>

                <Show when={!filteredRenamed().length && !filteredDropped().length}>
                  <Empty title={t('preview.compareEmpty')} />
                </Show>
              </div>
            }
          >
            <Show when={visible().length} fallback={
              <Empty title={props.nodes.length ? t('preview.empty') : t('preview.emptyAll')} />
            }>
              <div class="space-y-1.5">
                <For each={visible()}>
                  {({ node, uri, beforeTag }) => (
                    <div class="flex items-center gap-3 rounded-control border border-glass-border bg-surface-inset/50 px-3 py-2">
                      <div class="min-w-0 flex-1">
                        <div class="truncate text-sm font-medium text-foreground">{node.tag}</div>
                        <Show when={beforeTag}>
                          <div class="truncate text-2xs text-faint">{t('preview.originalTag')}: {beforeTag}</div>
                        </Show>
                        <div class="truncate text-2xs text-faint font-mono">
                          {node.server}:{node.port}
                          <Show when={node.path}> · {node.path}</Show>
                          <Show when={node.network && node.network !== 'tcp'}> · {node.network}</Show>
                        </div>
                      </div>
                      <div class="flex items-center gap-1.5 shrink-0">
                        <Badge tone={PROTOCOL_TONES[node.type] ?? 'gray'}>{node.type}</Badge>
                        <Show when={node.security && node.security !== 'none'}>
                          <Badge tone="blue">{node.security}</Badge>
                        </Show>
                        <Show when={node.flow}>
                          <Badge tone="violet">{node.flow}</Badge>
                        </Show>
                        <Show when={node.fingerprint}>
                          <span title={t('preview.fingerprint')}><Badge tone="cyan">{node.fingerprint}</Badge></span>
                        </Show>
                        <Show when={node.detour}>
                          <Badge tone="pink">↗ {node.detour}</Badge>
                        </Show>
                        <IconButton size="sm" aria-label={t('common.copy')} title={node.tag}
                          onClick={async () => {
                            // The real shareable URI when the server could encode
                            // this node; the raw JSON is only a fallback.
                            const payload = uri || JSON.stringify(node, null, 2)
                            if (await copyToClipboard(payload)) toast.success(t('common.copied'))
                          }}>
                          <IconClipboard size={13} />
                        </IconButton>
                      </div>
                    </div>
                  )}
                </For>
              </div>
            </Show>
          </Show>
        </Show>
      </div>
    </Modal>
  )
}

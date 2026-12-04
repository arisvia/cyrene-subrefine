import { type Component, For, Show, createEffect, createMemo, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import {
  Alert, Badge, Button, Checkbox, FormField, IconButton, Input, Modal, Select, Switch, Textarea,
  IconCode, IconPlus, IconTrash, copyToClipboard, toast,
} from 'cyrene-ui'
import { formatBytes, formatExpiry, maskKey } from '@/lib/format'
import { deliveryUrl } from '@/lib/sublinks'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { useKeysStore } from '@/stores/keys'
import { PipelineEditor } from './PipelineEditor'
import type { PipelineStep, SourceInfo, SubKeyRef, Subscription } from '@/types/domain'

// Mirrors storage.ValidateID (`^[A-Za-z0-9_-]{1,64}$`) — keep the two in sync.
const ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/

export interface SubscriptionEditorProps {
  open: boolean
  /** null → create mode; a subscription → edit mode (ID is immutable). */
  initial: Subscription | null
  knownIds: string[]
  saving: boolean
  onClose: () => void
  onSubmit: (sub: Subscription) => void
}

function emptyDraft(): Subscription {
  return { id: '', name: '', token: '', sources: [], pipeline: [], enabled: true, created_at: 0, updated_at: 0 }
}

function cleanPipelineForSave(steps: PipelineStep[]): PipelineStep[] {
  return steps.map(step => {
    if (step.type !== 'sort') return step
    const patterns = (step.sort_patterns ?? []).map(p => p.trim()).filter(Boolean)
    return {
      ...step,
      sort_patterns: step.by === 'regex' && patterns.length ? patterns : undefined,
    }
  })
}

export const SubscriptionEditor: Component<SubscriptionEditorProps> = props => {
  const { t } = useI18n()
  const subs = useSubscriptionsStore()
  const keysPool = useKeysStore()
  const [draft, setDraft] = createSignal<Subscription>(emptyDraft())
  const [sourceList, setSourceList] = createSignal<string[]>([])
  const [disabledSources, setDisabledSources] = createSignal<string[]>([])
  const [newSourceInput, setNewSourceInput] = createSignal('')
  const [batchMode, setBatchMode] = createSignal(false)
  const [sourcesText, setSourcesText] = createSignal('')
  const [strictSources, setStrictSources] = createSignal(false)
  const [pipeline, setPipeline] = createSignal<PipelineStep[]>([])
  const [touched, setTouched] = createSignal(false)
  // Attached global keys (references only); credentials live on the Keys page.
  const [refs, setRefs] = createSignal<SubKeyRef[]>([])
  const [expandedRef, setExpandedRef] = createSignal<string | null>(null)

  createEffect(() => {
    if (!props.open) return
    const src = props.initial ?? emptyDraft()
    const list = [...(src.sources ?? [])]
    setDraft({ ...src })
    setSourceList(list)
    setDisabledSources([...(src.disabled_sources ?? [])])
    setSourcesText(list.join('\n'))
    setNewSourceInput('')
    setBatchMode(false)
    setStrictSources(Boolean(src.strict_sources))
    setPipeline((src.pipeline ?? []).map(s => ({ ...s })))
    setRefs((src.keys ?? []).map(r => ({ id: r.id, disabled: [...(r.disabled ?? [])] })))
    setExpandedRef(null)
    setTouched(false)
    void keysPool.load()
  })

  // Expanding a key's node list needs the preview; the store dedupes and
  // single-flights it, so calling on every expand is cheap.
  createEffect(() => {
    if (expandedRef() !== null && props.initial?.enabled) void subs.runPreview(props.initial.id)
  })

  const attachable = createMemo(() =>
    keysPool.keys().filter(k => !refs().some(r => r.id === k.id)))

  const attachKey = (id: string) => {
    if (!id) return
    setRefs(prev => [...prev, { id, disabled: [] }])
  }

  const detachKey = (id: string) => {
    setRefs(prev => prev.filter(r => r.id !== id))
    if (expandedRef() === id) setExpandedRef(null)
  }

  const toggleNode = (refId: string, identity: string, on: boolean) =>
    setRefs(prev => prev.map(r => {
      if (r.id !== refId) return r
      const cur = r.disabled ?? []
      return { ...r, disabled: on ? cur.filter(d => d !== identity) : [...cur, identity] }
    }))

  const copyRefLink = async (refId: string) => {
    const id = props.initial?.id ?? draft().id.trim()
    const token = keysPool.byId(refId)?.token
    if (!id || !token) return
    if (await copyToClipboard(deliveryUrl(id, token, 'uri'))) {
      toast.success(t('subs.linkCopied', { target: keysPool.byId(refId)!.name }))
    }
  }

  const syncFromText = (raw: string) => {
    setSourcesText(raw)
    const next = raw.split('\n').map(s => s.trim()).filter(Boolean)
    setSourceList(next)
    setDisabledSources(prev => prev.filter(d => next.includes(d)))
  }

  const switchSourceMode = (toBatch: boolean) => {
    if (toBatch) {
      setSourcesText(sourceList().join('\n'))
    }
    setBatchMode(toBatch)
  }

  const addSource = () => {
    const val = newSourceInput().trim()
    if (!val) return
    if (!sourceList().includes(val)) {
      const next = [...sourceList(), val]
      setSourceList(next)
      setSourcesText(next.join('\n'))
    }
    setNewSourceInput('')
  }

  const updateSourceAt = (idx: number, val: string) => {
    const old = sourceList()[idx]
    const next = sourceList().map((s, i) => (i === idx ? val : s))
    setSourceList(next)
    setSourcesText(next.join('\n'))
    if (old && old !== val) {
      setDisabledSources(prev => prev.map(d => (d === old ? val : d)))
    }
  }

  const removeSourceAt = (idx: number) => {
    const target = sourceList()[idx]
    const next = sourceList().filter((_, i) => i !== idx)
    setSourceList(next)
    setSourcesText(next.join('\n'))
    if (target) setDisabledSources(prev => prev.filter(d => d !== target))
  }

  const toggleSourceEnabled = (src: string, enabled: boolean) => {
    setDisabledSources(prev => {
      const set = new Set(prev)
      if (enabled) set.delete(src)
      else set.add(src)
      return [...set]
    })
  }

  const editing = () => !!props.initial
  const sources = createMemo(() => sourceList().map(s => s.trim()).filter(Boolean))
  const normalizedDisabled = createMemo(() => disabledSources().map(d => d.trim()).filter(Boolean))
  const activeSources = createMemo(() => sources().filter(s => !normalizedDisabled().includes(s)))

  const previewSources = createMemo<SourceInfo[]>(() =>
    editing() ? (subs.preview(props.initial!.id).sources ?? []) : [])

  const problems = createMemo(() => {
    const out: string[] = []
    const d = draft()
    if (!d.id.trim()) out.push(t('subs.idRequired'))
    else if (!ID_PATTERN.test(d.id.trim())) out.push(t('subs.idPattern'))
    if (!refs().length) out.push(t('subs.keysRequired'))
    if (!sources().length) out.push(t('subs.sourcesRequired'))
    else if (!activeSources().length) out.push(t('subs.activeSourceRequired'))
    return out
  })

  const overwrites = createMemo(() =>
    !editing() && !!draft().id.trim() && props.knownIds.includes(draft().id.trim()))

  const submit = () => {
    setTouched(true)
    if (problems().length) return
    const cleanSources = sources()
    const cleanDisabled = normalizedDisabled().filter(d => cleanSources.includes(d))
    props.onSubmit({
      ...draft(),
      id: draft().id.trim(),
      name: draft().name.trim() || draft().id.trim(),
      // References only; the server re-syncs the mirrored primary token.
      keys: refs().map(r => ({ id: r.id, disabled: (r.disabled ?? []).filter(Boolean) })),
      token: keysPool.byId(refs()[0]?.id ?? '')?.token ?? draft().token.trim(),
      sources: cleanSources,
      disabled_sources: cleanDisabled.length ? cleanDisabled : undefined,
      strict_sources: strictSources() || undefined,
      user_agent: draft().user_agent?.trim() || undefined,
      pipeline: cleanPipelineForSave(pipeline()),
    })
  }

  return (
    <Modal
      open={props.open}
      onClose={props.onClose}
      size="2xl"
      title={editing() ? t('subs.editTitle', { id: props.initial!.id }) : t('subs.createTitle')}
      footer={
        <div class="flex items-center justify-between gap-3 w-full">
          <span class="text-xs text-faint">{t('subs.pipelineHint')}</span>
          <div class="flex items-center gap-2">
            <Button size="sm" variant="ghost" onClick={props.onClose}>{t('common.cancel')}</Button>
            <Button size="sm" variant="primary" loading={props.saving} disabled={touched() && problems().length > 0} onClick={submit}>
              {t('common.save')}
            </Button>
          </div>
        </div>
      }
    >
      <div class="space-y-4">
        <Show when={touched() && problems().length}>
          <Alert variant="danger">
            <ul class="list-disc pl-4 space-y-0.5">
              {problems().map(msg => <li>{msg}</li>)}
            </ul>
          </Alert>
        </Show>

        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <FormField label={t('common.id')}>
            <Input
              value={draft().id}
              disabled={editing()}
              placeholder="all-in-one"
              ariaLabel={t('common.id')}
              onInput={v => setDraft({ ...draft(), id: v })}
            />
          </FormField>
          <FormField label={t('common.name')}>
            <Input
              value={draft().name}
              placeholder={draft().id || t('common.name')}
              ariaLabel={t('common.name')}
              onInput={v => setDraft({ ...draft(), name: v })}
            />
          </FormField>
          <FormField label={t('subs.status')}>
            <div class="flex items-center gap-3 h-9">
              <Switch
                ariaLabel={t('subs.status')}
                checked={draft().enabled}
                onChange={v => setDraft({ ...draft(), enabled: v })}
              />
              <span class="text-sm text-muted">{draft().enabled ? t('common.enabled') : t('common.disabled')}</span>
            </div>
          </FormField>
        </div>

        <Show when={overwrites()}>
          <Alert variant="warning">{t('subs.idConflict')}</Alert>
        </Show>

        <div class="rounded-control border border-glass-border bg-surface-inset/40 p-3 space-y-3">
          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="text-sm font-medium text-foreground">{t('subs.keys')}</div>
              <div class="text-xs text-faint">{t('subs.keysHint')}</div>
            </div>
            <div class="w-52 shrink-0">
              <Select
                size="sm"
                value=""
                options={[
                  { value: '', label: attachable().length ? t('subs.attachKey') : t('subs.noAttachable') },
                  ...attachable().map(k => ({ value: k.id, label: k.name })),
                ]}
                onChange={attachKey}
                ariaLabel={t('subs.attachKey')}
                disabled={!attachable().length}
              />
            </div>
          </div>
          <Show when={!refs().length}>
            <div class="text-xs text-warning">{t('subs.noKeysYet')}</div>
          </Show>
          <div class="space-y-2.5">
            <For each={refs()}>
              {r => {
                const key = () => keysPool.byId(r.id)
                const stale = createMemo(() => {
                  const p = subs.preview(props.initial?.id ?? '')
                  if (p.loading || p.error || !p.ids.length) return 0
                  const known = new Set(p.ids)
                  return (r.disabled ?? []).filter(d => !known.has(d)).length
                })
                return (
                  <div class="rounded-control border border-glass-border/60 bg-surface/40 p-2.5 space-y-2">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-sm font-medium text-foreground">{key()?.name ?? r.id}</span>
                      <Show when={key()}>
                        <span class="text-xs font-mono text-faint">{maskKey(key()!.token)}</span>
                      </Show>
                      <span class="ml-auto flex items-center gap-3 text-xs">
                        <Show when={editing() && key()}>
                          <button type="button" class="text-accent hover:underline" onClick={() => void copyRefLink(r.id)}>
                            {t('subs.copyKeyLink')}
                          </button>
                        </Show>
                        <button
                          type="button"
                          class="text-muted hover:text-foreground"
                          onClick={() => setExpandedRef(expandedRef() === r.id ? null : r.id)}
                        >
                          {t('subs.keyNodes')}
                          <Show when={(r.disabled ?? []).length}>
                            <span class="text-warning"> · {t('subs.keyOffCount', { count: (r.disabled ?? []).length })}</span>
                          </Show>
                        </button>
                        <Show when={refs().length > 1}>
                          <Button size="sm" variant="ghost" onClick={() => detachKey(r.id)}>{t('subs.detachKey')}</Button>
                        </Show>
                      </span>
                    </div>
                    <Show when={expandedRef() === r.id}>
                      <Show when={editing()} fallback={
                        <div class="border-t border-glass-border/50 pt-2 text-xs text-faint">{t('subs.keyNodesNeedSave')}</div>
                      }>
                        {(() => {
                          const p = subs.preview(props.initial!.id)
                          return (
                            <div class="space-y-1.5 border-t border-glass-border/50 pt-2">
                              <div class="text-2xs text-faint">{t('subs.keyNodesHint')}</div>
                              <Show when={p.loading}>
                                <div class="text-xs text-faint">{t('preview.loading')}</div>
                              </Show>
                              <Show when={!p.loading && p.error}>
                                <div class="text-xs text-danger">{p.error}</div>
                              </Show>
                              <Show when={!p.loading && !p.error && !p.nodes.length}>
                                <div class="text-xs text-faint">{t('preview.emptyAll')}</div>
                              </Show>
                              <div class="max-h-56 space-y-1.5 overflow-y-auto pr-1">
                                <For each={p.nodes.map((n, idx) => ({ tag: n.tag, type: n.type, id: p.ids[idx] ?? '' }))}>
                                  {item => (
                                    <Checkbox
                                      checked={item.id !== '' && !(r.disabled ?? []).includes(item.id)}
                                      onChange={v => toggleNode(r.id, item.id, v)}
                                      label={
                                        <span class="text-xs">
                                          <span class="text-foreground">{item.tag}</span>{' '}
                                          <span class="text-faint">({item.type})</span>
                                        </span>
                                      }
                                    />
                                  )}
                                </For>
                              </div>
                              <Show when={stale() > 0}>
                                <div class="text-2xs text-faint">{t('subs.keyStale', { count: stale() })}</div>
                              </Show>
                            </div>
                          )
                        })()}
                      </Show>
                    </Show>
                  </div>
                )
              }}
            </For>
          </div>
        </div>

        <div class="rounded-control border border-glass-border bg-surface-inset/40 p-3 space-y-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <span class="text-sm font-medium text-foreground">{t('subs.sources')}</span>
                <Badge tone="gray">{t('subs.sourcesCount', { count: sources().length })}</Badge>
              </div>
              <div class="text-xs text-faint">{t('subs.sourcesHint')}</div>
            </div>
            <Button size="sm" variant="secondary" onClick={() => switchSourceMode(!batchMode())}>
              <IconCode size={13} />
              {batchMode() ? t('subs.sourcesListMode') : t('subs.sourcesBatchMode')}
            </Button>
          </div>

          <Show
            when={!batchMode()}
            fallback={
              <Textarea
                rows={5}
                class="font-mono text-xs leading-relaxed resize-y"
                value={sourcesText()}
                placeholder={'https://airport.example.com/api/v1/client/subscribe?token=xxx\nvless://uuid@host:443?security=reality#self-hosted'}
                ariaLabel={t('subs.sources')}
                onInput={syncFromText}
              />
            }
          >
            <div class="flex gap-2">
              <Input
                size="sm"
                class="flex-1 font-mono text-xs"
                value={newSourceInput()}
                placeholder={t('subs.addSourcePlaceholder')}
                ariaLabel={t('subs.addSource')}
                onInput={setNewSourceInput}
                onKeyDown={e => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    addSource()
                  }
                }}
              />
              <Button size="sm" variant="secondary" disabled={!newSourceInput().trim()} onClick={addSource}>
                <IconPlus size={13} />
                {t('subs.addSource')}
              </Button>
            </div>

            <Show when={sourceList().length > 0}>
              <div class="space-y-1.5">
                <For each={sourceList()}>
                  {(src, idx) => {
                    const isEnabled = () => !disabledSources().includes(src)
                    const info = () => previewSources()[idx()]
                    return (
                      <div class={`flex flex-wrap items-center gap-2 rounded-control border px-2.5 py-2 transition-colors ${
                        isEnabled()
                          ? 'border-glass-border/70 bg-surface/40'
                          : 'border-glass-border/40 bg-surface-inset/30 opacity-65'
                      }`}>
                        <Switch
                          ariaLabel={src}
                          checked={isEnabled()}
                          onChange={on => toggleSourceEnabled(src, on)}
                        />
                        <div class="min-w-0 flex-1">
                          <Input
                            size="sm"
                            class="w-full font-mono text-xs"
                            ariaLabel={`${t('subs.sources')} #${idx() + 1}`}
                            value={src}
                            onInput={v => updateSourceAt(idx(), v)}
                          />
                        </div>
                        <Show when={info()}>
                          {si => (
                            <Show when={!si().disabled} fallback={<Badge tone="gray">{t('common.disabled')}</Badge>}>
                              <Show when={!si().error} fallback={
                                <span title={si().error}><Badge tone="red">{t('common.loadFailed')}</Badge></span>
                              }>
                                <Badge tone="green">{t('subs.nodeCount', { count: si().nodes ?? 0 })}</Badge>
                              </Show>
                            </Show>
                          )}
                        </Show>
                        <IconButton
                          size="sm"
                          class="hover:text-danger shrink-0"
                          aria-label={t('common.delete')}
                          onClick={() => removeSourceAt(idx())}
                        >
                          <IconTrash size={14} />
                        </IconButton>
                      </div>
                    )
                  }}
                </For>
              </div>
            </Show>
          </Show>

          <div class="flex items-center justify-between gap-3 border-t border-glass-border/50 pt-2.5">
            <div class="min-w-0">
              <div class="text-xs font-medium text-foreground">{t('subs.strictSourcesTitle')}</div>
              <div class="text-2xs text-faint">{t('subs.strictSourcesHint')}</div>
            </div>
            <Switch
              ariaLabel={t('subs.strictSourcesTitle')}
              checked={strictSources()}
              onChange={setStrictSources}
            />
          </div>
        </div>

        <FormField label={t('subs.userAgent')} hint={t('subs.userAgentHint')}>
          <Input
            size="sm"
            class="font-mono text-xs"
            value={draft().user_agent ?? ''}
            placeholder={t('subs.userAgentPlaceholder')}
            ariaLabel={t('subs.userAgent')}
            onInput={v => setDraft({ ...draft(), user_agent: v })}
          />
        </FormField>

        <Show when={editing() && previewSources().some(s => s.reported || s.error)}>
          <div class="rounded-control border border-glass-border/60 bg-surface-inset/30 p-2.5 space-y-1">
            <div class="text-xs text-muted">{t('subs.sourceInfo')}</div>
            <For each={previewSources().filter(s => s.reported || s.error)}>
              {s => {
                const used = (s.upload ?? 0) + (s.download ?? 0)
                return (
                  <div class="flex items-baseline justify-between gap-2 text-2xs font-mono">
                    <span class="truncate text-faint" title={s.source}>{s.source.replace(/^https?:\/\//, '').slice(0, 42)}</span>
                    <Show when={!s.error} fallback={
                      <span class="shrink-0 truncate max-w-64 text-danger" title={s.error}>{s.error}</span>
                    }>
                      <span class="shrink-0 text-muted">
                        <Show when={s.expire}>{t('subs.expires')} {formatExpiry(s.expire)}</Show>
                        {' '}
                        <Show when={(s.total ?? 0) > 0} fallback={
                          <Show when={used > 0}>{t('subs.trafficUsed')} {formatBytes(used)}</Show>
                        }>
                          {t('subs.trafficLeft')} {formatBytes((s.total ?? 0) - used)} / {formatBytes(s.total)}
                        </Show>
                      </span>
                    </Show>
                  </div>
                )
              }}
            </For>
          </div>
        </Show>

        <div class="rounded-control border border-glass-border bg-surface-inset/40 p-3">
          <PipelineEditor steps={pipeline()} onChange={setPipeline} />
        </div>
      </div>
    </Modal>
  )
}

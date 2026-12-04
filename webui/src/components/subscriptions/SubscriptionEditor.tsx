import { type Component, For, Show, createEffect, createMemo, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import {
  Alert, Button, FormField, Input, Modal, Select, Switch,
  copyToClipboard, toast,
} from 'cyrene-ui'
import { deliveryUrl } from '@/lib/sublinks'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { useKeysStore } from '@/stores/keys'
import { PipelineEditor } from './PipelineEditor'
import { KeyRefsSection } from './KeyRefsSection'
import { type SourceRow, SourcesSection } from './SourcesSection'
import { AccountUsageSummary } from './AccountUsageSummary'
import type { PipelineStep, SourceInfo, Subscription } from '@/types/domain'

let nextSourceUid = 1
function createSourceRow(url: string, enabled = true): SourceRow {
  const [getUrl, setUrl] = createSignal(url)
  const [getEnabled, setEnabled] = createSignal(enabled)
  return { uid: nextSourceUid++, url: getUrl, setUrl, enabled: getEnabled, setEnabled }
}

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
  const [sourceRows, setSourceRows] = createSignal<SourceRow[]>([])
  const [strictSources, setStrictSources] = createSignal(false)
  const [pipeline, setPipeline] = createSignal<PipelineStep[]>([])
  const [touched, setTouched] = createSignal(false)
  // Attached global keys (references only); credentials live on the Keys page.
  const [refIds, setRefIds] = createSignal<string[]>([])
  const [disabledByKey, setDisabledByKey] = createSignal<Record<string, string[]>>({})
  const [expandedRef, setExpandedRef] = createSignal<string | null>(null)

  createEffect(() => {
    if (!props.open) return
    const src = props.initial ?? emptyDraft()
    const disabledSet = new Set((src.disabled_sources ?? []).map(d => d.trim()).filter(Boolean))
    setDraft({ ...src })
    setSourceRows((src.sources ?? []).map(s => createSourceRow(s, !disabledSet.has(s.trim()))))
    setStrictSources(Boolean(src.strict_sources))
    setPipeline((src.pipeline ?? []).map(s => ({ ...s })))
    const nextIds: string[] = []
    const nextDisabled: Record<string, string[]> = {}
    for (const r of src.keys ?? []) {
      nextIds.push(r.id)
      nextDisabled[r.id] = [...(r.disabled ?? [])]
    }
    setRefIds(nextIds)
    setDisabledByKey(nextDisabled)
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
    keysPool.keys().filter(k => !refIds().includes(k.id)))

  const attachKey = (id: string) => {
    if (!id || refIds().includes(id)) return
    setRefIds(prev => [...prev, id])
    setDisabledByKey(prev => ({ ...prev, [id]: prev[id] ?? [] }))
  }

  const detachKey = (id: string) => {
    setRefIds(prev => prev.filter(r => r !== id))
    setDisabledByKey(prev => {
      const { [id]: _, ...rest } = prev
      return rest
    })
    if (expandedRef() === id) setExpandedRef(null)
  }

  const toggleNode = (refId: string, identity: string, on: boolean) =>
    setDisabledByKey(prev => {
      const cur = prev[refId] ?? []
      return {
        ...prev,
        [refId]: on ? cur.filter(d => d !== identity) : [...cur, identity],
      }
    })

  const copyRefLink = async (refId: string) => {
    const id = props.initial?.id ?? draft().id.trim()
    const token = keysPool.byId(refId)?.token
    if (!id || !token) return
    if (await copyToClipboard(deliveryUrl(id, token, 'uri'))) {
      toast.success(t('subs.linkCopied', { target: keysPool.byId(refId)!.name }))
    }
  }

  const addSource = (val: string) => {
    if (sourceRows().some(r => r.url().trim() === val)) return
    setSourceRows(prev => [...prev, createSourceRow(val, true)])
  }

  const removeSourceRow = (uid: number) => {
    setSourceRows(prev => prev.filter(r => r.uid !== uid))
  }

  const syncBatchSources = (raw: string) => {
    const disabledSet = new Set(
      sourceRows().filter(r => !r.enabled()).map(r => r.url().trim()).filter(Boolean),
    )
    const next = raw.split('\n').map(s => s.trim()).filter(Boolean)
    setSourceRows(next.map(url => createSourceRow(url, !disabledSet.has(url))))
  }

  const editing = () => !!props.initial
  const sources = createMemo(() => sourceRows().map(r => r.url().trim()).filter(Boolean))
  const disabledSources = createMemo(() =>
    sourceRows().filter(r => !r.enabled()).map(r => r.url().trim()).filter(Boolean))
  const activeSources = createMemo(() =>
    sourceRows().filter(r => r.enabled() && r.url().trim() !== '').map(r => r.url().trim()))

  const previewSources = createMemo<SourceInfo[]>(() =>
    editing() ? (subs.preview(props.initial!.id).sources ?? []) : [])

  const problems = createMemo(() => {
    const out: string[] = []
    const d = draft()
    if (!d.id.trim()) out.push(t('subs.idRequired'))
    else if (!ID_PATTERN.test(d.id.trim())) out.push(t('subs.idPattern'))
    if (!refIds().length) out.push(t('subs.keysRequired'))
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
    const cleanDisabled = [...new Set(disabledSources())].filter(d => cleanSources.includes(d))
    props.onSubmit({
      ...draft(),
      id: draft().id.trim(),
      name: draft().name.trim() || draft().id.trim(),
      // References only; the server re-syncs the mirrored primary token.
      keys: refIds().map(id => ({ id, disabled: (disabledByKey()[id] ?? []).filter(Boolean) })),
      token: keysPool.byId(refIds()[0] ?? '')?.token ?? draft().token.trim(),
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
          <KeyRefsSection
            subId={props.initial?.id ?? ''}
            editing={editing()}
            refIds={refIds()}
            disabledById={disabledByKey()}
            expandedRef={expandedRef()}
            onToggleExpand={id => setExpandedRef(expandedRef() === id ? null : id)}
            onCopyLink={id => void copyRefLink(id)}
            onDetach={detachKey}
            onToggleNode={toggleNode}
          />
        </div>

        <SourcesSection
          rows={sourceRows()}
          totalCount={sources().length}
          strictSources={strictSources()}
          previewSources={previewSources()}
          onAdd={addSource}
          onRemove={removeSourceRow}
          onSyncBatch={syncBatchSources}
          onStrictChange={setStrictSources}
        />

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
              {s => (
                <div class="flex items-baseline justify-between gap-2 text-2xs font-mono">
                  <span class="truncate text-faint" title={s.source}>{s.source.replace(/^https?:\/\//, '').slice(0, 42)}</span>
                  <Show when={!s.error} fallback={
                    <span class="shrink-0 truncate max-w-64 text-danger" title={s.error}>{s.error}</span>
                  }>
                    <AccountUsageSummary info={s} inline />
                  </Show>
                </div>
              )}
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

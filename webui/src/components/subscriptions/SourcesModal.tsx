import { type Component, For, Show, createEffect, createMemo, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import { Alert, Button, FormField, Input, Modal, Switch } from 'cyrene-ui'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { type SourceRow, SourcesSection } from './SourcesSection'
import { AccountUsageSummary } from './AccountUsageSummary'
import type { SourceInfo, Subscription } from '@/types/domain'

let nextSourceUid = 1
function createSourceRow(url: string, enabled = true): SourceRow {
  const [getUrl, setUrl] = createSignal(url)
  const [getEnabled, setEnabled] = createSignal(enabled)
  return { uid: nextSourceUid++, url: getUrl, setUrl, enabled: getEnabled, setEnabled }
}

// Mirrors storage.ValidateID (`^[A-Za-z0-9_-]{1,64}$`) — keep the two in sync.
const ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/

export interface SourcesModalProps {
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

/**
 * Upstream side of a subscription: identity, enabled flag, and the source
 * list. Pipeline and delivery keys live in their own modals — saving here
 * carries the current values of those fields through untouched, so editing a
 * source never rewrites someone else's pipeline or key attachments.
 */
export const SourcesModal: Component<SourcesModalProps> = props => {
  const { t } = useI18n()
  const subs = useSubscriptionsStore()
  const [draft, setDraft] = createSignal<Subscription>(emptyDraft())
  const [sourceRows, setSourceRows] = createSignal<SourceRow[]>([])
  const [strictSources, setStrictSources] = createSignal(false)
  const [touched, setTouched] = createSignal(false)

  createEffect(() => {
    if (!props.open) return
    const src = props.initial ?? emptyDraft()
    const disabledSet = new Set((src.disabled_sources ?? []).map(d => d.trim()).filter(Boolean))
    setDraft({ ...src })
    setSourceRows((src.sources ?? []).map(s => createSourceRow(s, !disabledSet.has(s.trim()))))
    setStrictSources(Boolean(src.strict_sources))
    setTouched(false)
  })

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
  // Both derived lists are single-use, so they are computed at their one call
  // site rather than held as memos of their own.

  const previewSources = createMemo<SourceInfo[]>(() =>
    editing() ? (subs.preview(props.initial!.id).sources ?? []) : [])

  // The combined view is what clients see: usage sums, expiry takes the
  // earliest. Show it here because the source list is where it comes from.
  const mergedInfo = createMemo(() => {
    const list = previewSources().filter(s => s.reported && !s.error)
    if (!list.length) return null
    const out = { upload: 0, download: 0, total: 0, expire: 0 }
    for (const s of list) {
      out.upload += s.upload ?? 0
      out.download += s.download ?? 0
      out.total += s.total ?? 0
      if (s.expire && (out.expire === 0 || s.expire < out.expire)) out.expire = s.expire
    }
    return out
  })

  const problems = createMemo(() => {
    const out: string[] = []
    const d = draft()
    if (!d.id.trim()) out.push(t('subs.idRequired'))
    else if (!ID_PATTERN.test(d.id.trim())) out.push(t('subs.idPattern'))
    if (!sources().length) out.push(t('subs.sourcesRequired'))
    else if (!sourceRows().some(r => r.enabled() && r.url().trim() !== '')) {
      out.push(t('subs.activeSourceRequired'))
    }
    return out
  })

  const overwrites = createMemo(() =>
    !editing() && !!draft().id.trim() && props.knownIds.includes(draft().id.trim()))

  const submit = () => {
    setTouched(true)
    if (problems().length) return
    const cleanSources = sources()
    const cleanDisabled = [...new Set(
      sourceRows().filter(r => !r.enabled()).map(r => r.url().trim()).filter(Boolean),
    )].filter(d => cleanSources.includes(d))
    props.onSubmit({
      ...draft(),
      id: draft().id.trim(),
      name: draft().name.trim() || draft().id.trim(),
      sources: cleanSources,
      disabled_sources: cleanDisabled.length ? cleanDisabled : undefined,
      strict_sources: strictSources() || undefined,
      user_agent: draft().user_agent?.trim() || undefined,
    })
  }

  return (
    <Modal
      open={props.open}
      onClose={props.onClose}
      size="2xl"
      title={editing() ? t('subs.sourcesTitle', { id: props.initial!.id }) : t('subs.createTitle')}
      footer={
        <div class="flex items-center justify-end gap-2 w-full">
          <Button size="sm" variant="ghost" onClick={props.onClose}>{t('common.cancel')}</Button>
          <Button size="sm" variant="primary" loading={props.saving} disabled={touched() && problems().length > 0} onClick={submit}>
            {t('common.save')}
          </Button>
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
          <FormField label={t('common.name')} hint={t('subs.nameHint')}>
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

        <Show when={mergedInfo()}>
          {info => (
            <div class="rounded-control border border-glass-border/60 bg-surface-inset/30 p-2.5 space-y-1">
              <div class="text-xs text-muted">{t('subs.mergedUsage')}</div>
              <AccountUsageSummary info={info()} />
              <div class="text-2xs text-faint">{t('subs.mergedUsageHint')}</div>
            </div>
          )}
        </Show>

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
      </div>
    </Modal>
  )
}

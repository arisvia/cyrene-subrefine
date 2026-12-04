import { type Accessor, type Component, For, Show, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import type { SourceInfo } from '@/types/domain'
import {
  Badge, Button, IconButton, Input, Switch, Textarea,
  IconCode, IconPlus, IconTrash,
} from 'cyrene-ui'

export interface SourceRow {
  uid: number
  url: Accessor<string>
  setUrl: (val: string) => void
  enabled: Accessor<boolean>
  setEnabled: (on: boolean) => void
}

export interface SourcesSectionProps {
  rows: SourceRow[]
  totalCount: number
  strictSources: boolean
  previewSources: SourceInfo[]
  onAdd: (url: string) => void
  onRemove: (uid: number) => void
  onSyncBatch: (raw: string) => void
  onStrictChange: (on: boolean) => void
}

export const SourcesSection: Component<SourcesSectionProps> = props => {
  const { t } = useI18n()
  const [newSourceInput, setNewSourceInput] = createSignal('')
  const [batchMode, setBatchMode] = createSignal(false)
  const [batchText, setBatchText] = createSignal('')

  const switchMode = (toBatch: boolean) => {
    if (toBatch) {
      setBatchText(props.rows.map(r => r.url().trim()).filter(Boolean).join('\n'))
    }
    setBatchMode(toBatch)
  }

  const handleAdd = () => {
    const val = newSourceInput().trim()
    if (!val) return
    props.onAdd(val)
    setNewSourceInput('')
  }

  const handleBatchInput = (raw: string) => {
    setBatchText(raw)
    props.onSyncBatch(raw)
  }

  return (
    <div class="rounded-control border border-glass-border bg-surface-inset/40 p-3 space-y-2.5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div class="flex items-center gap-2">
            <span class="text-sm font-medium text-foreground">{t('subs.sources')}</span>
            <Badge tone="gray">{t('subs.sourcesCount', { count: props.totalCount })}</Badge>
          </div>
          <div class="text-xs text-faint">{t('subs.sourcesHint')}</div>
        </div>
        <Button size="sm" variant="secondary" onClick={() => switchMode(!batchMode())}>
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
            value={batchText()}
            placeholder={'https://airport.example.com/api/v1/client/subscribe?token=xxx\nvless://uuid@host:443?security=reality#self-hosted'}
            ariaLabel={t('subs.sources')}
            onInput={handleBatchInput}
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
                handleAdd()
              }
            }}
          />
          <Button size="sm" variant="secondary" disabled={!newSourceInput().trim()} onClick={handleAdd}>
            <IconPlus size={13} />
            {t('subs.addSource')}
          </Button>
        </div>

        <Show when={props.rows.length > 0}>
          <div class="space-y-1.5">
            <For each={props.rows}>
              {(row, idx) => {
                const info = () => props.previewSources[idx()]
                return (
                  <div class={`flex flex-wrap items-center gap-2 rounded-control border px-2.5 py-2 transition-colors ${
                    row.enabled()
                      ? 'border-glass-border/70 bg-surface/40'
                      : 'border-glass-border/40 bg-surface-inset/30 opacity-65'
                  }`}>
                    <Switch
                      ariaLabel={row.url()}
                      checked={row.enabled()}
                      onChange={on => row.setEnabled(on)}
                    />
                    <div class="min-w-0 flex-1">
                      <Input
                        size="sm"
                        class="w-full font-mono text-xs"
                        ariaLabel={`${t('subs.sources')} #${idx() + 1}`}
                        value={row.url()}
                        onInput={v => row.setUrl(v)}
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
                      onClick={() => props.onRemove(row.uid)}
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
          checked={props.strictSources}
          onChange={props.onStrictChange}
        />
      </div>
    </div>
  )
}

import { type Component, For, Index, Show } from 'solid-js'
import { useI18n } from '@/i18n'
import {
  Badge, Button, Checkbox, IconButton, Input, Select, TagInput, Textarea,
  IconChevronDown, IconChevronUp, IconSparkles, IconTrash,
} from 'cyrene-ui'
import {
  COMMON_REGIONS, FINGERPRINTS, PROTOCOLS, PROTOCOL_LABELS,
  type PipelineStep, type PipelineType, type Protocol,
} from '@/types/domain'

const STEP_ORDER: PipelineType[] = ['filter', 'rename', 'deduplicate', 'decorate', 'sort', 'flag']

interface RegionFilterFieldProps {
  label: string
  placeholder: string
  values: string[]
  tone: 'accent' | 'danger'
  suggestions: Array<{ value: string }>
  onChange: (next: string[]) => void
  onToggle: (code: string) => void
}

const RegionFilterField: Component<RegionFilterFieldProps> = props => (
  <div class="space-y-1.5">
    <div class="text-2xs font-medium text-faint">{props.label}</div>
    <TagInput
      values={props.values}
      onChange={props.onChange}
      suggestions={props.suggestions}
      caseInsensitiveDedup
      splitOnPaste
      ariaLabel={props.label}
      placeholder={props.placeholder}
    />
    <div class="flex flex-wrap gap-1">
      <For each={COMMON_REGIONS}>
        {code => {
          const active = () => props.values.includes(code)
          const activeCls = props.tone === 'danger'
            ? 'bg-danger/15 border-danger text-danger font-semibold'
            : 'bg-accent/15 border-accent text-accent font-semibold'
          return (
            <button
              type="button"
              aria-pressed={active()}
              onClick={() => props.onToggle(code)}
              class={`px-1.5 py-0.5 rounded text-3xs font-mono border transition-colors cursor-pointer ${
                active() ? activeCls : 'bg-surface-inset border-subtle text-faint hover:text-foreground'
              }`}
            >
              {code}
            </button>
          )
        }}
      </For>
    </div>
  </div>
)

interface TriStateSelectProps {
  label: string
  value: boolean | undefined
  keepLabel: string
  trueLabel: string
  falseLabel: string
  onChange: (val: boolean | undefined) => void
}

const TriStateSelect: Component<TriStateSelectProps> = props => (
  <div class="flex items-center gap-2">
    <span class="text-2xs font-medium text-faint shrink-0">{props.label}</span>
    <div class="min-w-0 flex-1">
      <Select
        size="sm"
        ariaLabel={props.label}
        value={props.value === undefined ? '' : props.value ? 'true' : 'false'}
        options={[
          { value: '', label: props.keepLabel },
          { value: 'true', label: props.trueLabel },
          { value: 'false', label: props.falseLabel },
        ]}
        onChange={v => props.onChange(v === '' ? undefined : v === 'true')}
      />
    </div>
  </div>
)

export interface PipelineEditorProps {
  steps: PipelineStep[]
  onChange: (next: PipelineStep[]) => void
}

/** Blank operator of the given kind, with the fields that step actually reads. */
function blankStep(type: PipelineType): PipelineStep {
  switch (type) {
    case 'filter': return { type, include: '', exclude: '' }
    case 'rename': return { type, pattern: '', repl: '' }
    case 'decorate': return { type, fingerprint: '', detour: '' }
    case 'sort': return { type, by: 'tag', order: 'asc' }
    case 'flag': return { type, flag_mode: 'add' }
    default: return { type }
  }
}

function normalizeRegionsList(list: string[]): string[] | undefined {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of list) {
    const code = raw.trim().toUpperCase()
    if (code && !seen.has(code)) {
      seen.add(code)
      out.push(code)
    }
  }
  return out.length ? out : undefined
}

export const PipelineEditor: Component<PipelineEditorProps> = props => {
  const { t } = useI18n()

  // Fully controlled: SubscriptionEditor owns the pipeline signal, so this
  // component keeps no copy. A local mirror plus a sync effect can never
  // settle, because the reset writes a fresh array identity while reading the
  // same signal it depends on.
  const emit = (next: PipelineStep[]) => props.onChange(next)

  const patch = (index: number, part: Partial<PipelineStep>) => {
    emit(props.steps.map((s, i) => (i === index ? { ...s, ...part } : s)))
  }

  const replace = (index: number, next: PipelineStep) => {
    emit(props.steps.map((s, i) => (i === index ? next : s)))
  }

  const move = (from: number, to: number) => {
    if (to < 0 || to >= props.steps.length) return
    const next = [...props.steps]
    ;[next[from], next[to]] = [next[to], next[from]]
    emit(next)
  }

  const toggleRegion = (index: number, field: 'regions' | 'exclude_regions', code: string) => {
    const step = props.steps[index]
    const cur = (step[field] ?? []).map(c => c.toUpperCase())
    const next = cur.includes(code) ? cur.filter(c => c !== code) : [...cur, code]
    patch(index, { [field]: normalizeRegionsList(next) })
  }

  const typeLabel = (type: PipelineType) => t(`pipeline.type.${type}`)
  const typeOptions = STEP_ORDER.map(value => ({ value, label: typeLabel(value) }))
  const regionSuggestions = COMMON_REGIONS.map(r => ({ value: r }))

  return (
    <div class="space-y-2.5">
      <div class="flex items-center justify-between gap-3">
        <span class="text-xs font-medium text-muted">{t('pipeline.title')}</span>
        <Button size="sm" variant="secondary" onClick={() => emit([...props.steps, blankStep('filter')])}>
          <IconSparkles size={13} />
          {t('pipeline.add')}
        </Button>
      </div>

      <Show when={props.steps.length} fallback={
        <div class="rounded-control border border-dashed border-glass-border px-3 py-4 text-center text-xs text-faint">
          {t('pipeline.empty')}
        </div>
      }>
        <div class="space-y-2">
          <Index each={props.steps}>
            {(step, index) => (
              <div class="rounded-control border border-glass-border bg-surface-inset/60 p-2.5">
                {/* One shared rhythm for every kind: fixed type column, equal
                    half-width parameter slots, actions vertically centered. */}
                <div class="flex items-center gap-2">
                  <div class="w-36 shrink-0">
                    <Select
                      size="sm"
                      ariaLabel={t('pipeline.title')}
                      value={step().type}
                      options={typeOptions}
                      onChange={v => replace(index, blankStep(v as PipelineType))}
                    />
                  </div>

                  <div class="grid min-w-0 flex-1 grid-cols-2 gap-2">
                    <Show when={step().type === 'filter'}>
                      <Input size="sm" class="min-w-0" ariaLabel={t('pipeline.field.include')}
                        placeholder={t('pipeline.placeholder.include')}
                        value={step().include ?? ''} onInput={v => patch(index, { include: v })} />
                      <Input size="sm" class="min-w-0" ariaLabel={t('pipeline.field.exclude')}
                        placeholder={t('pipeline.placeholder.exclude')}
                        value={step().exclude ?? ''} onInput={v => patch(index, { exclude: v })} />
                    </Show>

                    <Show when={step().type === 'rename'}>
                      <Input size="sm" class="min-w-0" ariaLabel={t('pipeline.field.pattern')}
                        placeholder={t('pipeline.placeholder.pattern')}
                        value={step().pattern ?? ''} onInput={v => patch(index, { pattern: v })} />
                      <Input size="sm" class="min-w-0" ariaLabel={t('pipeline.field.repl')}
                        placeholder={t('pipeline.placeholder.repl')}
                        value={step().repl ?? ''} onInput={v => patch(index, { repl: v })} />
                    </Show>

                    <Show when={step().type === 'decorate'}>
                      <Select
                        size="sm"
                        ariaLabel={t('pipeline.field.fingerprint')}
                        value={step().fingerprint ?? ''}
                        options={[{ value: '', label: t('pipeline.noFingerprint') },
                          ...FINGERPRINTS.map(f => ({ value: f, label: f }))]}
                        onChange={v => patch(index, { fingerprint: v })} />
                      <Input size="sm" class="min-w-0" ariaLabel={t('pipeline.field.detour')}
                        placeholder={t('pipeline.placeholder.detour')}
                        value={step().detour ?? ''} onInput={v => patch(index, { detour: v })} />
                    </Show>

                    <Show when={step().type === 'sort'}>
                      <Select size="sm" ariaLabel={t('pipeline.field.by')} value={step().by ?? 'tag'}
                        options={[
                          { value: 'tag', label: t('pipeline.byTag') },
                          { value: 'protocol', label: t('pipeline.byProtocol') },
                          { value: 'regex', label: t('pipeline.byRegex') },
                        ]}
                        onChange={v => patch(index, { by: v as PipelineStep['by'] })} />
                      <Select size="sm" ariaLabel={t('pipeline.field.order')} value={step().order ?? 'asc'}
                        options={[{ value: 'asc', label: t('pipeline.orderAsc') }, { value: 'desc', label: t('pipeline.orderDesc') }]}
                        onChange={v => patch(index, { order: v as PipelineStep['order'] })} />
                    </Show>

                    <Show when={step().type === 'flag'}>
                      <Select size="sm" ariaLabel={t('pipeline.field.flagMode')} value={step().flag_mode ?? 'add'}
                        options={[
                          { value: 'add', label: t('pipeline.flagAdd') },
                          { value: 'remove', label: t('pipeline.flagRemove') },
                          { value: 'normalize', label: t('pipeline.flagNormalize') },
                        ]}
                        onChange={v => patch(index, { flag_mode: v as PipelineStep['flag_mode'] })} />
                    </Show>
                  </div>

                  <div class="flex shrink-0 items-center gap-0.5">
                    <IconButton size="sm" aria-label={t('pipeline.moveUp')} disabled={index === 0}
                      onClick={() => move(index, index - 1)}>
                      <IconChevronUp size={14} />
                    </IconButton>
                    <IconButton size="sm" aria-label={t('pipeline.moveDown')} disabled={index === props.steps.length - 1}
                      onClick={() => move(index, index + 1)}>
                      <IconChevronDown size={14} />
                    </IconButton>
                    <IconButton size="sm" class="hover:text-danger" aria-label={t('pipeline.remove')}
                      onClick={() => emit(props.steps.filter((_, i) => i !== index))}>
                      <IconTrash size={14} />
                    </IconButton>
                  </div>
                </div>

                <Show when={step().type === 'filter'}>
                  <div class="mt-2.5 space-y-2.5">
                    <div class="space-y-1.5">
                      <div class="flex items-center gap-1.5 text-2xs font-medium text-faint">
                        {t('pipeline.field.types')}
                        <Show when={!(step().types ?? []).length}>
                          <Badge tone="gray">{t('pipeline.keepAll')}</Badge>
                        </Show>
                      </div>
                      <div class="grid grid-cols-2 gap-x-3 gap-y-1.5 sm:grid-cols-3">
                        <For each={PROTOCOLS}>
                          {(p: Protocol) => (
                            <Checkbox
                              checked={(step().types ?? []).includes(p)}
                              label={PROTOCOL_LABELS[p]}
                              onChange={on => {
                                const cur = step().types ?? []
                                const types = on ? [...cur, p] : cur.filter(x => x !== p)
                                patch(index, { types: types.length ? types : undefined })
                              }}
                            />
                          )}
                        </For>
                      </div>
                    </div>

                    <div class="grid gap-2.5 sm:grid-cols-2 border-t border-glass-border/40 pt-2">
                      <RegionFilterField
                        label={t('pipeline.field.regions')}
                        placeholder={t('pipeline.placeholder.regions')}
                        values={step().regions ?? []}
                        tone="accent"
                        suggestions={regionSuggestions}
                        onChange={next => patch(index, { regions: normalizeRegionsList(next) })}
                        onToggle={code => toggleRegion(index, 'regions', code)}
                      />
                      <RegionFilterField
                        label={t('pipeline.field.excludeRegions')}
                        placeholder={t('pipeline.placeholder.excludeRegions')}
                        values={step().exclude_regions ?? []}
                        tone="danger"
                        suggestions={regionSuggestions}
                        onChange={next => patch(index, { exclude_regions: normalizeRegionsList(next) })}
                        onToggle={code => toggleRegion(index, 'exclude_regions', code)}
                      />
                    </div>
                  </div>
                </Show>

                <Show when={step().type === 'deduplicate'}>
                  <div class="mt-2 pl-[9.5rem]">
                    <Checkbox
                      checked={step().rename_duplicates ?? false}
                      label={t('pipeline.renameDuplicates')}
                      onChange={on => patch(index, { rename_duplicates: on || undefined })}
                    />
                  </div>
                </Show>

                <Show when={step().type === 'decorate'}>
                  <div class="mt-2 grid gap-2 sm:grid-cols-2 pl-[9.5rem]">
                    <TriStateSelect
                      label={t('pipeline.field.insecure')}
                      value={step().insecure}
                      keepLabel={t('pipeline.insecureKeep')}
                      trueLabel={t('pipeline.insecureTrue')}
                      falseLabel={t('pipeline.insecureFalse')}
                      onChange={insecure => patch(index, { insecure })}
                    />
                    <TriStateSelect
                      label={t('pipeline.field.udp')}
                      value={step().udp}
                      keepLabel={t('pipeline.udpKeep')}
                      trueLabel={t('pipeline.udpTrue')}
                      falseLabel={t('pipeline.udpFalse')}
                      onChange={udp => patch(index, { udp })}
                    />
                  </div>
                </Show>

                <Show when={step().type === 'sort' && step().by === 'regex'}>
                  <div class="mt-2 pl-[9.5rem] space-y-1">
                    <div class="text-2xs font-medium text-faint">{t('pipeline.field.sortPatterns')}</div>
                    <Textarea
                      rows={3}
                      class="font-mono text-xs leading-relaxed resize-y"
                      ariaLabel={t('pipeline.field.sortPatterns')}
                      placeholder={t('pipeline.placeholder.sortPatterns')}
                      value={(step().sort_patterns ?? []).join('\n')}
                      onInput={v => patch(index, { sort_patterns: v.split('\n') })}
                    />
                  </div>
                </Show>

                <div class="mt-1.5 pl-[9.5rem] text-2xs text-faint">
                  {t(`pipeline.desc.${step().type}`)}
                </div>
              </div>
            )}
          </Index>
        </div>
      </Show>
    </div>
  )
}

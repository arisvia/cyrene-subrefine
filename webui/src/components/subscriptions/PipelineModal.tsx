import { type Component, createEffect, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import { Button, Modal } from 'cyrene-ui'
import { PipelineEditor } from './PipelineEditor'
import type { PipelineStep, Subscription } from '@/types/domain'

export interface PipelineModalProps {
  open: boolean
  sub: Subscription | null
  saving: boolean
  onClose: () => void
  onSubmit: (sub: Subscription) => void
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

/**
 * Operator chain for one subscription. Sources and delivery keys are edited
 * elsewhere; this modal carries their current values through untouched, so
 * rearranging operators never rewrites a source list or a key attachment.
 */
export const PipelineModal: Component<PipelineModalProps> = props => {
  const { t } = useI18n()
  const [pipeline, setPipeline] = createSignal<PipelineStep[]>([])

  createEffect(() => {
    if (!props.open || !props.sub) return
    setPipeline((props.sub.pipeline ?? []).map(s => ({ ...s })))
  })

  const submit = () => {
    if (!props.sub) return
    props.onSubmit({ ...props.sub, pipeline: cleanPipelineForSave(pipeline()) })
  }

  return (
    <Modal
      open={props.open}
      onClose={props.onClose}
      size="2xl"
      title={t('subs.pipelineTitle', { id: props.sub?.id ?? '' })}
      footer={
        <div class="flex items-center justify-between gap-3 w-full">
          <span class="text-xs text-faint">{t('subs.pipelineHint')}</span>
          <div class="flex items-center gap-2">
            <Button size="sm" variant="ghost" onClick={props.onClose}>{t('common.cancel')}</Button>
            <Button size="sm" variant="primary" loading={props.saving} onClick={submit}>
              {t('common.save')}
            </Button>
          </div>
        </div>
      }
    >
      <div class="rounded-control border border-glass-border bg-surface-inset/40 p-3">
        <PipelineEditor steps={pipeline()} onChange={setPipeline} />
      </div>
    </Modal>
  )
}

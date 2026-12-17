import { type Component, Show, createEffect, createMemo, createSignal } from 'solid-js'
import { useI18n } from '@/i18n'
import { Alert, Button, Modal, Select, copyToClipboard, toast } from 'cyrene-ui'
import { deliveryUrl } from '@/lib/sublinks'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { useKeysStore } from '@/stores/keys'
import { KeyRefsSection } from './KeyRefsSection'
import type { Subscription } from '@/types/domain'

export interface KeysModalProps {
  open: boolean
  sub: Subscription | null
  saving: boolean
  onClose: () => void
  onSubmit: (sub: Subscription) => void
}

/**
 * Delivery side of a subscription: which pool keys may fetch it, and which
 * nodes each key is allowed to see. Sources and pipeline are edited elsewhere;
 * this modal carries their current values through untouched.
 */
export const KeysModal: Component<KeysModalProps> = props => {
  const { t } = useI18n()
  const subs = useSubscriptionsStore()
  const keysPool = useKeysStore()
  const [refIds, setRefIds] = createSignal<string[]>([])
  const [disabledByKey, setDisabledByKey] = createSignal<Record<string, string[]>>({})
  const [expandedRef, setExpandedRef] = createSignal<string | null>(null)
  const [touched, setTouched] = createSignal(false)

  createEffect(() => {
    if (!props.open || !props.sub) return
    const nextIds: string[] = []
    const nextDisabled: Record<string, string[]> = {}
    for (const r of props.sub.keys ?? []) {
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
    if (expandedRef() !== null && props.sub?.enabled) void subs.runPreview(props.sub.id)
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
    const id = props.sub?.id
    const token = keysPool.byId(refId)?.token
    if (!id || !token) return
    if (await copyToClipboard(deliveryUrl(id, token, 'uri'))) {
      toast.success(t('subs.linkCopied', { target: keysPool.byId(refId)!.name }))
    }
  }

  const submit = () => {
    setTouched(true)
    if (!props.sub || !refIds().length) return
    props.onSubmit({
      ...props.sub,
      keys: refIds().map(id => ({ id, disabled: (disabledByKey()[id] ?? []).filter(Boolean) })),
    })
  }

  return (
    <Modal
      open={props.open}
      onClose={props.onClose}
      size="2xl"
      title={t('subs.keysTitle', { id: props.sub?.id ?? '' })}
      footer={
        <div class="flex items-center justify-end gap-2 w-full">
          <Button size="sm" variant="ghost" onClick={props.onClose}>{t('common.cancel')}</Button>
          <Button size="sm" variant="primary" loading={props.saving} disabled={touched() && !refIds().length} onClick={submit}>
            {t('common.save')}
          </Button>
        </div>
      }
    >
      <div class="space-y-4">
        <Show when={touched() && !refIds().length}>
          <Alert variant="danger">{t('subs.keysRequired')}</Alert>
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
            subId={props.sub?.id ?? ''}
            editing={true}
            refIds={refIds()}
            disabledById={disabledByKey()}
            expandedRef={expandedRef()}
            onToggleExpand={id => setExpandedRef(expandedRef() === id ? null : id)}
            onCopyLink={id => void copyRefLink(id)}
            onDetach={detachKey}
            onToggleNode={toggleNode}
          />
        </div>
      </div>
    </Modal>
  )
}

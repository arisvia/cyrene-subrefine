import { type Component, For, Show, createMemo } from 'solid-js'
import { useI18n } from '@/i18n'
import { useSubscriptionsStore } from '@/stores/subscriptions'
import { formatPipelineChain, maskKey, timeAgo, timeUnitsFor } from '@/lib/format'
import { DELIVERY_OPTIONS, type DeliveryTarget } from '@/lib/sublinks'
import {
  Badge, Button, Card, IconButton,
  IconEdit, IconEye, IconKey, IconLink, IconTrash, IconZap,
} from 'cyrene-ui'
import { AccountUsageSummary } from './AccountUsageSummary'
import type { Subscription } from '@/types/domain'

export interface SubscriptionCardProps {
  sub: Subscription
  onPreview: (id: string) => void
  /** upstream side: identity + source list */
  onSources: (id: string) => void
  /** operator chain */
  onPipeline: (id: string) => void
  /** delivery side: key attachments + per-key node blacklist */
  onKeys: (id: string) => void
  onToggleEnabled: (sub: Subscription) => void
  onRemove: (sub: Subscription) => void
  onDelivery: (sub: Subscription, target: DeliveryTarget) => void
}

export const SubscriptionCard: Component<SubscriptionCardProps> = props => {
  const { t } = useI18n()
  const store = useSubscriptionsStore()
  const state = createMemo(() => store.preview(props.sub.id))

  return (
    <Card class="p-4 space-y-3" hover>
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <div class="flex items-center gap-2 flex-wrap">
            <span class="text-sm font-semibold text-foreground truncate">{props.sub.name || props.sub.id}</span>
            <Badge tone="blue">{props.sub.id}</Badge>
            <Badge tone={props.sub.enabled ? 'green' : 'gray'}>
              {props.sub.enabled ? t('common.enabled') : t('common.disabled')}
            </Badge>
          </div>
          <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-2xs text-faint font-mono">
            <span>{t('subs.sourcesCount', { count: (props.sub.sources ?? []).length })}</span>
            <span>key: {maskKey(props.sub.token)}</span>
            <Show when={props.sub.updated_at}>
              <span>{t('subs.lastUpdated', {
                time: timeAgo(props.sub.updated_at, timeUnitsFor(t)),
              })}</span>
            </Show>
          </div>
          <div class="mt-1.5 text-2xs text-muted truncate">{formatPipelineChain(props.sub.pipeline, t)}</div>
          <Show when={state().info} keyed>
            {info => <AccountUsageSummary info={info} />}
          </Show>
        </div>

        <div class="flex items-center gap-1 shrink-0">
          <IconButton size="sm" aria-label={t('subs.nodesPreview')} title={t('subs.nodesPreview')}
            onClick={() => props.onPreview(props.sub.id)}>
            <IconEye size={14} />
          </IconButton>
          <IconButton size="sm" aria-label={t('subs.sourcesTitle', { id: props.sub.id })}
            title={t('subs.openSources')}
            onClick={() => props.onSources(props.sub.id)}>
            <IconEdit size={14} />
          </IconButton>
          <IconButton size="sm" aria-label={t('subs.pipelineTitle', { id: props.sub.id })}
            title={t('subs.openPipeline')}
            onClick={() => props.onPipeline(props.sub.id)}>
            <IconZap size={14} />
          </IconButton>
          <IconButton size="sm" aria-label={t('subs.keysTitle', { id: props.sub.id })}
            title={t('subs.openKeys')}
            onClick={() => props.onKeys(props.sub.id)}>
            <IconKey size={14} />
          </IconButton>
          <Button size="sm" variant="ghost" onClick={() => props.onToggleEnabled(props.sub)}>
            {props.sub.enabled ? t('common.disable') : t('common.enable')}
          </Button>
          <IconButton size="sm" class="hover:text-danger" aria-label={t('common.delete')}
            title={t('common.delete')} onClick={() => props.onRemove(props.sub)}>
            <IconTrash size={14} />
          </IconButton>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-1.5 border-t border-glass-border/60 pt-2.5">
        <span class="mr-0.5 inline-flex items-center gap-1 text-2xs text-faint">
          <IconLink size={11} />{t('subs.linksLabel')}
        </span>
        <For each={DELIVERY_OPTIONS}>
          {opt => (
            <button type="button" class="pill" title={t('subs.linksOpen')}
              onClick={() => props.onDelivery(props.sub, opt.target)}>
              {opt.label}
            </button>
          )}
        </For>
        <Show when={state().nodes.length}>
          <span class="ml-auto inline-flex items-center gap-1 text-2xs text-faint tabular-nums">
            <IconZap size={11} class="text-accent" />
            {t('subs.nodeCount', { count: state().nodes.length })}
          </span>
        </Show>
      </div>
    </Card>
  )
}

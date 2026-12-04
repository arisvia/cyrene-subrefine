import { type Component, Show } from 'solid-js'
import { useI18n } from '@/i18n'
import { formatBytes, formatExpiry } from '@/lib/format'
import type { SubscriptionInfo } from '@/types/domain'

export interface AccountUsageSummaryProps {
  info: SubscriptionInfo
  inline?: boolean
}

export const AccountUsageSummary: Component<AccountUsageSummaryProps> = props => {
  const { t } = useI18n()
  const used = () => (props.info.upload ?? 0) + (props.info.download ?? 0)
  const total = () => props.info.total ?? 0
  const left = () => total() - used()
  const expired = () => !!props.info.expire && props.info.expire * 1000 < Date.now()
  const soon = () => !!props.info.expire && !expired() && props.info.expire - Date.now() / 1000 < 7 * 86400

  return (
    <Show
      when={!props.inline}
      fallback={
        <span class="shrink-0 text-muted">
          <Show when={props.info.expire}>{t('subs.expires')} {formatExpiry(props.info.expire)}</Show>
          {' '}
          <Show when={total() > 0} fallback={
            <Show when={used() > 0}>{t('subs.trafficUsed')} {formatBytes(used())}</Show>
          }>
            {t('subs.trafficLeft')} {formatBytes(left())} / {formatBytes(total())}
          </Show>
        </span>
      }
    >
      <div class="mt-1.5 inline-flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md bg-surface-inset/60 px-2 py-1 text-2xs font-mono">
        <Show when={props.info.expire}>
          <span class={expired() ? 'text-danger' : soon() ? 'text-warning' : 'text-muted'}>
            {t('subs.expires')}: <span class="text-foreground">{formatExpiry(props.info.expire)}</span>
          </span>
        </Show>
        <Show when={total() > 0} fallback={
          <Show when={used() > 0}>
            <span class="text-muted">{t('subs.trafficUsed')}: <span class="text-foreground">{formatBytes(used())}</span></span>
          </Show>
        }>
          <span class="text-muted">{t('subs.trafficLeft')}: <span class="text-foreground">{formatBytes(left())}</span> / {formatBytes(total())}</span>
        </Show>
      </div>
    </Show>
  )
}

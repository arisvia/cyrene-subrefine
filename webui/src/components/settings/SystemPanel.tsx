import { type Component, For, createMemo } from 'solid-js'
import { useI18n, type I18nKey } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useTemplatesStore } from '@/stores/templates'
import { formatVersion } from '@/lib/format'
import {
  Badge, Button, Card,
  IconLayers, IconLink, IconRotateCcw, IconServer, toast,
} from 'cyrene-ui'
import { CardSectionHeader } from './CardSectionHeader'

const ENDPOINT_ROWS: ReadonlyArray<{ label: I18nKey; path: string }> = [
  { label: 'settings.endpointAdmin', path: '/api/admin/*' },
  { label: 'settings.endpointSub', path: '/s/{id}?token=…' },
  { label: 'settings.endpointHealth', path: '/healthz' },
]

export const SystemPanel: Component = () => {
  const { t } = useI18n()
  const auth = useAuthStore()
  const templates = useTemplatesStore()

  const templateCards = createMemo(() => {
    const opts = templates.options()
    return [
      { label: 'sing-box', file: opts.singbox_file, family: opts.singbox },
      { label: 'Clash.Meta', file: opts.clash_file, family: opts.clash },
    ]
  })

  async function handleReloadTemplates() {
    const res = await templates.reload()
    if (res.ok) {
      toast.success(t('settings.systemSection.templatesReloaded'))
    } else {
      toast.error(t('settings.systemSection.templatesReloadFailed', { reason: res.error ?? 'error' }))
    }
  }

  return (
    <div class="space-y-6">
      <Card class="p-5 space-y-4">
        <CardSectionHeader
          icon={<IconServer size={18} class="text-accent shrink-0" />}
          title={t('settings.systemSection.serviceTitle')}
          subtitle={t('settings.systemSection.serviceSubtitle')}
          badge={<Badge tone="green">{formatVersion(auth.info()?.version)}</Badge>}
        />

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="p-4 rounded-xl bg-surface-inset space-y-1">
            <div class="text-2xs text-faint">{t('common.version')}</div>
            <div class="text-xs font-mono font-medium text-foreground">{formatVersion(auth.info()?.version)}</div>
          </div>
          <div class="p-4 rounded-xl bg-surface-inset space-y-1">
            <div class="text-2xs text-faint">{t('overview.listenAddr')}</div>
            <div class="text-xs font-mono font-medium text-foreground">
              {auth.info() ? `${auth.info()!.host}:${auth.info()!.port}` : '—'}
            </div>
          </div>
        </div>
      </Card>

      <Card class="p-5 space-y-4">
        <CardSectionHeader
          icon={<IconLayers size={18} class="text-accent shrink-0" />}
          title={t('settings.systemSection.templatesTitle')}
          subtitle={t('settings.systemSection.templatesSubtitle')}
          badge={
            <Badge tone={templates.options().dir_configured ? 'green' : 'gray'}>
              {templates.options().dir_configured
                ? t('settings.systemSection.templatesConfigured')
                : t('settings.systemSection.templatesUnconfigured')}
            </Badge>
          }
        />

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <For each={templateCards()}>
            {card => (
              <div class="p-4 rounded-xl bg-surface-inset space-y-2">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-xs font-medium text-foreground">{card.label}</span>
                  <Badge tone={card.family.available ? 'green' : 'gray'}>
                    {card.file || (card.family.available ? 'loaded' : t('common.disabled'))}
                  </Badge>
                </div>
                <div class="text-2xs text-faint font-mono truncate">
                  {card.family.inbounds.length
                    ? `inbounds: ${card.family.inbounds.join(', ')}`
                    : t('settings.systemSection.templatesNoInbounds')}
                </div>
              </div>
            )}
          </For>
        </div>

        <div class="flex items-center justify-between gap-3">
          <p class="text-2xs text-faint">{t('settings.systemSection.templatesHint')}</p>
          <Button
            size="sm"
            variant="secondary"
            loading={templates.reloading()}
            disabled={!templates.options().dir_configured}
            onClick={() => void handleReloadTemplates()}
          >
            <IconRotateCcw size={13} />
            {t('settings.systemSection.reloadTemplates')}
          </Button>
        </div>
      </Card>

      <Card class="p-5 space-y-4">
        <CardSectionHeader
          icon={<IconLink size={18} class="text-accent shrink-0" />}
          title={t('settings.endpoints')}
          subtitle={t('settings.systemSection.endpointsSubtitle')}
          badge={<Badge tone="blue">HTTP / JSON</Badge>}
        />

        <div class="space-y-2.5">
          <For each={ENDPOINT_ROWS}>
            {row => (
              <div class="p-3.5 rounded-xl bg-surface-inset flex items-center justify-between gap-4">
                <span class="text-xs text-muted">{t(row.label)}</span>
                <code class="text-xs font-mono text-foreground">{row.path}</code>
              </div>
            )}
          </For>
        </div>
      </Card>
    </div>
  )
}

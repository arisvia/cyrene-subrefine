import { type Component, Show, createSignal, onMount } from 'solid-js'
import { useI18n, type I18nKey } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useTemplatesStore } from '@/stores/templates'
import { formatVersion } from '@/lib/format'
import { Card, PageHeader, Segmented, StatusDot, TabTransition, IconInfo } from 'cyrene-ui'
import { AppearancePanel } from '@/components/settings/AppearancePanel'
import { DataPanel } from '@/components/settings/DataPanel'
import { SecurityPanel } from '@/components/settings/SecurityPanel'
import { SystemPanel } from '@/components/settings/SystemPanel'

type SettingsTab = 'security' | 'appearance' | 'data' | 'system'

const TAB_ORDER: SettingsTab[] = ['security', 'appearance', 'data', 'system']

const HOST_HINT_KEYS: Record<SettingsTab, I18nKey> = {
  security: 'settings.hosts.security',
  appearance: 'settings.hosts.appearance',
  data: 'settings.hosts.data',
  system: 'settings.hosts.system',
}

const Settings: Component = () => {
  const { t } = useI18n()
  const auth = useAuthStore()
  const templates = useTemplatesStore()
  const [tab, setTab] = createSignal<SettingsTab>('security')

  onMount(() => {
    void templates.load()
  })

  return (
    <div class="max-w-3xl mx-auto space-y-6 stagger">
      <PageHeader
        title={t('settings.title')}
        subtitle={t('settings.subtitle')}
        actions={
          <div class="flex items-center gap-2 text-xs text-muted">
            <Show
              when={auth.busy() || templates.reloading()}
              fallback={
                <span class="flex items-center gap-1.5 text-faint">
                  <span class="w-1.5 h-1.5 rounded-full bg-success" />
                  {t('settings.allSaved')}
                </span>
              }
            >
              <span class="w-2 h-2 rounded-full bg-accent animate-ping" />
              {t('settings.saving')}
            </Show>
          </div>
        }
      />

      <div class="sticky top-18 z-sticky glass-panel rounded-panel px-4 py-2.5 flex flex-wrap items-center justify-between gap-3">
        <Segmented
          value={tab()}
          onChange={setTab}
          options={[
            { value: 'security', label: t('settings.tabs.security') },
            { value: 'appearance', label: t('settings.tabs.appearance') },
            { value: 'data', label: t('settings.tabs.data') },
            { value: 'system', label: t('settings.tabs.system') },
          ]}
        />
        <div class="text-2xs text-faint flex items-center gap-1.5">
          <span class="w-1.5 h-1.5 rounded-full bg-accent" />
          <span>{t(HOST_HINT_KEYS[tab()])}</span>
        </div>
      </div>

      <TabTransition
        value={tab()}
        order={TAB_ORDER}
        views={{
          security: () => <SecurityPanel />,
          appearance: () => <AppearancePanel />,
          data: () => <DataPanel />,
          system: () => <SystemPanel />,
        }}
      />

      <Card class="p-4 text-xs text-faint">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex items-center gap-2">
            <IconInfo size={14} class="text-accent shrink-0" />
            <span>
              Cyrene Subrefine{' '}
              <code class="font-mono text-2xs px-1.5 py-0.5 rounded bg-surface-inset text-muted">
                {formatVersion(auth.info()?.version)}
              </code>
            </span>
          </div>
          <div class="flex items-center gap-2">
            <StatusDot status="active" tone="green" size="sm" />
            <span>
              <Show when={auth.info()} fallback={t('settings.systemSection.runningStatus')}>
                {info => `${info().host}:${info().port}`}
              </Show>
            </span>
          </div>
        </div>
      </Card>
    </div>
  )
}

export default Settings

import { type Component, type JSX, For, createSignal, onMount, Show } from 'solid-js'
import { useI18n, type I18nKey } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useTemplatesStore } from '@/stores/templates'
import {
  Alert, Badge, Button, Card, FormField, Input, PageHeader, Segmented, StatusDot, TabTransition,
  IconInfo, IconKey, IconLayers, IconLink, IconLock, IconRotateCcw, IconServer, toast,
} from 'cyrene-ui'
import { AppearancePanel } from '@/components/settings/AppearancePanel'
import { DataPanel } from '@/components/settings/DataPanel'
import { formatVersion } from '@/lib/format'

type SettingsTab = 'security' | 'appearance' | 'data' | 'system'

const TAB_ORDER: SettingsTab[] = ['security', 'appearance', 'data', 'system']

const HOST_HINT_KEYS: Record<SettingsTab, I18nKey> = {
  security: 'settings.hosts.security',
  appearance: 'settings.hosts.appearance',
  data: 'settings.hosts.data',
  system: 'settings.hosts.system',
}

const SECURITY_GUARD_ROWS: ReadonlyArray<{
  title: I18nKey
  desc: I18nKey
  badge: string
  tone: 'blue' | 'purple'
}> = [
  { title: 'settings.securitySection.cookieTitle', desc: 'settings.securitySection.cookieDesc', badge: 'HttpOnly', tone: 'blue' },
  { title: 'settings.securitySection.hashTitle', desc: 'settings.securitySection.hashDesc', badge: 'Argon2id', tone: 'purple' },
]

const ENDPOINT_ROWS: ReadonlyArray<{ label: I18nKey; path: string }> = [
  { label: 'settings.endpointAdmin', path: '/api/admin/*' },
  { label: 'settings.endpointSub', path: '/s/{id}?token=…' },
  { label: 'settings.endpointHealth', path: '/healthz' },
]

interface CardSectionHeaderProps {
  icon: JSX.Element
  title: string
  subtitle: string
  badge: JSX.Element
}

const CardSectionHeader: Component<CardSectionHeaderProps> = props => (
  <div class="flex items-center justify-between border-b border-subtle/50 pb-3">
    <div class="flex items-center gap-2.5">
      {props.icon}
      <div>
        <h3 class="text-sm font-semibold text-foreground">{props.title}</h3>
        <p class="text-xs text-muted">{props.subtitle}</p>
      </div>
    </div>
    {props.badge}
  </div>
)

const Settings: Component = () => {
  const { t } = useI18n()
  const auth = useAuthStore()
  const templates = useTemplatesStore()
  const [tab, setTab] = createSignal<SettingsTab>('security')
  const [currentPw, setCurrentPw] = createSignal('')
  const [newPw, setNewPw] = createSignal('')
  const [confirmPw, setConfirmPw] = createSignal('')
  const [pwError, setPwError] = createSignal('')

  onMount(() => {
    void templates.load()
  })

  async function handleReloadTemplates() {
    const res = await templates.reload()
    if (res.ok) {
      toast.success(t('settings.systemSection.templatesReloaded'))
    } else {
      toast.error(t('settings.systemSection.templatesReloadFailed', { reason: res.error ?? 'error' }))
    }
  }

  async function handleChangePassword(e: Event) {
    e.preventDefault()
    if (auth.busy()) return
    // Code points, matching the server's utf8.RuneCountInString rule.
    if ([...newPw()].length < 6) {
      setPwError(t('settings.passwordMinLength'))
      return
    }
    if (newPw() !== confirmPw()) {
      setPwError(t('settings.passwordMismatch'))
      return
    }
    setPwError('')
    const ok = await auth.changePassword(currentPw(), newPw())
    if (ok) {
      setCurrentPw('')
      setNewPw('')
      setConfirmPw('')
      toast.success(t('settings.passwordChanged'))
    } else if (auth.error() === 'bad') {
      setPwError(t('settings.currentPasswordWrong'))
    } else if (auth.error() === 'rateLimited') {
      setPwError(t('login.tooManyAttempts'))
    } else {
      setPwError(t('api.networkError'))
    }
  }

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
          security: () => (
            <div class="space-y-6">
              <Card class="p-5 space-y-4">
                <CardSectionHeader
                  icon={<IconLock size={18} class="text-accent" />}
                  title={t('settings.securitySection.guardTitle')}
                  subtitle={t('settings.securitySection.guardSubtitle')}
                  badge={<Badge tone="green">{t('settings.securitySection.protectedBadge')}</Badge>}
                />

                <div class="space-y-3">
                  <For each={SECURITY_GUARD_ROWS}>
                    {row => (
                      <div class="p-4 rounded-xl bg-surface-inset flex items-center justify-between gap-4">
                        <div class="min-w-0">
                          <div class="text-xs font-medium text-foreground">{t(row.title)}</div>
                          <div class="text-2xs text-faint mt-0.5">{t(row.desc)}</div>
                        </div>
                        <Badge tone={row.tone} class="shrink-0">{row.badge}</Badge>
                      </div>
                    )}
                  </For>
                </div>
              </Card>

              <Card class="p-5 space-y-4">
                <CardSectionHeader
                  icon={<IconKey size={18} class="text-accent" />}
                  title={t('settings.securitySection.passwordTitle')}
                  subtitle={t('settings.securitySection.passwordSubtitle')}
                  badge={<Badge tone="green">{t('settings.securitySection.passwordSetBadge')}</Badge>}
                />

                <form onSubmit={handleChangePassword} class="p-4 rounded-xl bg-surface-inset space-y-3">
                  <Show when={pwError()}>
                    <Alert variant="danger" class="text-left">{pwError()}</Alert>
                  </Show>

                  <FormField label={t('settings.currentPassword')}>
                    <Input
                      type="password"
                      autoComplete="new-password"
                      passwordToggle
                      class="w-full"
                      ariaLabel={t('settings.currentPassword')}
                      placeholder={t('settings.currentPasswordPlaceholder')}
                      value={currentPw()}
                      onInput={setCurrentPw}
                      disabled={auth.busy()}
                    />
                  </FormField>

                  <div class="grid gap-3 sm:grid-cols-2">
                    <FormField label={t('settings.newPassword')}>
                      <Input
                        type="password"
                        autoComplete="new-password"
                        passwordToggle
                        class="w-full"
                        ariaLabel={t('settings.newPassword')}
                        placeholder={t('settings.newPasswordPlaceholder')}
                        value={newPw()}
                        onInput={setNewPw}
                        disabled={auth.busy()}
                      />
                    </FormField>
                    <FormField label={t('settings.confirmPassword')}>
                      <Input
                        type="password"
                        autoComplete="new-password"
                        passwordToggle
                        class="w-full"
                        ariaLabel={t('settings.confirmPassword')}
                        placeholder={t('settings.confirmPasswordPlaceholder')}
                        value={confirmPw()}
                        onInput={setConfirmPw}
                        disabled={auth.busy()}
                      />
                    </FormField>
                  </div>

                  <div class="flex flex-wrap items-center justify-between gap-3 pt-1">
                    <p class="text-2xs text-faint leading-relaxed">{t('settings.passwordHint')}</p>
                    <Button
                      type="submit"
                      size="sm"
                      variant="primary"
                      loading={auth.busy()}
                      disabled={!currentPw() || !newPw() || !confirmPw()}
                    >
                      {t('settings.changePassword')}
                    </Button>
                  </div>
                </form>
              </Card>
            </div>
          ),
          appearance: () => <AppearancePanel />,
          data: () => <DataPanel />,
          system: () => (
            <div class="space-y-6">
              <Card class="p-5 space-y-4">
                <CardSectionHeader
                  icon={<IconServer size={18} class="text-accent" />}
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
                  icon={<IconLayers size={18} class="text-accent" />}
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
                  <div class="p-4 rounded-xl bg-surface-inset space-y-2">
                    <div class="flex items-center justify-between gap-2">
                      <span class="text-xs font-medium text-foreground">sing-box</span>
                      <Badge tone={templates.options().singbox.available ? 'green' : 'gray'}>
                        {templates.options().singbox_file || (templates.options().singbox.available ? 'loaded' : t('common.disabled'))}
                      </Badge>
                    </div>
                    <div class="text-2xs text-faint font-mono truncate">
                      {templates.options().singbox.inbounds.length
                        ? `inbounds: ${templates.options().singbox.inbounds.join(', ')}`
                        : t('settings.systemSection.templatesNoInbounds')}
                    </div>
                  </div>

                  <div class="p-4 rounded-xl bg-surface-inset space-y-2">
                    <div class="flex items-center justify-between gap-2">
                      <span class="text-xs font-medium text-foreground">Clash.Meta</span>
                      <Badge tone={templates.options().clash.available ? 'green' : 'gray'}>
                        {templates.options().clash_file || (templates.options().clash.available ? 'loaded' : t('common.disabled'))}
                      </Badge>
                    </div>
                    <div class="text-2xs text-faint font-mono truncate">
                      {templates.options().clash.inbounds.length
                        ? `inbounds: ${templates.options().clash.inbounds.join(', ')}`
                        : t('settings.systemSection.templatesNoInbounds')}
                    </div>
                  </div>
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
                  icon={<IconLink size={18} class="text-accent" />}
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
          ),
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

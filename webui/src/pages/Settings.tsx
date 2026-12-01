import { type Component, For, createSignal, Show } from 'solid-js'
import { useI18n, setLocale, type Locale, type I18nKey } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore, THEME_COLOR_OPTIONS, type ThemeColorId } from '@/stores/theme'
import { Alert, Button, Card, FormField, Input, PageHeader, Segmented, IconGlobe, IconMoon, IconSun, toast } from 'cyrene-ui'
import { formatVersion } from '@/lib/format'

const THEME_COLOR_I18N: Record<ThemeColorId, { name: I18nKey; desc: I18nKey }> = {
  indigo: { name: 'settings.appearance.themeColorIndigo', desc: 'settings.appearance.themeColorIndigoDesc' },
  cyan: { name: 'settings.appearance.themeColorCyan', desc: 'settings.appearance.themeColorCyanDesc' },
  mint: { name: 'settings.appearance.themeColorMint', desc: 'settings.appearance.themeColorMintDesc' },
  violet: { name: 'settings.appearance.themeColorViolet', desc: 'settings.appearance.themeColorVioletDesc' },
}

const Settings: Component = () => {
  const { t, locale } = useI18n()
  const auth = useAuthStore()
  const theme = useThemeStore()
  const [currentPw, setCurrentPw] = createSignal('')
  const [newPw, setNewPw] = createSignal('')
  const [confirmPw, setConfirmPw] = createSignal('')
  const [pwError, setPwError] = createSignal('')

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

  const localeOptions: { value: Locale; label: string }[] = [
    { value: 'zh-CN', label: '简体中文' },
    { value: 'en-US', label: 'English' },
  ]

  return (
    <div class="space-y-5 stagger">
      <PageHeader title={t('settings.title')} subtitle={t('settings.subtitle')} />

      <div class="space-y-3">
        <Card class="p-5 space-y-4">
          <h2 class="text-sm font-semibold text-foreground">{t('settings.groupAppearance')}</h2>

          <div class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-xs text-muted">{t('settings.theme')}</span>
            <Segmented
              value={theme.mode()}
              onChange={mode => theme.setMode(mode)}
              options={[
                { value: 'dark', label: t('settings.themeDark'), icon: <IconMoon size={13} /> },
                { value: 'light', label: t('settings.themeLight'), icon: <IconSun size={13} /> },
              ]}
            />
          </div>

          <div class="space-y-2">
            <span class="text-xs text-muted">{t('settings.accentColor')}</span>
            <div class="grid gap-2 sm:grid-cols-2">
              <For each={THEME_COLOR_OPTIONS}>
                {option => {
                  const active = () => theme.color() === option.id
                  return (
                    <button
                      type="button"
                      aria-pressed={active()}
                      onClick={() => theme.setColor(option.id)}
                      class={`flex items-center gap-3 rounded-control border px-3 py-2.5 text-left transition-colors ${
                        active()
                          ? 'border-accent/50 bg-accent/10 text-foreground'
                          : 'border-glass-border bg-surface-inset/50 text-muted hover:border-glass-border-hover hover:text-foreground'
                      }`}
                    >
                      <span class={`h-7 w-7 shrink-0 rounded-lg bg-gradient-to-br ${option.gradient}`} />
                      <span class="min-w-0">
                        <span class="block text-xs font-medium truncate">{t(THEME_COLOR_I18N[option.id].name)}</span>
                        <span class="block text-2xs text-faint truncate">{t(THEME_COLOR_I18N[option.id].desc)}</span>
                      </span>
                    </button>
                  )
                }}
              </For>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-3">
            <span class="inline-flex items-center gap-2 text-xs text-muted">
              <IconGlobe size={13} />
              {t('settings.language')}
            </span>
            <Segmented value={locale()} onChange={setLocale} options={localeOptions} />
          </div>
        </Card>

        <Card class="p-5 space-y-4">
          <h2 class="text-sm font-semibold text-foreground">{t('settings.security')}</h2>
          <p class="text-xs text-muted leading-relaxed">{t('settings.passwordHint')}</p>

          <Show when={pwError()}>
            <Alert variant="danger" class="text-left">{pwError()}</Alert>
          </Show>

          <form onSubmit={handleChangePassword} class="space-y-3">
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
            <div class="flex justify-end">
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

        <Card class="p-5 space-y-3">
          <h2 class="text-sm font-semibold text-foreground">{t('settings.about')}</h2>
          <dl class="grid grid-cols-2 gap-x-4 gap-y-2 text-xs">
            <dt class="text-faint">{t('common.version')}</dt>
            <dd class="text-right font-mono text-foreground">{formatVersion(auth.info()?.version)}</dd>
            <dt class="text-faint">{t('settings.endpointAdmin')}</dt>
            <dd class="text-right font-mono text-foreground">/api/admin/*</dd>
            <dt class="text-faint">{t('settings.endpointSub')}</dt>
            <dd class="text-right font-mono text-foreground">/s/{'{id}?token=…'}</dd>
            <dt class="text-faint">{t('settings.endpointHealth')}</dt>
            <dd class="text-right font-mono text-foreground">/healthz</dd>
          </dl>
        </Card>
      </div>
    </div>
  )
}

export default Settings

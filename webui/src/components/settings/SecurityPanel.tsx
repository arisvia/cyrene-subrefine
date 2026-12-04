import { type Component, For, Show, createSignal } from 'solid-js'
import { useI18n, type I18nKey } from '@/i18n'
import { authErrorKey, useAuthStore } from '@/stores/auth'
import {
  Alert, Badge, Button, Card, FormField, Input,
  IconKey, IconLock, toast,
} from 'cyrene-ui'
import { CardSectionHeader } from './CardSectionHeader'

const SECURITY_GUARD_ROWS: ReadonlyArray<{
  title: I18nKey
  desc: I18nKey
  badge: string
  tone: 'blue' | 'purple'
}> = [
  { title: 'settings.securitySection.cookieTitle', desc: 'settings.securitySection.cookieDesc', badge: 'HttpOnly', tone: 'blue' },
  { title: 'settings.securitySection.hashTitle', desc: 'settings.securitySection.hashDesc', badge: 'Argon2id', tone: 'purple' },
]

export const SecurityPanel: Component = () => {
  const { t } = useI18n()
  const auth = useAuthStore()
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
    } else {
      setPwError(t(authErrorKey(auth.error(), 'settings.currentPasswordWrong', 'api.networkError')))
    }
  }

  return (
    <div class="space-y-6">
      <Card class="p-5 space-y-4">
        <CardSectionHeader
          icon={<IconLock size={18} class="text-accent shrink-0" />}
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
          icon={<IconKey size={18} class="text-accent shrink-0" />}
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
  )
}

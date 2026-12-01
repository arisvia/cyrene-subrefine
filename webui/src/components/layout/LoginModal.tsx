// Layout shell adapted from cyrene-gateway webui (src/components/layout/LoginModal.tsx);
// credential model is cyrene-subrefine's password session (HttpOnly cookie).
import { createSignal, Show, onMount, onCleanup, type Component } from 'solid-js'
import { useAuthStore } from '@/stores/auth'
import { useI18n } from '@/i18n'
import { Input, Button, Alert, IconLock } from 'cyrene-ui'
import { SubrefineLogo } from '@/components/ui/SubrefineLogo'
import { ThemeToggle, LanguageToggle } from './Sidebar'

export const LoginModal: Component = () => {
  const auth = useAuthStore()
  const { t } = useI18n()
  const [password, setPassword] = createSignal('')
  const [loading, setLoading] = createSignal(false)
  const [error, setError] = createSignal('')

  // The gate is a modal dialog: lock background scroll while it shows. The
  // shell behind is inert (App.tsx), so focus cannot escape; autoFocus on the
  // password input lands focus inside the dialog.
  onMount(() => {
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    onCleanup(() => { document.body.style.overflow = previous })
  })

  const handleSubmit = async (e?: Event) => {
    e?.preventDefault()
    // Trim only for the emptiness check; submit verbatim so whitespace-edged
    // passwords set via Settings/env remain enterable.
    if (!password().trim() || loading()) return

    setLoading(true)
    setError('')
    try {
      const ok = await auth.login(password())
      if (ok) {
        setPassword('')
      } else if (auth.error() === 'network') {
        setError(t('api.networkError'))
      } else if (auth.error() === 'rateLimited') {
        setError(t('login.tooManyAttempts'))
      } else {
        setError(t('login.error'))
      }
    } catch {
      setError(t('login.error'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('login.title')}
      class="fixed inset-0 z-modal-host flex items-center justify-center p-4 bg-overlay backdrop-blur-sm animate-fade-in"
    >
      <div class="absolute top-4 right-4 flex items-center gap-2 z-raised">
        <LanguageToggle />
        <ThemeToggle />
      </div>

      <div class="relative w-full max-w-md rounded-card glass-float p-6 sm:p-8 flex flex-col items-center text-center animate-slide-up">
        <div class="w-14 h-14 flex items-center justify-center mb-5 shrink-0">
          <SubrefineLogo class="w-11 h-11" pulsing />
        </div>

        <h1 class="text-xl font-bold text-text tracking-tight mb-2">{t('login.title')}</h1>
        <p class="text-sm text-muted leading-relaxed mb-6 max-w-xs">{t('login.subtitle')}</p>

        <Show when={error()}>
          <Alert variant="danger" class="w-full mb-4 text-left">{error()}</Alert>
        </Show>

        <form onSubmit={handleSubmit} class="w-full space-y-4">
          <Input
            type="password"
            size="lg"
            prefix={<IconLock size={16} class="text-muted" />}
            passwordToggle
            autoFocus
            autoComplete="current-password"
            class="w-full"
            ariaLabel={t('login.passwordPlaceholder')}
            placeholder={t('login.passwordPlaceholder')}
            value={password()}
            onInput={setPassword}
            disabled={loading()}
          />

          <Button type="submit" variant="primary" loading={loading()} disabled={!password().trim()} class="w-full justify-center">
            {t('login.submit')}
          </Button>
        </form>

        <p class="mt-5 text-xs text-faint leading-relaxed">{t('login.hint')}</p>
      </div>
    </div>
  )
}

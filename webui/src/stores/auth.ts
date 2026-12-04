import { createRoot, createSignal, type Accessor } from 'solid-js'
import { api, apiPost, setOnUnauthorized, ApiError } from '@/lib/api'
import type { I18nKey } from '@/i18n/types'
import type { AdminInfo } from '@/types/domain'
import { useSubscriptionsStore } from './subscriptions'
import { useKeysStore } from './keys'

export function authErrorKey(
  err: string,
  badKey: I18nKey,
  fallbackKey: I18nKey = badKey,
): I18nKey {
  if (err === 'rateLimited') return 'login.tooManyAttempts'
  if (err === 'network') return 'api.networkError'
  if (err === 'bad') return badKey
  return fallbackKey
}

export interface AuthStore {
  /** True once the server accepted the password-session cookie. */
  authenticated: Accessor<boolean>
  /** True after the first probe resolved (authenticated or not). */
  checked: Accessor<boolean>
  busy: Accessor<boolean>
  error: Accessor<string>
  info: Accessor<AdminInfo | null>
  login: (password: string) => Promise<boolean>
  logout: () => void
  probe: () => Promise<void>
  changePassword: (currentPassword: string, password: string) => Promise<boolean>
}

function createAuthStore(): AuthStore {
  const [authenticated, setAuthenticated] = createSignal(false)
  const [checked, setChecked] = createSignal(false)
  const [busy, setBusy] = createSignal(false)
  const [error, setError] = createSignal('')
  const [info, setInfo] = createSignal<AdminInfo | null>(null)

  // cyrene-subrefine authenticates via an HttpOnly session cookie; a 401 means
  // the session expired or was revoked, so drop it and let the shell show the
  // login overlay. Credential-bearing store state (delivery tokens, node
  // previews) must not survive the session it was fetched under.
  const purgeSessionData = () => {
    useSubscriptionsStore().clear()
    useKeysStore().clear()
  }
  setOnUnauthorized(() => {
    setAuthenticated(false)
    setInfo(null)
    setChecked(true)
    purgeSessionData()
  })

  async function fetchInfo(silent: boolean): Promise<AdminInfo | null> {
    try {
      return await api<AdminInfo>('/api/admin/info', { silent })
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return null
      throw err
    }
  }

  async function login(password: string): Promise<boolean> {
    // Trim only for the emptiness check: the password itself is submitted
    // verbatim, or a whitespace-edged password set via Settings/env could
    // never be typed back in.
    if (!password.trim()) return false
    setBusy(true)
    setError('')
    try {
      await apiPost('/api/auth/login', { password }, { silent: true })
      const res = await fetchInfo(false)
      if (res) {
        setInfo(res)
        setAuthenticated(true)
        return true
      }
      setAuthenticated(false)
      setError('bad')
      return false
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setError('bad')
      } else if (err instanceof ApiError && err.status === 429) {
        setError('rateLimited')
      } else {
        setError('network')
      }
      return false
    } finally {
      setBusy(false)
      setChecked(true)
    }
  }

  function logout() {
    // Fire-and-forget: the local state resets immediately even if the server
    // is unreachable; the cookie expires server-side on its own schedule.
    void apiPost('/api/auth/logout', undefined, { silent: true }).catch(() => undefined)
    setAuthenticated(false)
    setInfo(null)
    setError('')
    purgeSessionData()
  }

  async function probe() {
    try {
      const res = await api<{ authenticated?: boolean }>('/api/auth/status', { silent: true })
      if (res?.authenticated) {
        setAuthenticated(true)
        try {
          const resInfo = await fetchInfo(true)
          if (resInfo) setInfo(resInfo)
        } catch { /* info is cosmetic; the session itself is valid */ }
      } else {
        setAuthenticated(false)
        purgeSessionData()
      }
    } catch {
      // Service unreachable or anonymous: stay unauthenticated.
      setAuthenticated(false)
      purgeSessionData()
    } finally {
      setChecked(true)
    }
  }

  async function changePassword(currentPassword: string, password: string): Promise<boolean> {
    setBusy(true)
    setError('')
    try {
      await apiPost('/api/auth/password', { currentPassword, password }, { silent: true })
      const res = await fetchInfo(true)
      if (res) setInfo(res)
      return true
    } catch (err) {
      // 403 = the credential re-check failed while the session stays valid
      // (the server distinguishes it from a 401 revoked session, which the
      // api layer's unauthorized handler already turned into a login gate).
      if (err instanceof ApiError && (err.status === 403 || err.status === 401)) {
        setError('bad')
      } else if (err instanceof ApiError && err.status === 429) {
        setError('rateLimited')
      } else {
        setError('network')
      }
      return false
    } finally {
      setBusy(false)
    }
  }

  return { authenticated, checked, busy, error, info, login, logout, probe, changePassword }
}

let store: AuthStore | undefined

export function useAuthStore(): AuthStore {
  if (!store) store = createRoot(createAuthStore)
  return store
}

export function resetAuthStoreForTesting(): void {
  store = undefined
}

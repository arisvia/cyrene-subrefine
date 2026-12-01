import { beforeEach, describe, expect, it, vi } from 'vitest'
import { resetAuthStoreForTesting, useAuthStore } from '@/stores/auth'
import type { AdminInfo } from '@/types/domain'

const info: AdminInfo = { status: 'ok', version: '1.0.0', host: '127.0.0.1', port: 3000 }

function json(payload: unknown) {
  return { ok: true, status: 200, text: () => Promise.resolve(JSON.stringify(payload)) }
}

function err(status: number, error: string) {
  return { ok: false, status, statusText: '', json: () => Promise.resolve({ error }), text: () => Promise.resolve('') }
}

describe('auth store (password session)', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    resetAuthStoreForTesting()
  })

  it('probe marks the session authenticated from /api/auth/status', async () => {
    const fetchMock = vi.fn().mockImplementation((path: string) => {
      const target = String(path)
      if (target === '/api/auth/status') return Promise.resolve(json({ authenticated: true }))
      if (target === '/api/admin/info') return Promise.resolve(json(info))
      return Promise.resolve(json({}))
    })
    global.fetch = fetchMock

    const store = useAuthStore()
    await store.probe()

    expect(store.checked()).toBe(true)
    expect(store.authenticated()).toBe(true)
    expect(store.info()).toEqual(info)
    // Probe stays silent: no Authorization header, cookie carried by credentials.
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect((init.headers as Record<string, string>).Authorization).toBeUndefined()
    expect(init.credentials).toBe('same-origin')
  })

  it('probe stays unauthenticated when the server reports an anonymous session', async () => {
    global.fetch = vi.fn().mockResolvedValue(json({ authenticated: false }))
    const store = useAuthStore()
    await store.probe()
    expect(store.checked()).toBe(true)
    expect(store.authenticated()).toBe(false)
  })

  it('login posts the password then fetches admin info', async () => {
    const calls: Array<[string, RequestInit]> = []
    global.fetch = vi.fn().mockImplementation((path: string, init: RequestInit) => {
      calls.push([String(path), init])
      if (String(path) === '/api/auth/login') return Promise.resolve(json({ ok: true }))
      if (String(path) === '/api/admin/info') return Promise.resolve(json(info))
      return Promise.resolve(json({}))
    })

    const store = useAuthStore()
    const ok = await store.login('s3cret')

    expect(ok).toBe(true)
    expect(store.authenticated()).toBe(true)
    expect(store.info()).toEqual(info)
    expect(store.busy()).toBe(false)
    expect(calls[0][0]).toBe('/api/auth/login')
    expect(calls[0][1].method).toBe('POST')
    expect(JSON.parse(String(calls[0][1].body))).toEqual({ password: 's3cret' })
    expect(calls[1][0]).toBe('/api/admin/info')
  })

  it('maps a 401 login rejection to the bad-password error', async () => {
    global.fetch = vi.fn().mockResolvedValue(err(401, 'unauthorized'))
    const store = useAuthStore()
    expect(await store.login('wrong')).toBe(false)
    expect(store.authenticated()).toBe(false)
    expect(store.error()).toBe('bad')
  })

  it('maps a 429 login rejection to the rate-limited error', async () => {
    global.fetch = vi.fn().mockResolvedValue(err(429, 'too many failed attempts'))
    const store = useAuthStore()
    expect(await store.login('guess')).toBe(false)
    expect(store.error()).toBe('rateLimited')
  })

  it('logout posts the logout endpoint and resets the session state', async () => {
    const fetchMock = vi.fn().mockImplementation((path: string) => {
      const target = String(path)
      if (target === '/api/auth/login') return Promise.resolve(json({ ok: true }))
      if (target === '/api/admin/info') return Promise.resolve(json(info))
      return Promise.resolve(json({}))
    })
    global.fetch = fetchMock

    const store = useAuthStore()
    await store.login('s3cret')
    store.logout()

    expect(store.authenticated()).toBe(false)
    expect(store.info()).toBeNull()
    expect(store.error()).toBe('')
    const logoutCall = fetchMock.mock.calls.find(c => String(c[0]) === '/api/auth/logout')
    expect(logoutCall).toBeTruthy()
    expect((logoutCall![1] as RequestInit).method).toBe('POST')
  })

  it('changePassword posts both passwords and refreshes info on success', async () => {
    const calls: Array<[string, RequestInit]> = []
    global.fetch = vi.fn().mockImplementation((path: string, init: RequestInit) => {
      calls.push([String(path), init])
      if (String(path) === '/api/auth/password') return Promise.resolve(json({ ok: true }))
      if (String(path) === '/api/admin/info') return Promise.resolve(json(info))
      return Promise.resolve(json({}))
    })

    const store = useAuthStore()
    const ok = await store.changePassword('old-pass', 'new-pass')

    expect(ok).toBe(true)
    expect(store.busy()).toBe(false)
    expect(store.info()).toEqual(info)
    expect(calls[0][0]).toBe('/api/auth/password')
    expect(calls[0][1].method).toBe('POST')
    expect(JSON.parse(String(calls[0][1].body))).toEqual({ currentPassword: 'old-pass', password: 'new-pass' })
    expect(calls[1][0]).toBe('/api/admin/info')
  })

  it('changePassword surfaces a wrong current password as bad without dropping the session', async () => {
    // The server answers 403 for a failed credential re-check: the session
    // cookie is still valid, so the store must NOT tear down the login.
    global.fetch = vi.fn().mockImplementation((path: string) => {
      if (String(path) === '/api/auth/status') return Promise.resolve(json({ authenticated: true }))
      if (String(path) === '/api/admin/info') return Promise.resolve(json(info))
      if (String(path) === '/api/auth/password') return Promise.resolve(err(403, 'invalid current password'))
      return Promise.resolve(json({}))
    })
    const store = useAuthStore()
    await store.probe()
    expect(store.authenticated()).toBe(true)

    expect(await store.changePassword('nope', 'new-pass')).toBe(false)
    expect(store.error()).toBe('bad')
    expect(store.authenticated()).toBe(true)
  })

  it('login submits whitespace-edged passwords verbatim', async () => {
    const calls: Array<[string, RequestInit]> = []
    global.fetch = vi.fn().mockImplementation((path: string, init: RequestInit) => {
      calls.push([String(path), init])
      if (String(path) === '/api/auth/login') return Promise.resolve(json({ ok: true }))
      if (String(path) === '/api/admin/info') return Promise.resolve(json(info))
      return Promise.resolve(json({}))
    })
    const store = useAuthStore()
    expect(await store.login(' secret ')).toBe(true)
    expect(JSON.parse(String(calls[0][1].body))).toEqual({ password: ' secret ' })
    // Whitespace-only is still rejected without a request.
    expect(await store.login('   ')).toBe(false)
    expect(calls.length).toBe(2) // login + info, no second attempt
  })
})

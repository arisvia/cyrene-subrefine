import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@solidjs/testing-library'
import { setLocale } from '@/i18n'
import { resetAuthStoreForTesting } from '@/stores/auth'
import { resetSubscriptionsStoreForTesting } from '@/stores/subscriptions'
import App from '../App'

setLocale('zh-CN')

function json(payload: unknown) {
  return { ok: true, status: 200, text: () => Promise.resolve(JSON.stringify(payload)) }
}

describe('App shell', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    resetAuthStoreForTesting()
    resetSubscriptionsStoreForTesting()
    global.fetch = vi.fn().mockImplementation((path: string) => {
      const target = String(path)
      if (target === '/api/auth/status') return Promise.resolve(json({ authenticated: true }))
      if (target === '/api/admin/info') return Promise.resolve(json({ status: 'ok', version: '1.0.0', host: '127.0.0.1', port: 3000 }))
      return Promise.resolve(json([]))
    })
  })

  it('renders the AppShell brand, grouped nav and top bar for an authenticated session', async () => {
    render(() => <App />)

    await waitFor(() => expect(screen.getAllByText('Cyrene Subrefine').length).toBeGreaterThan(0))
    // Grouped navigation from AppShell (main + system groups).
    expect(screen.getAllByText('订阅编排').length).toBeGreaterThan(0)
    expect(screen.getAllByText('密钥').length).toBeGreaterThan(0)
    expect(screen.getAllByText('系统').length).toBeGreaterThan(0)
    // Settings appears only in the System nav group, not duplicated in the sidebar footer.
    const settingsLinks = [...document.querySelectorAll('a[href*="/settings"]')]
    expect(settingsLinks).toHaveLength(1)
    expect(settingsLinks[0].closest('nav[aria-label="Primary navigation"]')).toBeTruthy()
    // Sidebar brand stays single-line without the tagline under the app name.
    const aside = document.querySelector('aside')
    expect(aside?.textContent).not.toContain('订阅精炼与分发')
    // Sidebar footer keeps theme & language toggles.
    expect(screen.getAllByLabelText('切换主题').length).toBeGreaterThan(0)
    expect(screen.getAllByLabelText('切换语言').length).toBeGreaterThan(0)
    // Authenticated top bar shows the enabled-subs badge and sign-out control.
    await waitFor(() => expect(screen.getAllByLabelText('退出登录').length).toBeGreaterThan(0))
    expect(screen.queryByText('输入管理员密码以解锁后台')).toBeNull()
  })

  it('gates the console behind the login modal when the session is anonymous', async () => {
    global.fetch = vi.fn().mockImplementation((path: string) => {
      if (String(path) === '/api/auth/status') return Promise.resolve(json({ authenticated: false }))
      return Promise.resolve(json([]))
    })
    render(() => <App />)

    await waitFor(() => expect(screen.getByText('输入管理员密码以解锁后台')).toBeTruthy())
    expect(screen.getByPlaceholderText('管理员密码')).toBeTruthy()
  })
})

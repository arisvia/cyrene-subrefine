import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { setLocale } from '@/i18n'
import { resetAuthStoreForTesting, useAuthStore } from '@/stores/auth'
import { useThemeStore } from '@/stores/theme'
import Settings from '../Settings'

setLocale('zh-CN')

function json(payload: unknown, ok = true, status = 200) {
  return { ok, status, text: () => Promise.resolve(JSON.stringify(payload)), blob: () => Promise.resolve(new Blob([JSON.stringify(payload)])) }
}

describe('Settings page', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    document.documentElement.classList.remove('light')
    delete document.documentElement.dataset.themeColor
    resetAuthStoreForTesting()
    useThemeStore().setMode('dark')
    useThemeStore().setColor('indigo')
    setLocale('zh-CN')
    global.fetch = vi.fn().mockImplementation((path: string) => {
      if (path === '/api/auth/status') return Promise.resolve(json({ authenticated: true }))
      if (path === '/api/admin/info') {
        return Promise.resolve(json({ status: 'ok', version: '2.0.1', host: '127.0.0.1', port: 3000 }))
      }
      if (path === '/api/auth/password') return Promise.resolve(json({ status: 'ok' }))
      if (path === '/api/admin/templates') {
        return Promise.resolve(json({
          dir_configured: true,
          singbox: { available: true, inbounds: ['mixed', 'tun'] },
          clash: { available: false, inbounds: [] },
          singbox_file: 'singbox.json',
        }))
      }
      if (path === '/api/admin/templates/reload') {
        return Promise.resolve(json({
          dir_configured: true,
          singbox: { available: true, inbounds: ['mixed', 'tun'] },
          clash: { available: true, inbounds: ['mixed'] },
          singbox_file: 'singbox.json',
          clash_file: 'clash.yaml',
        }))
      }
      if (path.startsWith('/api/admin/backup')) {
        return Promise.resolve(json({ format: 'cyrene-subrefine-backup', version: 1, keys: [], subscriptions: [] }))
      }
      if (path === '/api/admin/restore') {
        return Promise.resolve(json({ status: 'ok', keys: 1, subscriptions: 1, preserved_keys: 0 }))
      }
      if (path === '/api/admin/subscriptions' || path === '/api/admin/keys') {
        return Promise.resolve(json([]))
      }
      return Promise.resolve(json({}))
    })
  })

  afterEach(() => {
    cleanup()
  })

  it('validates and submits password changes in the security tab', async () => {
    await useAuthStore().probe()
    render(() => <Settings />)

    expect(screen.getByText('系统设置')).toBeTruthy()
    expect(screen.getByText('访问控制与会话')).toBeTruthy()
    expect(screen.getByText('管理密码')).toBeTruthy()
    expect(screen.getByText('127.0.0.1:3000')).toBeTruthy()

    const currentInput = screen.getByLabelText('当前密码') as HTMLInputElement
    const newInput = screen.getByLabelText('新密码') as HTMLInputElement
    const confirmInput = screen.getByLabelText('确认新密码') as HTMLInputElement

    fireEvent.input(currentInput, { target: { value: 'oldpass123' } })
    fireEvent.input(newInput, { target: { value: '123' } })
    fireEvent.input(confirmInput, { target: { value: '123' } })
    fireEvent.submit(currentInput.closest('form')!)
    await waitFor(() => expect(screen.getByText('新密码至少 6 位')).toBeTruthy())

    fireEvent.input(newInput, { target: { value: 'newpass123' } })
    fireEvent.input(confirmInput, { target: { value: 'mismatch123' } })
    fireEvent.submit(currentInput.closest('form')!)
    await waitFor(() => expect(screen.getByText('两次输入的新密码不一致')).toBeTruthy())

    fireEvent.input(confirmInput, { target: { value: 'newpass123' } })
    fireEvent.submit(currentInput.closest('form')!)
    await waitFor(() => {
      expect(global.fetch).toHaveBeenCalledWith(
        '/api/auth/password',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ currentPassword: 'oldpass123', password: 'newpass123' }),
        }),
      )
    })
  })

  it('switches tabs across security, appearance, data backup and system templates', async () => {
    await useAuthStore().probe()
    render(() => <Settings />)

    fireEvent.click(screen.getByRole('tab', { name: '界面与外观' }))
    await waitFor(() => expect(screen.getByText('主题与品牌配色')).toBeTruthy())

    fireEvent.click(screen.getByRole('button', { name: /赛博青蓝/ }))
    await waitFor(() => expect(useThemeStore().color()).toBe('cyan'))

    fireEvent.click(screen.getByRole('tab', { name: '数据备份' }))
    await waitFor(() => expect(screen.getByText('导出配置快照')).toBeTruthy())
    expect(screen.getByText('从备份恢复')).toBeTruthy()

    // Toggle redacted export off (uncheck includeSecrets -> redact=1) and trigger download.
    const createObj = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock')
    const revokeObj = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    fireEvent.click(screen.getByRole('checkbox', { name: /包含敏感凭据/ }))
    fireEvent.click(screen.getByRole('button', { name: '下载备份文件' }))
    await waitFor(() => expect(global.fetch).toHaveBeenCalledWith(
      '/api/admin/backup?redact=1',
      expect.objectContaining({ credentials: 'same-origin' }),
    ))
    createObj.mockRestore()
    revokeObj.mockRestore()

    fireEvent.click(screen.getByRole('tab', { name: '系统信息' }))
    await waitFor(() => expect(screen.getByText('全量配置模板')).toBeTruthy())
    expect(screen.getByText('singbox.json')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: '重新加载模板' }))
    await waitFor(() => expect(screen.getByText('clash.yaml')).toBeTruthy())
    expect(screen.getByText('/api/admin/*')).toBeTruthy()
    expect(screen.getByText('/healthz')).toBeTruthy()
  })
})

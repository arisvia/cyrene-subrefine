import { createRoot, createSignal } from 'solid-js'
import { api, apiPost } from '@/lib/api'
import type { FamilyOptions, TemplateOptions } from '@/types/domain'

const EMPTY_FAMILY: FamilyOptions = { available: false, inbounds: [] }
const EMPTY: TemplateOptions = { dir_configured: false, singbox: EMPTY_FAMILY, clash: EMPTY_FAMILY }

export interface TemplatesStore {
  options: () => TemplateOptions
  reloading: () => boolean
  load: () => Promise<void>
  reload: () => Promise<{ ok: boolean; error?: string }>
}

function normalizeOptions(raw: Partial<TemplateOptions>): TemplateOptions {
  return {
    dir_configured: Boolean(raw.dir_configured),
    singbox: { ...EMPTY_FAMILY, ...raw.singbox },
    clash: { ...EMPTY_FAMILY, ...raw.clash },
    singbox_file: raw.singbox_file,
    clash_file: raw.clash_file,
  }
}

function createTemplatesStore(): TemplatesStore {
  const [options, setOptions] = createSignal<TemplateOptions>(EMPTY)
  const [reloading, setReloading] = createSignal(false)

  async function load() {
    try {
      const raw = await api<Partial<TemplateOptions>>('/api/admin/templates')
      setOptions(normalizeOptions(raw))
    } catch {
      setOptions(EMPTY)
    }
  }

  async function reload(): Promise<{ ok: boolean; error?: string }> {
    setReloading(true)
    try {
      const raw = await apiPost<Partial<TemplateOptions>>('/api/admin/templates/reload', {}, { silent: true })
      setOptions(normalizeOptions(raw))
      return { ok: true }
    } catch (err) {
      return { ok: false, error: err instanceof Error ? err.message : 'reload failed' }
    } finally {
      setReloading(false)
    }
  }

  return { options, reloading, load, reload }
}

let store: TemplatesStore | undefined

export function useTemplatesStore(): TemplatesStore {
  if (!store) store = createRoot(createTemplatesStore)
  return store
}

import { createSignal } from 'solid-js'
import { setUILocale } from 'cyrene-ui'
import type { Locale, I18nKey } from './types'
import { zhCN } from './zh-CN'
import { enUS } from './en-US'

export * from './types'

const STORAGE_KEY = 'cyrene-subrefine_locale'

function getInitialLocale(): Locale {
  let initial: Locale = 'zh-CN'
  if (typeof window !== 'undefined' && window.localStorage) {
    try {
      const saved = window.localStorage.getItem(STORAGE_KEY)
      if (saved === 'zh-CN' || saved === 'en-US') {
        initial = saved
      }
    } catch {
      // ignore
    }
  } else if (typeof navigator !== 'undefined' && typeof navigator.language === 'string') {
    initial = navigator.language.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en-US'
  }
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = initial === 'zh-CN' ? 'zh' : 'en'
  }
  setUILocale(initial)
  return initial
}
const [currentLocale, setCurrentLocale] = createSignal<Locale>(getInitialLocale())

export function locale(): Locale {
  return currentLocale()
}

export function setLocale(l: Locale) {
  setCurrentLocale(l)
  setUILocale(l)
  if (typeof window !== 'undefined' && window.localStorage) {
    window.localStorage.setItem(STORAGE_KEY, l)
  }
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = l === 'zh-CN' ? 'zh' : 'en'
  }
}

export function toggleLocale() {
  setLocale(currentLocale() === 'zh-CN' ? 'en-US' : 'zh-CN')
}

function resolveKey(dict: unknown, path: string): string | undefined {
  let val: unknown = dict
  for (const seg of path.split('.')) {
    if (val && typeof val === 'object' && seg in val) {
      val = (val as Record<string, unknown>)[seg]
    } else {
      return undefined
    }
  }
  return typeof val === 'string' ? val : undefined
}

export function t(path: I18nKey, params?: Record<string, string | number>): string {
  const loc = currentLocale()
  const dict = loc === 'en-US' ? enUS : zhCN
  const val = resolveKey(dict, path) ?? (loc === 'en-US' ? resolveKey(zhCN, path) : undefined)
  if (val === undefined) return path
  if (!params) return val
  return val.replace(/\{(\w+)\}/g, (_, k) => (k in params ? String(params[k]) : `{${k}}`))
}

export function useI18n() {
  return {
    locale,
    setLocale,
    toggleLocale,
    t,
  }
}

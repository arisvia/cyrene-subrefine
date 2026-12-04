import type { I18nKey, t as translate } from '@/i18n'
import type { PipelineType } from '@/types/domain'

const STEP_LABEL_KEYS: Record<PipelineType, I18nKey> = {
  deduplicate: 'pipeline.type.deduplicate',
  filter: 'pipeline.type.filter',
  rename: 'pipeline.type.rename',
  decorate: 'pipeline.type.decorate',
  sort: 'pipeline.type.sort',
  flag: 'pipeline.type.flag',
}

export function pipelineStepLabel(type: string, t: typeof translate): string {
  const key = (STEP_LABEL_KEYS as Record<string, I18nKey | undefined>)[type]
  return key ? t(key) : type
}

export function formatPipelineChain(steps: ReadonlyArray<{ type: string }> | undefined, t: typeof translate): string {
  if (!steps?.length) return t('pipeline.empty')
  return steps.map(s => pipelineStepLabel(s.type, t)).join(' → ')
}

export function formatNumber(n: number | undefined | null): string {
  if (n == null || isNaN(n)) return '0'
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + 'M'
  if (n >= 1_000) return (n / 1_000).toFixed(1) + 'K'
  // 若包含非整型微量浮点，四舍五入至多保留 1 位小数，避免 42.0059 撑破布局
  if (!Number.isInteger(n)) return (Math.round(n * 10) / 10).toString()
  return String(n)
}

export function formatBytes(bytes: number | undefined | null): string {
  const b = Math.max(0, Number(bytes) || 0)
  if (b < 1024) return `${b} B`
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(2)} MB`
  if (b < 1024 * 1024 * 1024 * 1024) return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`
  return `${(b / (1024 * 1024 * 1024 * 1024)).toFixed(2)} TB`
}

// formatExpiry renders a subscription-userinfo `expire` (unix seconds) as a
// short local date; 0/absent means the upstream does not report one.
export function formatExpiry(unix: number | undefined | null): string {
  if (!unix) return ''
  const d = new Date(unix * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export type TimeAgoUnits = {
  justNow: string
  minutesAgo: (m: number) => string
  hoursAgo: (h: number) => string
  daysAgo: (d: number) => string
}

// Keep the caller's `() => timeUnitsFor(t)` shape: reading `t` eagerly would
// freeze the strings against the locale that was active at setup.
export function timeUnitsFor(t: typeof translate): TimeAgoUnits {
  return {
    justNow: t('time.justNow'),
    minutesAgo: m => t('time.minutesAgo', { m }),
    hoursAgo: h => t('time.hoursAgo', { h }),
    daysAgo: d => t('time.daysAgo', { d }),
  }
}

const DEFAULT_TIME_AGO: TimeAgoUnits = {
  justNow: 'just now',
  minutesAgo: m => `${m}m ago`,
  hoursAgo: h => `${h}h ago`,
  daysAgo: d => `${d}d ago`,
}

export function timeAgo(dateOrUnix: string | number | undefined | null, units: TimeAgoUnits = DEFAULT_TIME_AGO): string {
  if (dateOrUnix === undefined || dateOrUnix === null || dateOrUnix === '') return '—'
  const ts = typeof dateOrUnix === 'number'
    ? (dateOrUnix < 1e12 ? dateOrUnix * 1000 : dateOrUnix)
    : new Date(dateOrUnix).getTime()
  const diff = Date.now() - ts
  if (Number.isNaN(diff)) return '—'
  const mins = Math.floor(diff / 60000)
  if (mins < 1) return units.justNow
  if (mins < 60) return units.minutesAgo(mins)
  const hours = Math.floor(mins / 60)
  if (hours < 24) return units.hoursAgo(hours)
  return units.daysAgo(Math.floor(hours / 24))
}

export function maskKey(key: string): string {
  if (!key || key.length < 12) return key || ''
  return key.slice(0, 8) + '…' + key.slice(-4)
}
export function formatVersion(v: string | undefined | null): string {
  if (!v) return 'dev'
  const match = v.match(/^v?(\d+\.\d+\.\d+)(?:-\d{14}-([a-f0-9]{7,}))?/)
  if (match) {
    const semver = match[1]
    const commit = match[2]
    if (commit) return `${semver} (${commit.slice(0, 7)})`
    return semver
  }
  return v
}

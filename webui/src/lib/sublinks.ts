
import type { I18nKey } from '@/i18n'

export type DeliveryTarget = 'sing-box' | 'clash' | 'uri'

export interface DeliveryOption {
  target: DeliveryTarget
  label: string
  /** i18n key describing what the target serves; resolved with t() at render. */
  hintKey: I18nKey
}

/** The three shapes internal/api.DetectTarget negotiates, in client popularity order. */
export const DELIVERY_OPTIONS: DeliveryOption[] = [
  { target: 'sing-box', label: 'sing-box', hintKey: 'subs.hintSingbox' },
  { target: 'clash', label: 'Clash.Meta', hintKey: 'subs.hintClash' },
  { target: 'uri', label: 'Base64', hintKey: 'subs.hintUri' },
]

/** Full-config delivery switches baked into the link. Empty/undefined opts
 *  produce the plain node fragment. */
export interface DeliveryOpts {
  /** request the complete templated config instead of the fragment */
  full?: boolean
  /** inbound kinds to keep (mixed / tun / tproxy); only meaningful with full */
  inbounds?: string[]
  /** force IPv6 posture; undefined leaves the template default */
  ipv6?: boolean
  /** client platform, for template keys guarded by "$platform"; undefined
   *  keeps every guarded key (the server's backward-compatible default) */
  platform?: DeliveryPlatform
}

/** Platforms a template's "$platform" guard can name. "openwrt" and "linux"
 *  keep route.default_mark (a tproxy OUTPUT chain exists); the rest have no
 *  such chain, so the key is dropped for them. */
export const DELIVERY_PLATFORMS = [
  { value: 'openwrt', label: 'OpenWrt' },
  { value: 'linux', label: 'Linux' },
  { value: 'macos', label: 'macOS' },
  { value: 'windows', label: 'Windows' },
  { value: 'android', label: 'Android' },
  { value: 'ios', label: 'iOS' },
] as const

export type DeliveryPlatform = (typeof DELIVERY_PLATFORMS)[number]['value']

/**
 * Absolute delivery URL. The sub token rides in the query because that is what
 * every proxy client supports when a subscription is pasted as a URL. The
 * full-config switches live here, not on the subscription: one subscription
 * serves the fragment and any option combination simultaneously.
 */
export function deliveryUrl(id: string, token: string, target: DeliveryTarget, opts: DeliveryOpts = {}): string {
  const q = new URLSearchParams({ token, target })
  if (opts.full) {
    q.set('full', '1')
    if (opts.inbounds !== undefined) {
      q.set('inbounds', opts.inbounds.length ? opts.inbounds.join(',') : 'none')
    }
    if (opts.ipv6 !== undefined) q.set('ipv6', opts.ipv6 ? '1' : '0')
    // An empty platform means "keep every guarded key", which is what the
    // server does when the param is absent — so omit it rather than send "".
    if (opts.platform) q.set('platform', opts.platform)
  }
  return `${location.origin}/s/${encodeURIComponent(id)}?${q.toString()}`
}

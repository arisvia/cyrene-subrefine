import { describe, expect, it } from 'vitest'
import { DELIVERY_OPTIONS, DELIVERY_PLATFORMS, deliveryUrl } from '../sublinks'

describe('deliveryUrl', () => {
  it('encodes tokens that carry URL-active characters', () => {
    const url = deliveryUrl('hk', 'a+b/c?d=e', 'sing-box')
    expect(url).toBe('http://localhost:3000/s/hk?token=a%2Bb%2Fc%3Fd%3De&target=sing-box')
  })

  it('percent-escapes an id that could otherwise add path segments', () => {
    expect(deliveryUrl('a/b', 't', 'clash')).toContain('/s/a%2Fb?')
  })

  it('offers exactly the three targets the server negotiates', () => {
    expect(DELIVERY_OPTIONS.map(o => o.target)).toEqual(['sing-box', 'clash', 'uri'])
  })

  it('encodes explicit empty inbounds as none while preserving omitted default', () => {
    const omitted = deliveryUrl('hk', 't', 'sing-box', { full: true })
    expect(omitted).not.toContain('inbounds=')

    const empty = deliveryUrl('hk', 't', 'sing-box', { full: true, inbounds: [] })
    expect(empty).toContain('inbounds=none')
  })

  it('carries the platform so the server can resolve $platform guards', () => {
    const url = deliveryUrl('hk', 't', 'sing-box', { full: true, platform: 'openwrt' })
    expect(url).toContain('platform=openwrt')
  })

  it('omits the platform when unset, leaving the server default of keeping every guarded key', () => {
    expect(deliveryUrl('hk', 't', 'sing-box', { full: true })).not.toContain('platform=')
  })

  it('never emits a platform on the fragment form, which has no template to guard', () => {
    expect(deliveryUrl('hk', 't', 'sing-box', { platform: 'windows' })).not.toContain('platform=')
  })

  it('offers only platforms the templates can name', () => {
    expect(DELIVERY_PLATFORMS.map(p => p.value)).toEqual([
      'openwrt', 'linux', 'macos', 'windows', 'android', 'ios',
    ])
  })
})

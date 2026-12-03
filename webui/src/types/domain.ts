// Shared UI types. The proxy/pipeline shapes mirror the Go JSON emitted by
// internal/core/model.ProxyNode and internal/storage.Subscription.

export type BadgeTone =
  | 'green' | 'amber' | 'red' | 'gray' | 'blue' | 'purple'
  | 'cyan' | 'pink' | 'violet' | 'teal' | 'rose' | 'orange' | 'indigo'

/** Canonical protocol ids produced by internal/core/model. */
export type Protocol =
  | 'shadowsocks' | 'vmess' | 'vless' | 'trojan' | 'hysteria2' | 'tuic' | 'wireguard' | 'anytls'

export type PipelineType = 'deduplicate' | 'filter' | 'rename' | 'decorate' | 'sort' | 'flag'

export interface ProxyNode {
  tag: string
  type: Protocol
  server: string
  port: number
  password?: string
  uuid?: string
  method?: string
  plugin?: string
  plugin_opts?: Record<string, string>
  alter_id?: number
  cipher?: string
  network?: string
  path?: string
  host?: string
  headers?: Record<string, string>
  service_name?: string
  max_early_data?: number
  early_data_header?: string
  security?: string
  server_name?: string
  insecure?: boolean
  disable_sni?: boolean
  alpn?: string[]
  fingerprint?: string
  public_key?: string
  short_id?: string
  spider_x?: string
  flow?: string
  up_mbps?: number
  down_mbps?: number
  obfs_type?: string
  obfs_pass?: string
  ports?: string
  hop_interval?: string
  congestion_control?: string
  udp_relay_mode?: string
  zero_rtt_handshake?: boolean
  private_key?: string
  peer_public_key?: string
  pre_shared_key?: string
  local_addr?: string[]
  mtu?: number
  reserved?: number[]
  udp?: boolean
  detour?: string
  extra?: Record<string, string>
}

export interface PipelineStep {
  type: PipelineType
  pattern?: string
  repl?: string
  include?: string
  exclude?: string
  types?: Protocol[]
  fingerprint?: string
  detour?: string
  insecure?: boolean
  by?: 'tag' | 'protocol'
  order?: 'asc' | 'desc'
  flag_mode?: 'add' | 'remove' | 'normalize'
}

/** A global delivery credential, shared by any number of subscriptions. */
export interface DeliveryKey {
  id: string
  name: string
  token: string
  created_at: number
  updated_at: number
}

/** Admin view of a key plus the subscription ids attaching it. */
export interface AdminKey extends DeliveryKey {
  in_use: string[]
}

/** Attaches a global key to a subscription; the blacklist is per pair. */
export interface SubKeyRef {
  id: string
  /** ProxyNode identity hashes withheld from this key's deliveries. */
  disabled?: string[]
}

export interface Subscription {
  id: string
  name: string
  /** Mirrors the first attached key's token (kept in sync by the server). */
  token: string
  keys?: SubKeyRef[]
  sources: string[]
  user_agent?: string
  pipeline: PipelineStep[]
  enabled: boolean
  created_at: number
  updated_at: number
}

/** Per-family full-config capability reported by the server. */
export interface FamilyOptions {
  available: boolean
  inbounds: string[]
}

export interface TemplateOptions {
  singbox: FamilyOptions
  clash: FamilyOptions
}

/** Upstream account metadata (subscription-userinfo), bytes + unix seconds. */
export interface SubscriptionInfo {
  upload?: number
  download?: number
  total?: number
  expire?: number
  update_interval?: number
  reported?: boolean
}

/** One source's own numbers with the URL they came from. */
export interface SourceInfo extends SubscriptionInfo {
  source: string
  nodes?: number
  error?: string
}

export interface NodePreview {
  id: string
  count: number
  nodes: ProxyNode[]
  /** Wire-optional (older builds omit it), index-aligned with nodes via the store. */
  uris?: string[]
  /** Stable node identities, index-aligned with nodes; keys blacklist these. */
  ids?: string[]
  /** Merged account metadata from the upstreams; absent when none reported. */
  userinfo?: SubscriptionInfo
  /** Per-source account breakdown for the console. */
  sources?: SourceInfo[]
}

export interface AdminInfo {
  status: string
  /** Service identity reported by the backend, e.g. "cyrene-subrefine". */
  name?: string
  version: string
  host: string
  port: number
}

/** Shorthand spellings users type; resolved server-side by the pipeline alias table. */
export const PROTOCOLS: Protocol[] = ['shadowsocks', 'vmess', 'vless', 'trojan', 'hysteria2', 'tuic', 'wireguard', 'anytls']

export const PROTOCOL_LABELS: Record<Protocol, string> = {
  shadowsocks: 'Shadowsocks',
  vmess: 'VMess',
  vless: 'VLESS',
  trojan: 'Trojan',
  hysteria2: 'Hysteria2',
  tuic: 'TUIC',
  wireguard: 'WireGuard',
  anytls: 'AnyTLS',
}

export const PROTOCOL_TONES: Record<Protocol, BadgeTone> = {
  shadowsocks: 'blue',
  vmess: 'violet',
  vless: 'indigo',
  trojan: 'amber',
  hysteria2: 'rose',
  tuic: 'cyan',
  wireguard: 'teal',
  anytls: 'green',
}

/** uTLS fingerprints offered by the decorate operator (sing-box / mihomo set). */
export const FINGERPRINTS = ['chrome', 'firefox', 'safari', 'edge', 'ios', 'android', 'random']

package model

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
)

// Protocol identifiers
const (
	ProtoShadowsocks = "shadowsocks"
	ProtoVLESS       = "vless"
	ProtoVMess       = "vmess"
	ProtoTrojan      = "trojan"
	ProtoHysteria2   = "hysteria2"
	ProtoWireGuard   = "wireguard"
	ProtoAnyTLS      = "anytls"
	ProtoTUIC        = "tuic"
)

// Transport types
const (
	TransportTCP         = "tcp"
	TransportWS          = "ws"
	TransportGRPC        = "grpc"
	TransportHTTP        = "http"
	TransportH2          = "h2"
	TransportHTTPUpgrade = "httpupgrade"
)

// TLS security types
const (
	SecurityNone    = "none"
	SecurityTLS     = "tls"
	SecurityReality = "reality"
)

// ProxyNode represents a universal parsed proxy node.
type ProxyNode struct {
	Tag      string `json:"tag"`
	Type     string `json:"type"`
	Server   string `json:"server"`
	Port     int    `json:"port"`
	Password string `json:"password,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Method   string `json:"method,omitempty"` // Shadowsocks cipher

	// Shadowsocks SIP003 plugin options (canonical plugin name, e.g. obfs-local, v2ray-plugin)
	Plugin     string            `json:"plugin,omitempty"`
	PluginOpts map[string]string `json:"plugin_opts,omitempty"`

	// VMess options
	AlterID int    `json:"alter_id,omitempty"`
	Cipher  string `json:"cipher,omitempty"`

	// Transport options
	Network         string            `json:"network,omitempty"` // tcp, ws, grpc, http, h2, httpupgrade
	Path            string            `json:"path,omitempty"`    // WS/HTTP path
	Host            string            `json:"host,omitempty"`    // WS/HTTP host header
	Headers         map[string]string `json:"headers,omitempty"`
	ServiceName     string            `json:"service_name,omitempty"` // gRPC serviceName
	MaxEarlyData    int               `json:"max_early_data,omitempty"`
	EarlyDataHeader string            `json:"early_data_header,omitempty"`

	// TLS & Reality options
	Security    string   `json:"security,omitempty"` // tls, reality, none
	ServerName  string   `json:"server_name,omitempty"`
	Insecure    bool     `json:"insecure,omitempty"`
	DisableSNI  bool     `json:"disable_sni,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"` // uTLS fingerprint (chrome, etc.)
	PublicKey   string   `json:"public_key,omitempty"`  // Reality pbk
	ShortID     string   `json:"short_id,omitempty"`    // Reality sid
	SpiderX     string   `json:"spider_x,omitempty"`    // Reality spx

	// Flow (e.g. xtls-rprx-vision for VLESS)
	Flow string `json:"flow,omitempty"`

	// Hysteria2 options
	UpMbps      int    `json:"up_mbps,omitempty"`
	DownMbps    int    `json:"down_mbps,omitempty"`
	ObfsType    string `json:"obfs_type,omitempty"`
	ObfsPass    string `json:"obfs_pass,omitempty"`
	Ports       string `json:"ports,omitempty"`        // Port hopping list/range, e.g. "20000-30000"
	HopInterval string `json:"hop_interval,omitempty"` // Port hopping interval, e.g. "30s"

	// TUIC options
	CongestionControl string `json:"congestion_control,omitempty"`
	UDPRelayMode      string `json:"udp_relay_mode,omitempty"`
	ZeroRTTHandshake  bool   `json:"zero_rtt_handshake,omitempty"`

	// WireGuard options
	PrivateKey   string   `json:"private_key,omitempty"`
	LocalAddr    []string `json:"local_addr,omitempty"`
	PeerPubKey   string   `json:"peer_public_key,omitempty"`
	PreSharedKey string   `json:"pre_shared_key,omitempty"`
	MTU          int      `json:"mtu,omitempty"`
	Reserved     []uint8  `json:"reserved,omitempty"`

	// Common / metadata
	UDP    *bool             `json:"udp,omitempty"`
	Detour string            `json:"detour,omitempty"`
	Extra  map[string]string `json:"extra,omitempty"`
}

// HeaderHost returns Host, falling back to any case-insensitive "Host" header.
func (n *ProxyNode) HeaderHost() string {
	if n.Host != "" {
		return n.Host
	}
	for k, v := range n.Headers {
		if strings.EqualFold(k, "Host") && v != "" {
			return v
		}
	}
	return ""
}

// Identity returns a stable short hash of the node's connection parameters.
// It deliberately excludes the tag and any decoration (fingerprint, detour), so
// pipeline renames/decorations never move it, and per-key node disable lists
// survive upstream refreshes. If the upstream genuinely changes endpoint,
// transport, security, or credentials, the identity changes with the node.
func (n *ProxyNode) Identity() string {
	parts := []string{
		n.Type, n.Server, strconv.Itoa(n.Port), n.Ports,
		n.UUID, n.Password, n.Method, n.Cipher, strconv.Itoa(n.AlterID),
		n.Network, n.Path, n.HeaderHost(), n.ServiceName,
		n.Security, n.ServerName, n.PublicKey, n.ShortID, n.Flow,
		n.Plugin, formatSortedMap(n.PluginOpts),
		n.PrivateKey, n.PeerPubKey, n.PreSharedKey, n.ObfsPass,
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:12]
}

func formatSortedMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(m[k])
	}
	return b.String()
}

// FilterDisabled drops nodes whose Identity() appears in disabled. It returns
// the original slice untouched when the blacklist is empty, and never mutates
// the input - the full set stays shared in the delivery cache.
func FilterDisabled(nodes []*ProxyNode, disabled []string) []*ProxyNode {
	if len(disabled) == 0 {
		return nodes
	}
	drop := make(map[string]bool, len(disabled))
	for _, d := range disabled {
		drop[d] = true
	}
	out := make([]*ProxyNode, 0, len(nodes))
	for _, n := range nodes {
		if !drop[n.Identity()] {
			out = append(out, n)
		}
	}
	return out
}

// Clone creates a deep copy of the node's mutable fields.
func (n *ProxyNode) Clone() *ProxyNode {
	if n == nil {
		return nil
	}
	cpy := *n
	if len(n.ALPN) > 0 {
		cpy.ALPN = append([]string(nil), n.ALPN...)
	}
	if len(n.LocalAddr) > 0 {
		cpy.LocalAddr = append([]string(nil), n.LocalAddr...)
	}
	if len(n.Reserved) > 0 {
		cpy.Reserved = append([]uint8(nil), n.Reserved...)
	}
	if n.UDP != nil {
		u := *n.UDP
		cpy.UDP = &u
	}
	if len(n.Headers) > 0 {
		cpy.Headers = make(map[string]string, len(n.Headers))
		for k, v := range n.Headers {
			cpy.Headers[k] = v
		}
	}
	if len(n.PluginOpts) > 0 {
		cpy.PluginOpts = make(map[string]string, len(n.PluginOpts))
		for k, v := range n.PluginOpts {
			cpy.PluginOpts[k] = v
		}
	}
	if len(n.Extra) > 0 {
		cpy.Extra = make(map[string]string, len(n.Extra))
		for k, v := range n.Extra {
			cpy.Extra[k] = v
		}
	}
	return &cpy
}

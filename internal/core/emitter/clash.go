package emitter

import (
	"fmt"
	"net"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"gopkg.in/yaml.v3"
)

// ToClashProxy converts a single ProxyNode into a Clash.Meta compatible map.
func ToClashProxy(n *model.ProxyNode) (map[string]any, error) {
	if n == nil {
		return nil, fmt.Errorf("nil proxy node")
	}

	p := map[string]any{
		"name":   n.Tag,
		"server": n.Server,
		"port":   n.Port,
	}
	if n.UDP != nil {
		p["udp"] = *n.UDP
	}
	if n.Detour != "" {
		p["dialer-proxy"] = n.Detour
	}

	switch n.Type {
	case model.ProtoShadowsocks:
		p["type"] = "ss"
		p["cipher"] = n.Method
		p["password"] = n.Password
		if n.Plugin != "" {
			plugin := n.Plugin
			if plugin == "obfs-local" {
				plugin = "obfs"
			}
			p["plugin"] = plugin
			if len(n.PluginOpts) > 0 {
				opts := make(map[string]any, len(n.PluginOpts))
				for k, v := range n.PluginOpts {
					switch strings.ToLower(v) {
					case "true":
						opts[k] = true
					case "false":
						opts[k] = false
					default:
						opts[k] = v
					}
				}
				p["plugin-opts"] = opts
			}
		}

	case model.ProtoVLESS:
		p["type"] = "vless"
		p["uuid"] = n.UUID
		if n.Flow != "" {
			p["flow"] = n.Flow
		}
		if n.ServerName != "" {
			p["servername"] = n.ServerName
		}
		if n.Fingerprint != "" {
			p["client-fingerprint"] = n.Fingerprint
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}
		if n.Security == model.SecurityTLS || n.Security == model.SecurityReality {
			p["tls"] = true
		}
		if n.Security == model.SecurityReality {
			ro := map[string]any{"public-key": n.PublicKey}
			if n.ShortID != "" {
				ro["short-id"] = n.ShortID
			}
			p["reality-opts"] = ro
		}
		applyClashTransport(p, n)

	case model.ProtoTrojan:
		p["type"] = "trojan"
		p["password"] = n.Password
		if n.ServerName != "" {
			p["sni"] = n.ServerName
		}
		if n.Fingerprint != "" {
			p["client-fingerprint"] = n.Fingerprint
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}
		applyClashTransport(p, n)

	case model.ProtoAnyTLS:
		p["type"] = "anytls"
		p["password"] = n.Password
		if n.ServerName != "" {
			p["sni"] = n.ServerName
		}
		if n.Fingerprint != "" {
			p["client-fingerprint"] = n.Fingerprint
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}

	case model.ProtoHysteria2:
		p["type"] = "hysteria2"
		p["password"] = n.Password
		if n.ServerName != "" {
			p["sni"] = n.ServerName
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}
		if n.UpMbps > 0 {
			p["up"] = n.UpMbps
		}
		if n.DownMbps > 0 {
			p["down"] = n.DownMbps
		}
		if n.ObfsType != "" {
			p["obfs"] = n.ObfsType
			if n.ObfsPass != "" {
				p["obfs-password"] = n.ObfsPass
			}
		}
		if n.Ports != "" {
			p["ports"] = n.Ports
		}
		if n.HopInterval != "" {
			p["hop-interval"] = n.HopInterval
		}

	case model.ProtoTUIC:
		p["type"] = "tuic"
		p["uuid"] = n.UUID
		p["password"] = n.Password
		if n.ServerName != "" {
			p["sni"] = n.ServerName
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if n.DisableSNI {
			p["disable-sni"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}
		if n.CongestionControl != "" {
			p["congestion-controller"] = n.CongestionControl
		}
		if n.UDPRelayMode != "" {
			p["udp-relay-mode"] = n.UDPRelayMode
		}
		if n.ZeroRTTHandshake {
			p["reduce-rtt"] = true
		}
		if n.UDP == nil {
			p["udp"] = true
		}

	case model.ProtoVMess:
		p["type"] = "vmess"
		p["uuid"] = n.UUID
		p["alterId"] = n.AlterID
		cipher := n.Cipher
		if cipher == "" {
			cipher = "auto"
		}
		p["cipher"] = cipher
		if n.ServerName != "" {
			p["servername"] = n.ServerName
		}
		if n.Fingerprint != "" {
			p["client-fingerprint"] = n.Fingerprint
		}
		if n.Insecure {
			p["skip-cert-verify"] = true
		}
		if len(n.ALPN) > 0 {
			p["alpn"] = n.ALPN
		}
		if n.Security == model.SecurityTLS {
			p["tls"] = true
		}
		applyClashTransport(p, n)

	case model.ProtoWireGuard:
		p["type"] = "wireguard"
		if n.PeerPubKey != "" {
			p["public-key"] = n.PeerPubKey
		}
		if n.PrivateKey != "" {
			p["private-key"] = n.PrivateKey
		}
		if n.PreSharedKey != "" {
			p["pre-shared-key"] = n.PreSharedKey
		}
		for _, addr := range n.LocalAddr {
			ipStr, _, err := net.ParseCIDR(strings.TrimSpace(addr))
			var parsed net.IP
			if err == nil {
				parsed = ipStr
			} else {
				parsed = net.ParseIP(strings.TrimSpace(addr))
			}
			if parsed != nil && parsed.To4() == nil {
				if _, exists := p["ipv6"]; !exists {
					p["ipv6"] = addr
				}
			} else if _, exists := p["ip"]; !exists {
				p["ip"] = addr
			}
		}
		if n.MTU > 0 {
			p["mtu"] = n.MTU
		}
		if len(n.Reserved) > 0 {
			res := make([]int, len(n.Reserved))
			for i, b := range n.Reserved {
				res[i] = int(b)
			}
			p["reserved"] = res
		}
		if n.UDP == nil {
			p["udp"] = true
		}

	default:
		return nil, fmt.Errorf("unsupported clash proxy type: %s", n.Type)
	}

	return p, nil
}

func applyClashTransport(p map[string]any, n *model.ProxyNode) {
	if n.Network == "" || n.Network == model.TransportTCP {
		return
	}
	netName := n.Network
	if netName == model.TransportHTTPUpgrade {
		// Mihomo represents HTTPUpgrade over ws-opts with v2ray-http-upgrade: true.
		netName = model.TransportWS
	}
	p["network"] = netName

	switch n.Network {
	case model.TransportWS, model.TransportHTTPUpgrade:
		wsOpts := map[string]any{}
		if n.Path != "" {
			wsOpts["path"] = n.Path
		}
		if len(n.Headers) > 0 {
			wsOpts["headers"] = n.Headers
		} else if host := n.HeaderHost(); host != "" {
			wsOpts["headers"] = map[string]string{"Host": host}
		}
		if n.Network == model.TransportHTTPUpgrade {
			wsOpts["v2ray-http-upgrade"] = true
		} else {
			if n.MaxEarlyData > 0 {
				wsOpts["max-early-data"] = n.MaxEarlyData
			}
			if n.EarlyDataHeader != "" {
				wsOpts["early-data-header-name"] = n.EarlyDataHeader
			}
		}
		if len(wsOpts) > 0 {
			p["ws-opts"] = wsOpts
		}

	case model.TransportGRPC:
		if n.ServiceName != "" {
			p["grpc-opts"] = map[string]any{
				"grpc-service-name": n.ServiceName,
			}
		}

	case model.TransportH2:
		h2Opts := map[string]any{}
		if n.Path != "" {
			h2Opts["path"] = n.Path
		}
		if host := n.HeaderHost(); host != "" {
			h2Opts["host"] = []string{host}
		}
		if len(h2Opts) > 0 {
			p["h2-opts"] = h2Opts
		}

	case model.TransportHTTP:
		httpOpts := map[string]any{}
		if n.Path != "" {
			httpOpts["path"] = []string{n.Path}
		}
		if len(n.Headers) > 0 {
			hdr := make(map[string][]string, len(n.Headers))
			for k, v := range n.Headers {
				hdr[k] = []string{v}
			}
			httpOpts["headers"] = hdr
		} else if host := n.HeaderHost(); host != "" {
			httpOpts["headers"] = map[string][]string{"Host": {host}}
		}
		if len(httpOpts) > 0 {
			p["http-opts"] = httpOpts
		}
	}
}

// ToClashYAML serializes nodes into a bare Clash.Meta proxy list — the
// fragment form. It carries ONLY the nodes (no proxy-groups, no rules, no
// listeners): a fragment is meant to be imported as a provider or merged into
// a client's own config, so anything beyond the node list is noise. The
// complete, loadable configuration (groups, rules, inbounds) is the
// full-template render path, not this one.
func ToClashYAML(nodes []*model.ProxyNode) ([]byte, error) {
	proxies := make([]map[string]any, 0, len(nodes))
	used := map[string]int{}
	for _, n := range nodes {
		if n == nil {
			continue
		}
		cpy := n.Clone()
		cpy.Tag = ensureUniqueTag(used, cpy.Tag)
		if p, err := ToClashProxy(cpy); err == nil && p != nil {
			proxies = append(proxies, p)
		}
	}
	return yaml.Marshal(map[string]any{"proxies": proxies})
}

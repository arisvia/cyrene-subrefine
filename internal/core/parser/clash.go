package parser

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"gopkg.in/yaml.v3"
)

type clashFile struct {
	Proxies []map[string]any `yaml:"proxies"`
}

// ParseClash parses Clash / Clash.Meta YAML into ProxyNodes.
func ParseClash(data []byte) ([]*model.ProxyNode, error) {
	var cf clashFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		// Try parsing as array directly
		var arr []map[string]any
		if err2 := yaml.Unmarshal(data, &arr); err2 != nil {
			return nil, fmt.Errorf("invalid clash yaml: %w", err)
		}
		cf.Proxies = arr
	}

	var nodes []*model.ProxyNode
	for _, p := range cf.Proxies {
		node, err := parseClashProxy(p)
		if err == nil && node != nil {
			nodes = append(nodes, node)
		}
	}

	return nodes, nil
}

func parseClashProxy(m map[string]any) (*model.ProxyNode, error) {
	proto := strings.ToLower(getString(m, "type"))
	tag := getString(m, "name")
	server := getString(m, "server")
	port := getInt(m, "port")

	// Hysteria2 may declare `ports` instead of a single `port`; WireGuard may
	// place endpoint details inside `peers[0]`.
	var wgPeer map[string]any
	if proto == "wireguard" {
		if peers, ok := m["peers"].([]any); ok && len(peers) > 0 {
			if p0, ok := peers[0].(map[string]any); ok {
				wgPeer = p0
				if server == "" {
					server = getString(p0, "server")
				}
				if port <= 0 {
					port = getInt(p0, "port")
				}
			}
		}
	}
	if proto == "hysteria2" && port <= 0 {
		if ports := getString(m, "ports"); ports != "" {
			port = firstPortFromRange(ports)
		}
	}

	if server == "" || port <= 0 {
		return nil, fmt.Errorf("missing server or port")
	}

	udpPtr := getBoolPtr(m, "udp")
	detour := getString(m, "dialer-proxy")

	switch proto {
	case "ss":
		node := &model.ProxyNode{
			Tag:      tag,
			Type:     model.ProtoShadowsocks,
			Server:   server,
			Port:     port,
			Method:   getString(m, "cipher"),
			Password: getString(m, "password"),
			UDP:      udpPtr,
			Detour:   detour,
		}
		if plugin := model.CanonicalPlugin(getString(m, "plugin")); plugin != "" {
			node.Plugin = plugin
			if opts, ok := m["plugin-opts"].(map[string]any); ok && len(opts) > 0 {
				node.PluginOpts = make(map[string]string, len(opts))
				for k, v := range opts {
					node.PluginOpts[k] = fmt.Sprint(v)
				}
			}
		}
		return node, nil

	case "vless":
		node := &model.ProxyNode{
			Tag:         tag,
			Type:        model.ProtoVLESS,
			Server:      server,
			Port:        port,
			UUID:        getString(m, "uuid"),
			Flow:        getString(m, "flow"),
			Network:     model.TransportTCP,
			Fingerprint: getString(m, "client-fingerprint"),
			ServerName:  firstNonEmpty(getString(m, "servername"), getString(m, "sni")),
			Insecure:    getBool(m, "skip-cert-verify"),
			ALPN:        getStringSlice(m, "alpn"),
			UDP:         udpPtr,
			Detour:      detour,
		}
		if getBool(m, "tls") {
			node.Security = model.SecurityTLS
		}
		if realityOpts, ok := m["reality-opts"].(map[string]any); ok {
			node.Security = model.SecurityReality
			node.PublicKey = getString(realityOpts, "public-key")
			node.ShortID = getString(realityOpts, "short-id")
		}
		parseClashTransport(node, m)
		return node, nil

	case "trojan":
		node := &model.ProxyNode{
			Tag:         tag,
			Type:        model.ProtoTrojan,
			Server:      server,
			Port:        port,
			Password:    getString(m, "password"),
			Security:    model.SecurityTLS,
			Fingerprint: getString(m, "client-fingerprint"),
			ServerName:  firstNonEmpty(getString(m, "sni"), getString(m, "servername")),
			Insecure:    getBool(m, "skip-cert-verify"),
			ALPN:        getStringSlice(m, "alpn"),
			Network:     model.TransportTCP,
			UDP:         udpPtr,
			Detour:      detour,
		}
		parseClashTransport(node, m)
		return node, nil

	case "anytls":
		return &model.ProxyNode{
			Tag:         tag,
			Type:        model.ProtoAnyTLS,
			Server:      server,
			Port:        port,
			Password:    getString(m, "password"),
			Security:    model.SecurityTLS,
			Network:     model.TransportTCP,
			ServerName:  firstNonEmpty(getString(m, "sni"), getString(m, "servername")),
			Fingerprint: getString(m, "client-fingerprint"),
			Insecure:    getBool(m, "skip-cert-verify"),
			ALPN:        getStringSlice(m, "alpn"),
			UDP:         udpPtr,
			Detour:      detour,
		}, nil

	case "hysteria2":
		node := &model.ProxyNode{
			Tag:         tag,
			Type:        model.ProtoHysteria2,
			Server:      server,
			Port:        port,
			Password:    getString(m, "password"),
			Security:    model.SecurityTLS,
			ServerName:  firstNonEmpty(getString(m, "sni"), getString(m, "servername")),
			Insecure:    getBool(m, "skip-cert-verify"),
			ALPN:        getStringSlice(m, "alpn"),
			UpMbps:      model.ParseBandwidthMbps(m["up"]),
			DownMbps:    model.ParseBandwidthMbps(m["down"]),
			ObfsType:    getString(m, "obfs"),
			ObfsPass:    getString(m, "obfs-password"),
			Ports:       getString(m, "ports"),
			HopInterval: getString(m, "hop-interval"),
			UDP:         udpPtr,
			Detour:      detour,
		}
		if node.ObfsType == "none" {
			node.ObfsType = ""
		}
		return node, nil

	case "tuic":
		uuid := getString(m, "uuid")
		if uuid == "" {
			return nil, fmt.Errorf("tuic v4 token-only node without uuid is unsupported")
		}
		return &model.ProxyNode{
			Tag:               tag,
			Type:              model.ProtoTUIC,
			Server:            server,
			Port:              port,
			UUID:              uuid,
			Password:          getString(m, "password"),
			Security:          model.SecurityTLS,
			ServerName:        firstNonEmpty(getString(m, "sni"), getString(m, "servername")),
			Insecure:          getBool(m, "skip-cert-verify"),
			DisableSNI:        getBool(m, "disable-sni"),
			ALPN:              getStringSlice(m, "alpn"),
			CongestionControl: getString(m, "congestion-controller"),
			UDPRelayMode:      getString(m, "udp-relay-mode"),
			ZeroRTTHandshake:  getBool(m, "reduce-rtt"),
			UDP:               udpPtr,
			Detour:            detour,
		}, nil

	case "vmess":
		node := &model.ProxyNode{
			Tag:         tag,
			Type:        model.ProtoVMess,
			Server:      server,
			Port:        port,
			UUID:        getString(m, "uuid"),
			AlterID:     getInt(m, "alterId"),
			Cipher:      getString(m, "cipher"),
			Fingerprint: getString(m, "client-fingerprint"),
			ServerName:  firstNonEmpty(getString(m, "servername"), getString(m, "sni")),
			Insecure:    getBool(m, "skip-cert-verify"),
			ALPN:        getStringSlice(m, "alpn"),
			Network:     model.TransportTCP,
			UDP:         udpPtr,
			Detour:      detour,
		}
		if getBool(m, "tls") {
			node.Security = model.SecurityTLS
		}
		parseClashTransport(node, m)
		return node, nil

	case "wireguard":
		node := &model.ProxyNode{
			Tag:          tag,
			Type:         model.ProtoWireGuard,
			Server:       server,
			Port:         port,
			PeerPubKey:   firstNonEmpty(getString(m, "public-key"), getString(wgPeer, "public-key")),
			PrivateKey:   getString(m, "private-key"),
			PreSharedKey: firstNonEmpty(getString(m, "pre-shared-key"), getString(m, "preshared-key"), getString(wgPeer, "pre-shared-key"), getString(wgPeer, "preshared-key")),
			MTU:          getInt(m, "mtu"),
			UDP:          udpPtr,
			Detour:       detour,
		}
		if ip := getString(m, "ip"); ip != "" {
			node.LocalAddr = append(node.LocalAddr, ensureCIDR(ip, false))
		}
		if ip6 := getString(m, "ipv6"); ip6 != "" {
			node.LocalAddr = append(node.LocalAddr, ensureCIDR(ip6, true))
		}
		if res := parseClashReserved(m["reserved"]); len(res) > 0 {
			node.Reserved = res
		} else if wgPeer != nil {
			node.Reserved = parseClashReserved(wgPeer["reserved"])
		}
		return node, nil
	}
	return nil, fmt.Errorf("unsupported clash proxy type: %s", proto)
}

func ensureCIDR(addr string, v6 bool) string {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.Contains(addr, "/") {
		return addr
	}
	if ip := net.ParseIP(addr); ip != nil {
		if ip.To4() != nil && !v6 {
			return addr + "/32"
		}
		return addr + "/128"
	}
	return addr
}

func parseClashReserved(raw any) []uint8 {
	switch v := raw.(type) {
	case string:
		return parseWireGuardReserved(v)
	case []any:
		out := make([]uint8, 0, len(v))
		for _, item := range v {
			n := parseAnyInt(item)
			if n < 0 || n > 255 {
				return nil
			}
			out = append(out, uint8(n))
		}
		return out
	}
	return nil
}

func parseClashTransport(node *model.ProxyNode, m map[string]any) {
	if netType := getString(m, "network"); netType != "" {
		node.Network = model.NormalizeNetwork(netType)
	}
	if wsOpts, ok := m["ws-opts"].(map[string]any); ok {
		if getBool(wsOpts, "v2ray-http-upgrade") {
			node.Network = model.TransportHTTPUpgrade
		}
		rawPath := getString(wsOpts, "path")
		if node.Network == model.TransportWS {
			cleanPath, ed, edHeader := model.ParseWSPathEarlyData(rawPath)
			node.Path = cleanPath
			if ed > 0 {
				node.MaxEarlyData = ed
				node.EarlyDataHeader = edHeader
			}
		} else {
			node.Path = rawPath
		}
		if ed := getInt(wsOpts, "max-early-data"); ed > 0 {
			node.MaxEarlyData = ed
		}
		if edh := getString(wsOpts, "early-data-header-name"); edh != "" {
			node.EarlyDataHeader = edh
		}
		parseClashHeaders(node, wsOpts["headers"])
	}
	if grpcOpts, ok := m["grpc-opts"].(map[string]any); ok {
		node.ServiceName = getString(grpcOpts, "grpc-service-name")
	}
	if h2Opts, ok := m["h2-opts"].(map[string]any); ok {
		if p := getString(h2Opts, "path"); p != "" {
			node.Path = p
		}
		if hosts := getStringSlice(h2Opts, "host"); len(hosts) > 0 {
			node.Host = hosts[0]
		} else if h := getString(h2Opts, "host"); h != "" {
			node.Host = h
		}
	}
	if httpOpts, ok := m["http-opts"].(map[string]any); ok {
		if paths := getStringSlice(httpOpts, "path"); len(paths) > 0 {
			node.Path = paths[0]
		} else if p := getString(httpOpts, "path"); p != "" {
			node.Path = p
		}
		parseClashHeaders(node, httpOpts["headers"])
	}
}

func parseClashHeaders(node *model.ProxyNode, raw any) {
	headers, ok := raw.(map[string]any)
	if !ok || len(headers) == 0 {
		return
	}
	node.Headers = make(map[string]string, len(headers))
	for k, v := range headers {
		switch tv := v.(type) {
		case []any:
			if len(tv) > 0 {
				node.Headers[k] = fmt.Sprint(tv[0])
			}
		default:
			node.Headers[k] = fmt.Sprint(v)
		}
		if strings.EqualFold(k, "Host") && node.Host == "" {
			node.Host = node.Headers[k]
		}
	}
}

func getString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func getInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	if v, ok := m[key]; ok && v != nil {
		switch val := v.(type) {
		case int:
			return val
		case float64:
			return int(val)
		case string:
			n, _ := strconv.Atoi(strings.TrimSpace(val))
			if n == 0 {
				fmt.Sscanf(val, "%d", &n)
			}
			return n
		}
	}
	return 0
}

func getBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[key]; ok && v != nil {
		return isTruthy(v)
	}
	return false
}

func getBoolPtr(m map[string]any, key string) *bool {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	b := isTruthy(v)
	return &b
}

func getStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return append([]string(nil), v...)
	case string:
		return splitCSV(v)
	}
	return nil
}

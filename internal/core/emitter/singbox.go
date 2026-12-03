package emitter

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// ToSingboxOutbound converts a single ProxyNode into a sing-box 1.14+ outbound map.
func ToSingboxOutbound(n *model.ProxyNode) (map[string]any, error) {
	if n == nil {
		return nil, fmt.Errorf("nil proxy node")
	}

	if n.Type == model.ProtoWireGuard {
		// sing-box 1.13.0 removed the wireguard outbound and its endpoint
		// replacement is a startup tunnel, not a per-node proxy, so WG cannot
		// be a selectable outbound in any current sing-box. The delivery
		// handler announces the skip; clash and uri targets still carry WG.
		return nil, fmt.Errorf("wireguard is not a sing-box outbound since 1.13.0")
	}

	out := map[string]any{
		"type":        n.Type,
		"tag":         n.Tag,
		"server":      n.Server,
		"server_port": n.Port,
	}
	if n.Detour != "" {
		out["detour"] = n.Detour
	}

	switch n.Type {
	case model.ProtoShadowsocks:
		out["method"] = n.Method
		out["password"] = n.Password
		if n.Plugin != "" {
			plugin, opts := model.FormatSIP003Plugin(n.Plugin, n.PluginOpts)
			out["plugin"] = plugin
			if opts != "" {
				out["plugin_opts"] = opts
			}
		}

	case model.ProtoVLESS:
		out["uuid"] = n.UUID
		if n.Flow != "" {
			out["flow"] = n.Flow
		}
		if n.Security == model.SecurityTLS || n.Security == model.SecurityReality {
			out["tls"] = buildSingboxTLS(n, true, n.Security == model.SecurityReality)
		}
		if tr := buildSingboxTransport(n); tr != nil {
			out["transport"] = tr
		}

	case model.ProtoTrojan:
		out["password"] = n.Password
		// Trojan is TLS by definition, but an explicit security=none node
		// (plain-text trojan-go deployments) must not be force-upgraded: the
		// handshake would fail against a server that speaks no TLS.
		if n.Security != model.SecurityNone {
			out["tls"] = buildSingboxTLS(n, true, false)
		}
		if tr := buildSingboxTransport(n); tr != nil {
			out["transport"] = tr
		}

	case model.ProtoAnyTLS:
		out["password"] = n.Password
		out["tls"] = buildSingboxTLS(n, true, false)

	case model.ProtoHysteria2:
		out["password"] = n.Password
		if n.UpMbps > 0 {
			out["up_mbps"] = n.UpMbps
		}
		if n.DownMbps > 0 {
			out["down_mbps"] = n.DownMbps
		}
		if n.Ports != "" {
			// sing-box forbids combining server_port and server_ports.
			delete(out, "server_port")
			out["server_ports"] = splitSingboxPorts(n.Ports)
			if hi := model.FormatSingboxDuration(n.HopInterval); hi != "" {
				out["hop_interval"] = hi
			}
		}
		out["tls"] = buildSingboxTLS(n, false, false)
		if n.ObfsType != "" {
			out["obfs"] = map[string]any{
				"type":     n.ObfsType,
				"password": n.ObfsPass,
			}
		}

	case model.ProtoTUIC:
		out["uuid"] = n.UUID
		out["password"] = n.Password
		if n.CongestionControl != "" {
			out["congestion_control"] = n.CongestionControl
		}
		if n.UDPRelayMode != "" {
			out["udp_relay_mode"] = n.UDPRelayMode
		}
		if n.ZeroRTTHandshake {
			out["zero_rtt_handshake"] = true
		}
		out["tls"] = buildSingboxTLS(n, false, false)

	case model.ProtoVMess:
		out["uuid"] = n.UUID
		cipher := n.Cipher
		if cipher == "" {
			cipher = "auto"
		}
		out["security"] = cipher
		if n.AlterID > 0 {
			out["alter_id"] = n.AlterID
		}
		if n.Security == model.SecurityTLS {
			out["tls"] = buildSingboxTLS(n, true, false)
		}
		if tr := buildSingboxTransport(n); tr != nil {
			out["transport"] = tr
		}

	default:
		return nil, fmt.Errorf("unsupported sing-box outbound type: %s", n.Type)
	}

	return out, nil
}

func buildSingboxTLS(n *model.ProxyNode, withUTLS, withReality bool) map[string]any {
	tls := map[string]any{
		"enabled": true,
	}
	if n.ServerName != "" {
		tls["server_name"] = n.ServerName
	}
	if n.Insecure {
		tls["insecure"] = true
	}
	if n.DisableSNI {
		tls["disable_sni"] = true
	}
	if len(n.ALPN) > 0 {
		tls["alpn"] = n.ALPN
	}
	if withUTLS && n.Fingerprint != "" {
		tls["utls"] = map[string]any{
			"enabled":     true,
			"fingerprint": n.Fingerprint,
		}
	}
	if withReality {
		reality := map[string]any{
			"enabled":    true,
			"public_key": n.PublicKey,
		}
		if n.ShortID != "" {
			reality["short_id"] = n.ShortID
		}
		tls["reality"] = reality
	}
	return tls
}

func buildSingboxTransport(n *model.ProxyNode) map[string]any {
	if n.Network == "" || n.Network == model.TransportTCP {
		return nil
	}
	trType := n.Network
	if trType == model.TransportH2 {
		trType = model.TransportHTTP
	}
	tr := map[string]any{
		"type": trType,
	}
	if n.Path != "" {
		tr["path"] = n.Path
	}
	host := n.HeaderHost()
	switch trType {
	case model.TransportHTTP:
		if host != "" {
			tr["host"] = []string{host}
		}
		if len(n.Headers) > 0 {
			tr["headers"] = n.Headers
		}
	case model.TransportHTTPUpgrade:
		if host != "" {
			tr["host"] = host
		}
		if len(n.Headers) > 0 {
			tr["headers"] = n.Headers
		}
	case model.TransportGRPC:
		if n.ServiceName != "" {
			tr["service_name"] = n.ServiceName
		}
	default: // ws and others
		if len(n.Headers) > 0 {
			tr["headers"] = n.Headers
		} else if host != "" {
			tr["headers"] = map[string]string{"Host": host}
		}
		if n.Network == model.TransportWS {
			if n.MaxEarlyData > 0 {
				tr["max_early_data"] = n.MaxEarlyData
			}
			if n.EarlyDataHeader != "" {
				tr["early_data_header_name"] = n.EarlyDataHeader
			}
		}
	}
	return tr
}

func splitSingboxPorts(ports string) []string {
	raw := strings.Split(ports, ",")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(strings.ReplaceAll(p, ":", "-"))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// SingboxSkipped lists nodes the sing-box target deliberately drops:
// WireGuard has been an invalid outbound since sing-box 1.13.0, and an
// undeliverable node must be announced, never silently vanished.
func SingboxSkipped(nodes []*model.ProxyNode) []string {
	var tags []string
	for _, n := range nodes {
		if n != nil && n.Type == model.ProtoWireGuard {
			tags = append(tags, n.Tag)
		}
	}
	return tags
}

// ToSingboxJSON serializes a list of ProxyNodes into a sing-box config JSON.
// Nodes the target cannot express (WireGuard since sing-box 1.13.0) are left
// out; callers announce that through SingboxSkipped.
func ToSingboxJSON(nodes []*model.ProxyNode) ([]byte, error) {
	outbounds := make([]map[string]any, 0, len(nodes))
	used := map[string]int{}
	for _, n := range nodes {
		if n == nil || n.Type == model.ProtoWireGuard {
			continue
		}
		cpy := n.Clone()
		cpy.Tag = ensureUniqueTag(used, cpy.Tag)
		if ob, err := ToSingboxOutbound(cpy); err == nil && ob != nil {
			outbounds = append(outbounds, ob)
		}
	}

	doc := map[string]any{
		"outbounds": outbounds,
	}

	return json.MarshalIndent(doc, "", "  ")
}

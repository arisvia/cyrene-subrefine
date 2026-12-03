package parser

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

type singboxRoot struct {
	Outbounds []json.RawMessage `json:"outbounds"`
	Endpoints []json.RawMessage `json:"endpoints"`
}

type singboxHeader struct {
	Type string `json:"type"`
	Tag  string `json:"tag"`
}

type singboxTLS struct {
	Enabled    bool     `json:"enabled"`
	ServerName string   `json:"server_name"`
	Insecure   bool     `json:"insecure"`
	DisableSNI bool     `json:"disable_sni"`
	ALPN       []string `json:"alpn"`
	UTLS       *struct {
		Enabled     bool   `json:"enabled"`
		Fingerprint string `json:"fingerprint"`
	} `json:"utls"`
	Reality *struct {
		Enabled   bool   `json:"enabled"`
		PublicKey string `json:"public_key"`
		ShortID   string `json:"short_id"`
	} `json:"reality"`
}

type singboxTransport struct {
	Type                string            `json:"type"`
	Path                string            `json:"path"`
	Host                json.RawMessage   `json:"host"`
	Headers             map[string]string `json:"headers"`
	ServiceName         string            `json:"service_name"`
	MaxEarlyData        int               `json:"max_early_data"`
	EarlyDataHeaderName string            `json:"early_data_header_name"`
}

// ParseSingbox parses a sing-box config JSON or outbounds array into ProxyNodes.
func ParseSingbox(data []byte) ([]*model.ProxyNode, error) {
	var root singboxRoot
	var rawOutbounds []json.RawMessage

	if err := json.Unmarshal(data, &root); err == nil && (len(root.Outbounds) > 0 || len(root.Endpoints) > 0) {
		rawOutbounds = root.Outbounds
	} else {
		if err := json.Unmarshal(data, &rawOutbounds); err != nil {
			return nil, fmt.Errorf("invalid sing-box json: %w", err)
		}
	}

	var nodes []*model.ProxyNode
	for _, raw := range rawOutbounds {
		var header singboxHeader
		if err := json.Unmarshal(raw, &header); err != nil {
			continue
		}

		// Filter out internal non-proxy outbounds
		switch header.Type {
		case "direct", "block", "dns", "selector", "urltest":
			continue
		}

		node, err := parseSingboxOutbound(header.Type, raw)
		if err == nil && node != nil {
			nodes = append(nodes, node)
		}
	}

	// sing-box 1.13.0 moved WireGuard from outbounds to endpoints[]: ingest them
	// so clash and uri targets can serve them.
	for _, raw := range root.Endpoints {
		if node, ok := wireGuardEndpointNode(raw); ok {
			nodes = append(nodes, node)
		}
	}

	return nodes, nil
}

func wireGuardEndpointNode(raw []byte) (*model.ProxyNode, bool) {
	var ep struct {
		Type       string   `json:"type"`
		Tag        string   `json:"tag"`
		Address    []string `json:"address"`
		PrivateKey string   `json:"private_key"`
		MTU        int      `json:"mtu"`
		Detour     string   `json:"detour"`
		Peers      []struct {
			Address      string  `json:"address"`
			Port         int     `json:"port"`
			PublicKey    string  `json:"public_key"`
			PreSharedKey string  `json:"pre_shared_key"`
			Reserved     []uint8 `json:"reserved"`
		} `json:"peers"`
	}
	if err := json.Unmarshal(raw, &ep); err != nil || ep.Type != "wireguard" || len(ep.Peers) == 0 {
		return nil, false
	}
	peer := ep.Peers[0]
	tag := firstNonEmpty(ep.Tag, peer.Address)

	return &model.ProxyNode{
		Tag:          tag,
		Type:         model.ProtoWireGuard,
		Server:       peer.Address,
		Port:         peer.Port,
		PrivateKey:   ep.PrivateKey,
		PeerPubKey:   peer.PublicKey,
		PreSharedKey: peer.PreSharedKey,
		LocalAddr:    ep.Address,
		MTU:          ep.MTU,
		Reserved:     peer.Reserved,
		Detour:       ep.Detour,
	}, true
}

func applySingboxTLS(node *model.ProxyNode, tls *singboxTLS, forceEnabled bool) {
	if tls == nil {
		return
	}
	if !tls.Enabled && !forceEnabled {
		return
	}
	node.Security = model.SecurityTLS
	node.ServerName = tls.ServerName
	node.Insecure = tls.Insecure
	node.DisableSNI = tls.DisableSNI
	node.ALPN = tls.ALPN
	if tls.UTLS != nil && (tls.UTLS.Enabled || tls.UTLS.Fingerprint != "") {
		node.Fingerprint = tls.UTLS.Fingerprint
	}
	if tls.Reality != nil && tls.Reality.Enabled {
		node.Security = model.SecurityReality
		node.PublicKey = tls.Reality.PublicKey
		node.ShortID = tls.Reality.ShortID
	}
}

func applySingboxTransport(node *model.ProxyNode, tr *singboxTransport) {
	if tr == nil {
		return
	}
	node.Network = model.NormalizeNetwork(tr.Type)
	node.Path = tr.Path
	node.Headers = tr.Headers
	node.ServiceName = tr.ServiceName
	node.MaxEarlyData = tr.MaxEarlyData
	node.EarlyDataHeader = tr.EarlyDataHeaderName
	if len(tr.Host) > 0 {
		var s string
		var arr []string
		if err := json.Unmarshal(tr.Host, &s); err == nil && s != "" {
			node.Host = s
		} else if err := json.Unmarshal(tr.Host, &arr); err == nil && len(arr) > 0 {
			node.Host = arr[0]
		}
	}
	if node.Host == "" {
		node.Host = node.HeaderHost()
	}
	if node.Network == model.TransportWS && node.MaxEarlyData == 0 && node.Path != "" {
		cleanPath, ed, edHeader := model.ParseWSPathEarlyData(node.Path)
		if ed > 0 {
			node.Path = cleanPath
			node.MaxEarlyData = ed
			node.EarlyDataHeader = edHeader
		}
	}
}

func parseSingboxOutbound(proto string, raw []byte) (*model.ProxyNode, error) {
	switch proto {
	case "shadowsocks":
		var s struct {
			Tag        string `json:"tag"`
			Server     string `json:"server"`
			Port       int    `json:"server_port"`
			Method     string `json:"method"`
			Password   string `json:"password"`
			Plugin     string `json:"plugin"`
			PluginOpts string `json:"plugin_opts"`
			Detour     string `json:"detour"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:      s.Tag,
			Type:     model.ProtoShadowsocks,
			Server:   s.Server,
			Port:     s.Port,
			Method:   s.Method,
			Password: s.Password,
			Detour:   s.Detour,
		}
		if s.Plugin != "" {
			node.Plugin, node.PluginOpts = model.ParseSIP003Plugin(s.Plugin, s.PluginOpts)
		}
		return node, nil

	case "vless":
		var v struct {
			Tag       string            `json:"tag"`
			Server    string            `json:"server"`
			Port      int               `json:"server_port"`
			UUID      string            `json:"uuid"`
			Flow      string            `json:"flow"`
			Detour    string            `json:"detour"`
			TLS       *singboxTLS       `json:"tls"`
			Transport *singboxTransport `json:"transport"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:     v.Tag,
			Type:    model.ProtoVLESS,
			Server:  v.Server,
			Port:    v.Port,
			UUID:    v.UUID,
			Flow:    v.Flow,
			Network: model.TransportTCP,
			Detour:  v.Detour,
		}
		applySingboxTLS(node, v.TLS, false)
		applySingboxTransport(node, v.Transport)
		return node, nil

	case "trojan":
		var t struct {
			Tag       string            `json:"tag"`
			Server    string            `json:"server"`
			Port      int               `json:"server_port"`
			Password  string            `json:"password"`
			Detour    string            `json:"detour"`
			TLS       *singboxTLS       `json:"tls"`
			Transport *singboxTransport `json:"transport"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:      t.Tag,
			Type:     model.ProtoTrojan,
			Server:   t.Server,
			Port:     t.Port,
			Password: t.Password,
			Security: model.SecurityNone,
			Network:  model.TransportTCP,
			Detour:   t.Detour,
		}
		applySingboxTLS(node, t.TLS, false)
		applySingboxTransport(node, t.Transport)
		return node, nil

	case "anytls":
		var a struct {
			Tag      string      `json:"tag"`
			Server   string      `json:"server"`
			Port     int         `json:"server_port"`
			Password string      `json:"password"`
			Detour   string      `json:"detour"`
			TLS      *singboxTLS `json:"tls"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:      a.Tag,
			Type:     model.ProtoAnyTLS,
			Server:   a.Server,
			Port:     a.Port,
			Password: a.Password,
			Security: model.SecurityTLS,
			Network:  model.TransportTCP,
			Detour:   a.Detour,
		}
		applySingboxTLS(node, a.TLS, true)
		return node, nil

	case "hysteria2":
		var h struct {
			Tag         string      `json:"tag"`
			Server      string      `json:"server"`
			Port        int         `json:"server_port"`
			ServerPorts []string    `json:"server_ports"`
			HopInterval string      `json:"hop_interval"`
			Password    string      `json:"password"`
			UpMbps      int         `json:"up_mbps"`
			DownMbps    int         `json:"down_mbps"`
			Detour      string      `json:"detour"`
			TLS         *singboxTLS `json:"tls"`
			Obfs        *struct {
				Type     string `json:"type"`
				Password string `json:"password"`
			} `json:"obfs"`
		}
		if err := json.Unmarshal(raw, &h); err != nil {
			return nil, err
		}
		ports := strings.Join(h.ServerPorts, ",")
		port := h.Port
		if port <= 0 && ports != "" {
			port = firstPortFromRange(ports)
		}
		node := &model.ProxyNode{
			Tag:         h.Tag,
			Type:        model.ProtoHysteria2,
			Server:      h.Server,
			Port:        port,
			Ports:       ports,
			HopInterval: h.HopInterval,
			Password:    h.Password,
			UpMbps:      h.UpMbps,
			DownMbps:    h.DownMbps,
			Security:    model.SecurityTLS,
			Detour:      h.Detour,
		}
		applySingboxTLS(node, h.TLS, true)
		if h.Obfs != nil && h.Obfs.Type != "" && h.Obfs.Type != "none" {
			node.ObfsType = h.Obfs.Type
			node.ObfsPass = h.Obfs.Password
		}
		return node, nil

	case "tuic":
		var tc struct {
			Tag               string      `json:"tag"`
			Server            string      `json:"server"`
			Port              int         `json:"server_port"`
			UUID              string      `json:"uuid"`
			Password          string      `json:"password"`
			CongestionControl string      `json:"congestion_control"`
			UDPRelayMode      string      `json:"udp_relay_mode"`
			ZeroRTTHandshake  bool        `json:"zero_rtt_handshake"`
			Detour            string      `json:"detour"`
			TLS               *singboxTLS `json:"tls"`
		}
		if err := json.Unmarshal(raw, &tc); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:               tc.Tag,
			Type:              model.ProtoTUIC,
			Server:            tc.Server,
			Port:              tc.Port,
			UUID:              tc.UUID,
			Password:          tc.Password,
			Security:          model.SecurityTLS,
			CongestionControl: tc.CongestionControl,
			UDPRelayMode:      tc.UDPRelayMode,
			ZeroRTTHandshake:  tc.ZeroRTTHandshake,
			Detour:            tc.Detour,
		}
		applySingboxTLS(node, tc.TLS, true)
		return node, nil

	case "vmess":
		var vm struct {
			Tag       string            `json:"tag"`
			Server    string            `json:"server"`
			Port      int               `json:"server_port"`
			UUID      string            `json:"uuid"`
			AlterId   int               `json:"alter_id"`
			Security  string            `json:"security"`
			Detour    string            `json:"detour"`
			TLS       *singboxTLS       `json:"tls"`
			Transport *singboxTransport `json:"transport"`
		}
		if err := json.Unmarshal(raw, &vm); err != nil {
			return nil, err
		}
		node := &model.ProxyNode{
			Tag:     vm.Tag,
			Type:    model.ProtoVMess,
			Server:  vm.Server,
			Port:    vm.Port,
			UUID:    vm.UUID,
			AlterID: vm.AlterId,
			Cipher:  vm.Security,
			Network: model.TransportTCP,
			Detour:  vm.Detour,
		}
		applySingboxTLS(node, vm.TLS, false)
		applySingboxTransport(node, vm.Transport)
		return node, nil

	case "wireguard":
		var wg struct {
			Tag          string   `json:"tag"`
			Server       string   `json:"server"`
			Port         int      `json:"server_port"`
			PrivateKey   string   `json:"private_key"`
			PeerPubKey   string   `json:"peer_public_key"`
			PreSharedKey string   `json:"pre_shared_key"`
			LocalAddr    []string `json:"local_address"`
			MTU          int      `json:"mtu"`
			Reserved     []uint8  `json:"reserved"`
			Detour       string   `json:"detour"`
		}
		if err := json.Unmarshal(raw, &wg); err != nil {
			return nil, err
		}
		return &model.ProxyNode{
			Tag:          wg.Tag,
			Type:         model.ProtoWireGuard,
			Server:       wg.Server,
			Port:         wg.Port,
			PrivateKey:   wg.PrivateKey,
			PeerPubKey:   wg.PeerPubKey,
			PreSharedKey: wg.PreSharedKey,
			LocalAddr:    wg.LocalAddr,
			MTU:          wg.MTU,
			Reserved:     wg.Reserved,
			Detour:       wg.Detour,
		}, nil
	}
	return nil, fmt.Errorf("unsupported sing-box outbound protocol: %s", strings.ToLower(proto))
}

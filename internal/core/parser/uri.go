package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

var (
	ErrUnsupportedScheme = errors.New("unsupported protocol scheme")
	ErrInvalidURI        = errors.New("invalid proxy uri")
)

// ParseURI parses a single proxy URI into a universal ProxyNode.
func ParseURI(raw string) (*model.ProxyNode, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrInvalidURI
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURI, err)
	}

	tag := u.Fragment
	if unescaped, err := url.PathUnescape(tag); err == nil && unescaped != "" {
		tag = unescaped
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "ss":
		return parseShadowsocks(u, tag)
	case "vless":
		return parseVLESS(u, tag)
	case "trojan":
		return parseTrojan(u, tag)
	case "anytls":
		return parseAnyTLS(u, tag)
	case "hy2", "hysteria2":
		return parseHysteria2(u, tag)
	case "tuic":
		return parseTUIC(u, tag)
	case "vmess":
		return parseVMess(raw, tag)
	case "wg", "wireguard":
		return parseWireGuard(u, tag)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedScheme, u.Scheme)
	}
}

func parsePort(portStr string) (int, error) {
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 || p > 65535 {
		return 0, fmt.Errorf("invalid port: %s", portStr)
	}
	return p, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func parseBoolParam(q url.Values, keys ...string) bool {
	for _, k := range keys {
		if v := q.Get(k); v != "" {
			return isTruthy(v)
		}
	}
	return false
}

func isTruthy(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case int:
		return val != 0
	case float64:
		return val != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		return s == "1" || s == "true" || s == "yes"
	}
	return false
}

func userinfoParts(u *url.URL) (user, pass string, hasPass, ok bool) {
	if u.User == nil {
		return "", "", false, false
	}
	pass, hasPass = u.User.Password()
	return u.User.Username(), pass, hasPass, true
}

func fullUserinfo(u *url.URL) (string, bool) {
	user, pass, hasPass, ok := userinfoParts(u)
	if !ok {
		return "", false
	}
	if hasPass {
		return user + ":" + pass, true
	}
	return user, true
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	raw := strings.Split(s, ",")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func firstPortFromRange(ports string) int {
	for _, seg := range strings.Split(ports, ",") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		head, _, _ := strings.Cut(seg, "-")
		if p, err := parsePort(strings.TrimSpace(head)); err == nil {
			return p
		}
	}
	return 0
}

func parseTransportFromQuery(node *model.ProxyNode, q url.Values) {
	node.Network = model.NormalizeNetwork(q.Get("type"))
	node.Host = q.Get("host")
	node.ServiceName = firstNonEmpty(q.Get("serviceName"), q.Get("service_name"))
	rawPath := q.Get("path")
	if node.Network == model.TransportWS && rawPath != "" {
		cleanPath, ed, edHeader := model.ParseWSPathEarlyData(rawPath)
		node.Path = cleanPath
		if ed > 0 {
			node.MaxEarlyData = ed
			node.EarlyDataHeader = edHeader
		}
	} else {
		node.Path = rawPath
	}
}

func parseShadowsocks(u *url.URL, tag string) (*model.ProxyNode, error) {
	q := u.Query()

	// SIP002 "ss://BASE64(method:password@host:port #tag)" — everything after the
	// scheme is one base64 blob, so url.Parse yields no userinfo.
	if u.User == nil {
		decoded, err := decodeBase64Safe(u.Host)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid ss format", ErrInvalidURI)
		}
		node, err := parseShadowsocksPayload(string(decoded), tag)
		if err != nil {
			return nil, err
		}
		if plugin := q.Get("plugin"); plugin != "" {
			node.Plugin, node.PluginOpts = model.ParseSIP003Plugin(plugin, "")
		}
		return node, nil
	}

	user, pass, hasPass, _ := userinfoParts(u)
	var method, password string
	if hasPass {
		method, password = user, pass
	} else {
		decoded, err := decodeBase64Safe(user)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid ss userinfo base64", ErrInvalidURI)
		}
		parts := strings.SplitN(string(decoded), ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("%w: invalid ss method/password", ErrInvalidURI)
		}
		method, password = parts[0], parts[1]
	}

	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	node := &model.ProxyNode{
		Type:     model.ProtoShadowsocks,
		Tag:      tag,
		Method:   method,
		Password: password,
		Server:   u.Hostname(),
		Port:     port,
	}
	if plugin := q.Get("plugin"); plugin != "" {
		node.Plugin, node.PluginOpts = model.ParseSIP003Plugin(plugin, "")
	}
	if node.Tag == "" {
		node.Tag = fmt.Sprintf("SS-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

// parseShadowsocksPayload decodes "method:password@host:port[ #tag]", where the
// tag may be introduced by '#' or by plain whitespace.
func parseShadowsocksPayload(s, tag string) (*model.ProxyNode, error) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t#"); i >= 0 {
		if tag == "" {
			tag = strings.TrimLeft(strings.TrimSpace(s[i:]), "#")
		}
		s = strings.TrimSpace(s[:i])
	}

	at := strings.LastIndex(s, "@")
	if at < 0 {
		return nil, fmt.Errorf("%w: ss payload missing @host:port", ErrInvalidURI)
	}
	parts := strings.SplitN(s[:at], ":", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("%w: invalid ss method/password", ErrInvalidURI)
	}

	hostPort := strings.TrimSuffix(s[at+1:], "/")
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		return nil, fmt.Errorf("%w: ss host:port: %v", ErrInvalidURI, err)
	}
	port, err := parsePort(portStr)
	if err != nil {
		return nil, err
	}

	node := &model.ProxyNode{
		Type:     model.ProtoShadowsocks,
		Tag:      tag,
		Method:   parts[0],
		Password: parts[1],
		Server:   host,
		Port:     port,
	}
	if node.Tag == "" {
		node.Tag = fmt.Sprintf("SS-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseVLESS(u *url.URL, tag string) (*model.ProxyNode, error) {
	uuid, ok := fullUserinfo(u)
	if !ok || uuid == "" {
		return nil, fmt.Errorf("%w: vless missing uuid", ErrInvalidURI)
	}
	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	q := u.Query()
	node := &model.ProxyNode{
		Type:        model.ProtoVLESS,
		Tag:         tag,
		UUID:        uuid,
		Server:      u.Hostname(),
		Port:        port,
		Security:    firstNonEmpty(q.Get("security"), model.SecurityNone),
		Flow:        q.Get("flow"),
		ServerName:  q.Get("sni"),
		Fingerprint: q.Get("fp"),
		PublicKey:   q.Get("pbk"),
		ShortID:     q.Get("sid"),
		SpiderX:     q.Get("spx"),
		Insecure:    parseBoolParam(q, "allowInsecure", "insecure", "allow_insecure"),
		ALPN:        splitCSV(q.Get("alpn")),
	}
	parseTransportFromQuery(node, q)

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("VLESS-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseTrojan(u *url.URL, tag string) (*model.ProxyNode, error) {
	password, ok := fullUserinfo(u)
	if !ok || password == "" {
		return nil, fmt.Errorf("%w: trojan missing password", ErrInvalidURI)
	}
	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	q := u.Query()
	node := &model.ProxyNode{
		Type:        model.ProtoTrojan,
		Tag:         tag,
		Password:    password,
		Server:      u.Hostname(),
		Port:        port,
		Security:    firstNonEmpty(q.Get("security"), model.SecurityTLS),
		ServerName:  firstNonEmpty(q.Get("sni"), q.Get("peer")),
		Fingerprint: q.Get("fp"),
		Insecure:    parseBoolParam(q, "allowInsecure", "insecure", "allow_insecure"),
		ALPN:        splitCSV(q.Get("alpn")),
	}
	parseTransportFromQuery(node, q)

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("Trojan-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

// parseAnyTLS handles the anytls:// scheme (AnyTLS, a password-based TLS
// proxy). It is transport-fixed (raw TCP + TLS, no ws/grpc), so only the TLS
// handshake parameters are read.
func parseAnyTLS(u *url.URL, tag string) (*model.ProxyNode, error) {
	password, ok := fullUserinfo(u)
	if !ok || password == "" {
		return nil, fmt.Errorf("%w: anytls missing password", ErrInvalidURI)
	}
	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	q := u.Query()
	node := &model.ProxyNode{
		Type:        model.ProtoAnyTLS,
		Tag:         tag,
		Password:    password,
		Server:      u.Hostname(),
		Port:        port,
		Network:     model.TransportTCP,
		Security:    model.SecurityTLS,
		ServerName:  firstNonEmpty(q.Get("sni"), q.Get("peer")),
		Fingerprint: q.Get("fp"),
		ALPN:        splitCSV(q.Get("alpn")),
		Insecure:    parseBoolParam(q, "insecure", "allowInsecure", "allow-insecure", "allow_insecure"),
	}

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("AnyTLS-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseHysteria2(u *url.URL, tag string) (*model.ProxyNode, error) {
	password, ok := fullUserinfo(u)
	if !ok || password == "" {
		return nil, fmt.Errorf("%w: hysteria2 missing password", ErrInvalidURI)
	}

	q := u.Query()
	ports := firstNonEmpty(q.Get("mport"), q.Get("ports"))
	var port int
	if u.Port() != "" {
		var err error
		port, err = parsePort(u.Port())
		if err != nil {
			return nil, err
		}
	} else if ports != "" {
		port = firstPortFromRange(ports)
	}
	if port <= 0 {
		return nil, fmt.Errorf("invalid port: %s", u.Port())
	}

	node := &model.ProxyNode{
		Type:        model.ProtoHysteria2,
		Tag:         tag,
		Password:    password,
		Server:      u.Hostname(),
		Port:        port,
		Security:    model.SecurityTLS,
		ServerName:  q.Get("sni"),
		Insecure:    parseBoolParam(q, "insecure", "allowInsecure", "allow_insecure"),
		ALPN:        splitCSV(q.Get("alpn")),
		Ports:       ports,
		HopInterval: firstNonEmpty(q.Get("hop-interval"), q.Get("hop_interval")),
		UpMbps:      model.ParseBandwidthMbps(firstNonEmpty(q.Get("upmbps"), q.Get("up"))),
		DownMbps:    model.ParseBandwidthMbps(firstNonEmpty(q.Get("downmbps"), q.Get("down"))),
	}

	if obfs := q.Get("obfs"); obfs != "" && obfs != "none" {
		node.ObfsType = obfs
		node.ObfsPass = q.Get("obfs-password")
	}

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("Hy2-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseTUIC(u *url.URL, tag string) (*model.ProxyNode, error) {
	uuid, pass, _, ok := userinfoParts(u)
	if !ok || uuid == "" {
		return nil, fmt.Errorf("%w: tuic missing uuid", ErrInvalidURI)
	}
	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	q := u.Query()
	node := &model.ProxyNode{
		Type:              model.ProtoTUIC,
		Tag:               tag,
		Server:            u.Hostname(),
		Port:              port,
		UUID:              uuid,
		Password:          pass,
		Security:          model.SecurityTLS,
		ServerName:        q.Get("sni"),
		ALPN:              splitCSV(q.Get("alpn")),
		Insecure:          parseBoolParam(q, "allow_insecure", "allowInsecure", "insecure", "skip_cert_verify", "skip-cert-verify"),
		DisableSNI:        parseBoolParam(q, "disable_sni", "disable-sni"),
		CongestionControl: firstNonEmpty(q.Get("congestion_control"), q.Get("congestion-control")),
		UDPRelayMode:      firstNonEmpty(q.Get("udp_relay_mode"), q.Get("udp-relay-mode")),
		ZeroRTTHandshake:  parseBoolParam(q, "reduce_rtt", "reduce-rtt", "zero_rtt_handshake", "zero_rtt"),
	}

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("TUIC-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseVMess(raw, tag string) (*model.ProxyNode, error) {
	b64 := strings.TrimPrefix(raw, "vmess://")
	if idx := strings.Index(b64, "#"); idx != -1 {
		b64 = b64[:idx]
	}
	decoded, err := decodeBase64Safe(b64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid vmess base64: %v", ErrInvalidURI, err)
	}

	var v struct {
		V             any    `json:"v"`
		PS            string `json:"ps"`
		Add           string `json:"add"`
		Port          any    `json:"port"`
		ID            string `json:"id"`
		Aid           any    `json:"aid"`
		Scy           string `json:"scy"`
		Net           string `json:"net"`
		Type          string `json:"type"`
		Host          string `json:"host"`
		Path          string `json:"path"`
		TLS           string `json:"tls"`
		SNI           string `json:"sni"`
		Alpn          string `json:"alpn"`
		Fp            string `json:"fp"`
		AllowInsecure any    `json:"allowInsecure"`
		Insecure      any    `json:"insecure"`
		SkipCert      any    `json:"skip-cert-verify"`
	}
	if err := json.Unmarshal(decoded, &v); err != nil {
		return nil, fmt.Errorf("%w: invalid vmess json: %v", ErrInvalidURI, err)
	}

	port, err := parsePort(fmt.Sprint(v.Port))
	if err != nil {
		return nil, err
	}

	nodeTag := firstNonEmpty(tag, v.PS, fmt.Sprintf("VMess-%s:%d", v.Add, port))
	netType := model.NormalizeNetwork(v.Net)
	if netType == model.TransportTCP && strings.EqualFold(v.Type, "http") {
		netType = model.TransportHTTP
	}

	node := &model.ProxyNode{
		Tag:         nodeTag,
		Type:        model.ProtoVMess,
		Server:      v.Add,
		Port:        port,
		UUID:        v.ID,
		AlterID:     parseAnyInt(v.Aid),
		Cipher:      v.Scy,
		Network:     netType,
		Host:        v.Host,
		Fingerprint: v.Fp,
		Insecure:    isTruthy(v.AllowInsecure) || isTruthy(v.Insecure) || isTruthy(v.SkipCert),
	}

	switch netType {
	case model.TransportGRPC:
		node.ServiceName = v.Path
	case model.TransportWS:
		cleanPath, ed, edHeader := model.ParseWSPathEarlyData(v.Path)
		node.Path = cleanPath
		if ed > 0 {
			node.MaxEarlyData = ed
			node.EarlyDataHeader = edHeader
		}
	default:
		node.Path = v.Path
	}

	if strings.EqualFold(v.TLS, "tls") {
		node.Security = model.SecurityTLS
		node.ServerName = firstNonEmpty(v.SNI, v.Host)
		node.ALPN = splitCSV(v.Alpn)
	}

	return node, nil
}

func parseAnyInt(raw any) int {
	switch val := raw.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(val))
		return n
	}
	return 0
}

func parseWireGuard(u *url.URL, tag string) (*model.ProxyNode, error) {
	port, err := parsePort(u.Port())
	if err != nil {
		return nil, err
	}

	q := u.Query()
	node := &model.ProxyNode{
		Tag:          tag,
		Type:         model.ProtoWireGuard,
		Server:       u.Hostname(),
		Port:         port,
		PrivateKey:   firstNonEmpty(q.Get("privatekey"), q.Get("secretkey")),
		PeerPubKey:   q.Get("publickey"),
		PreSharedKey: q.Get("presharedkey"),
		LocalAddr:    splitCSV(firstNonEmpty(q.Get("address"), q.Get("ip"))),
	}

	// Standard wireguard:// URI places private key in userinfo and peer public
	// key in ?publickey=. Preserve query fallback if privatekey is already set.
	if cred, ok := fullUserinfo(u); ok && cred != "" {
		if node.PrivateKey == "" {
			node.PrivateKey = cred
		} else if node.PeerPubKey == "" {
			node.PeerPubKey = cred
		}
	}

	if mtuStr := q.Get("mtu"); mtuStr != "" {
		if mtu, err := strconv.Atoi(mtuStr); err == nil {
			node.MTU = mtu
		}
	}
	if res := q.Get("reserved"); res != "" {
		node.Reserved = parseWireGuardReserved(res)
	}

	if node.Tag == "" {
		node.Tag = fmt.Sprintf("WG-%s:%d", node.Server, node.Port)
	}
	return node, nil
}

func parseWireGuardReserved(raw string) []uint8 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.Contains(raw, ",") {
		parts := strings.Split(raw, ",")
		out := make([]uint8, 0, len(parts))
		for _, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || n < 0 || n > 255 {
				return nil
			}
			out = append(out, uint8(n))
		}
		return out
	}
	if b, err := decodeBase64Safe(raw); err == nil && len(b) == 3 {
		return []uint8(b)
	}
	return nil
}

func decodeBase64Safe(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

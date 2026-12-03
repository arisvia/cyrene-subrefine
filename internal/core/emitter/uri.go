package emitter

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
	ErrUnsupportedNode = errors.New("unsupported node type for URI emitter")
)

// ToURI converts a ProxyNode to its standard URI representation.
func ToURI(n *model.ProxyNode) (string, error) {
	if n == nil {
		return "", errors.New("nil proxy node")
	}

	switch n.Type {
	case model.ProtoShadowsocks:
		return emitShadowsocks(n)
	case model.ProtoVLESS:
		return emitVLESS(n)
	case model.ProtoTrojan:
		return emitTrojan(n)
	case model.ProtoAnyTLS:
		return emitAnyTLS(n)
	case model.ProtoHysteria2:
		return emitHysteria2(n)
	case model.ProtoTUIC:
		return emitTUIC(n)
	case model.ProtoVMess:
		return emitVMess(n)
	case model.ProtoWireGuard:
		return emitWireGuard(n)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedNode, n.Type)
	}
}

func formatUserinfo(user string) string {
	return url.User(user).String()
}

func formatUserPass(user, pass string) string {
	if pass == "" {
		return url.User(user).String()
	}
	return url.UserPassword(user, pass).String()
}

func appendWSPath(v url.Values, n *model.ProxyNode) {
	path := n.Path
	if n.Network == model.TransportWS && n.MaxEarlyData > 0 {
		path = model.FormatWSPathEarlyData(path, n.MaxEarlyData)
	}
	if path != "" {
		v.Set("path", path)
	}
}

func emitShadowsocks(n *model.ProxyNode) (string, error) {
	userinfo := n.Method + ":" + n.Password
	encodedUser := base64.URLEncoding.EncodeToString([]byte(userinfo))
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))

	res := fmt.Sprintf("ss://%s@%s", encodedUser, hostPort)
	if n.Plugin != "" {
		plugin, opts := model.FormatSIP003Plugin(n.Plugin, n.PluginOpts)
		val := plugin
		if opts != "" {
			val += ";" + opts
		}
		v := url.Values{}
		v.Set("plugin", val)
		res += "/?" + v.Encode()
	}
	if n.Tag != "" {
		res += "#" + escapeTag(n.Tag)
	}
	return res, nil
}

func emitVLESS(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}

	if n.Network != "" && n.Network != model.TransportTCP {
		v.Set("type", n.Network)
	}
	if n.Security != "" && n.Security != model.SecurityNone {
		v.Set("security", n.Security)
	}
	if n.Flow != "" {
		v.Set("flow", n.Flow)
	}
	if n.ServerName != "" {
		v.Set("sni", n.ServerName)
	}
	if n.Insecure {
		v.Set("allowInsecure", "1")
	}
	if n.Fingerprint != "" {
		v.Set("fp", n.Fingerprint)
	}
	if n.PublicKey != "" {
		v.Set("pbk", n.PublicKey)
	}
	if n.ShortID != "" {
		v.Set("sid", n.ShortID)
	}
	if n.SpiderX != "" {
		v.Set("spx", n.SpiderX)
	}
	appendWSPath(v, n)
	if host := n.HeaderHost(); host != "" {
		v.Set("host", host)
	}
	if n.ServiceName != "" {
		v.Set("serviceName", n.ServiceName)
	}
	if len(n.ALPN) > 0 {
		v.Set("alpn", strings.Join(n.ALPN, ","))
	}

	query := v.Encode()
	uri := fmt.Sprintf("vless://%s@%s", formatUserinfo(n.UUID), hostPort)
	if query != "" {
		uri += "?" + query
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

func emitTrojan(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}

	if n.Network != "" && n.Network != model.TransportTCP {
		v.Set("type", n.Network)
	}
	if n.Security != "" && n.Security != model.SecurityTLS {
		v.Set("security", n.Security)
	}
	if n.ServerName != "" {
		v.Set("sni", n.ServerName)
	}
	if n.Fingerprint != "" {
		v.Set("fp", n.Fingerprint)
	}
	if n.Insecure {
		v.Set("allowInsecure", "1")
	}
	appendWSPath(v, n)
	if host := n.HeaderHost(); host != "" {
		v.Set("host", host)
	}
	if n.ServiceName != "" {
		v.Set("serviceName", n.ServiceName)
	}
	if len(n.ALPN) > 0 {
		v.Set("alpn", strings.Join(n.ALPN, ","))
	}

	query := v.Encode()
	uri := fmt.Sprintf("trojan://%s@%s", formatUserinfo(n.Password), hostPort)
	if query != "" {
		uri += "?" + query
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

// emitAnyTLS writes the anytls:// URI form. AnyTLS is TLS-fixed, so only the
// handshake parameters round-trip.
func emitAnyTLS(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}

	if n.ServerName != "" {
		v.Set("sni", n.ServerName)
	}
	if n.Fingerprint != "" {
		v.Set("fp", n.Fingerprint)
	}
	if n.Insecure {
		v.Set("insecure", "1")
	}
	if len(n.ALPN) > 0 {
		v.Set("alpn", strings.Join(n.ALPN, ","))
	}

	query := v.Encode()
	uri := fmt.Sprintf("anytls://%s@%s", formatUserinfo(n.Password), hostPort)
	if query != "" {
		uri += "?" + query
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

func emitHysteria2(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}

	if n.ServerName != "" {
		v.Set("sni", n.ServerName)
	}
	if n.Insecure {
		v.Set("insecure", "1")
	}
	if len(n.ALPN) > 0 {
		v.Set("alpn", strings.Join(n.ALPN, ","))
	}
	if n.ObfsType != "" {
		v.Set("obfs", n.ObfsType)
		if n.ObfsPass != "" {
			v.Set("obfs-password", n.ObfsPass)
		}
	}
	if n.UpMbps > 0 {
		v.Set("upmbps", strconv.Itoa(n.UpMbps))
	}
	if n.DownMbps > 0 {
		v.Set("downmbps", strconv.Itoa(n.DownMbps))
	}
	if n.Ports != "" {
		v.Set("mport", n.Ports)
	}
	if n.HopInterval != "" {
		v.Set("hop-interval", n.HopInterval)
	}

	query := v.Encode()
	uri := fmt.Sprintf("hysteria2://%s@%s", formatUserinfo(n.Password), hostPort)
	if query != "" {
		uri += "?" + query
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

func emitTUIC(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}

	if n.CongestionControl != "" {
		v.Set("congestion_control", n.CongestionControl)
	}
	if n.UDPRelayMode != "" {
		v.Set("udp_relay_mode", n.UDPRelayMode)
	}
	if len(n.ALPN) > 0 {
		v.Set("alpn", strings.Join(n.ALPN, ","))
	}
	if n.ServerName != "" {
		v.Set("sni", n.ServerName)
	}
	if n.Insecure {
		v.Set("allow_insecure", "1")
	}
	if n.DisableSNI {
		v.Set("disable_sni", "1")
	}
	if n.ZeroRTTHandshake {
		v.Set("reduce_rtt", "1")
	}

	query := v.Encode()
	uri := fmt.Sprintf("tuic://%s@%s", formatUserPass(n.UUID, n.Password), hostPort)
	if query != "" {
		uri += "?" + query
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

func emitVMess(n *model.ProxyNode) (string, error) {
	netType := n.Network
	if netType == "" {
		netType = model.TransportTCP
	}
	vType := "none"
	path := n.Path
	if netType == model.TransportHTTP {
		netType = model.TransportTCP
		vType = "http"
	} else if netType == model.TransportGRPC {
		vType = "gun"
		if n.ServiceName != "" {
			path = n.ServiceName
		}
	} else if netType == model.TransportWS && n.MaxEarlyData > 0 {
		path = model.FormatWSPathEarlyData(path, n.MaxEarlyData)
	}

	v := map[string]any{
		"v":    "2",
		"ps":   n.Tag,
		"add":  n.Server,
		"port": n.Port,
		"id":   n.UUID,
		"aid":  n.AlterID,
		"net":  netType,
		"type": vType,
		"host": n.HeaderHost(),
		"path": path,
		"tls":  "",
	}
	if n.Cipher != "" {
		v["scy"] = n.Cipher
	}
	if n.Fingerprint != "" {
		v["fp"] = n.Fingerprint
	}
	if n.Insecure {
		v["skip-cert-verify"] = true
	}
	if n.Security == model.SecurityTLS {
		v["tls"] = "tls"
		if n.ServerName != "" {
			v["sni"] = n.ServerName
		}
		if len(n.ALPN) > 0 {
			v["alpn"] = strings.Join(n.ALPN, ",")
		}
	}

	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(data), nil
}

func emitWireGuard(n *model.ProxyNode) (string, error) {
	hostPort := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	v := url.Values{}
	if n.PeerPubKey != "" {
		v.Set("publickey", n.PeerPubKey)
	}
	if len(n.LocalAddr) > 0 {
		v.Set("address", strings.Join(n.LocalAddr, ","))
	}
	if n.MTU > 0 {
		v.Set("mtu", strconv.Itoa(n.MTU))
	}
	if n.PreSharedKey != "" {
		v.Set("presharedkey", n.PreSharedKey)
	}
	if len(n.Reserved) > 0 {
		parts := make([]string, len(n.Reserved))
		for i, b := range n.Reserved {
			parts[i] = strconv.Itoa(int(b))
		}
		v.Set("reserved", strings.Join(parts, ","))
	}

	uri := "wireguard://"
	if n.PrivateKey != "" {
		uri += formatUserinfo(n.PrivateKey) + "@"
	}
	uri += hostPort
	if q := v.Encode(); q != "" {
		uri += "?" + q
	}
	if n.Tag != "" {
		uri += "#" + escapeTag(n.Tag)
	}
	return uri, nil
}

// escapeTag encodes the node name for URI fragment (#tag).
// RFC 3986 path percent-encoding (spaces as %20) is required.
// url.QueryEscape must NOT be used because it encodes spaces as '+',
// which proxy clients do not unescape in URL fragments and display as literal '+'.
func escapeTag(tag string) string {
	return url.PathEscape(tag)
}

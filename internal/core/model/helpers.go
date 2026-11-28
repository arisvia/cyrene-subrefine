package model

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// NormalizeNetwork maps client-specific transport spellings onto canonical
// Transport* constants.
func NormalizeNetwork(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "raw":
		return TransportTCP
	case "websocket":
		return TransportWS
	default:
		return s
	}
}

// CanonicalPlugin normalizes Shadowsocks SIP003 plugin names across clients
// (Clash uses "obfs", SIP003/sing-box use "obfs-local").
func CanonicalPlugin(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "":
		return ""
	case "obfs", "simple-obfs", "obfs-local":
		return "obfs-local"
	default:
		return strings.TrimSpace(name)
	}
}

// ParseSIP003Plugin parses a SIP003 plugin parameter (e.g. from `?plugin=` or
// sing-box `plugin` + `plugin_opts`) into a canonical plugin name and options map.
func ParseSIP003Plugin(plugin, optsStr string) (string, map[string]string) {
	if plugin == "" && optsStr == "" {
		return "", nil
	}
	if optsStr == "" && strings.Contains(plugin, ";") {
		parts := strings.SplitN(plugin, ";", 2)
		plugin, optsStr = parts[0], parts[1]
	}
	canon := CanonicalPlugin(plugin)
	if canon == "" {
		return "", nil
	}
	opts := map[string]string{}
	for _, seg := range strings.Split(optsStr, ";") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		k, v, hasEq := strings.Cut(seg, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !hasEq {
			v = "true"
		}
		if canon == "obfs-local" {
			switch k {
			case "obfs":
				k = "mode"
			case "obfs-host":
				k = "host"
			}
		}
		opts[k] = v
	}
	if len(opts) == 0 {
		return canon, nil
	}
	return canon, opts
}

// FormatSIP003Plugin formats a canonical plugin + options map back to the
// SIP003 / sing-box string representation.
func FormatSIP003Plugin(plugin string, opts map[string]string) (string, string) {
	canon := CanonicalPlugin(plugin)
	if canon == "" {
		return "", ""
	}
	if len(opts) == 0 {
		return canon, ""
	}
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := opts[k]
		outKey := k
		if canon == "obfs-local" {
			switch k {
			case "mode":
				outKey = "obfs"
			case "host":
				outKey = "obfs-host"
			}
		}
		if v == "true" && canon == "v2ray-plugin" && outKey == "tls" {
			parts = append(parts, "tls")
		} else {
			parts = append(parts, outKey+"="+v)
		}
	}
	return canon, strings.Join(parts, ";")
}

// ParseWSPathEarlyData splits `?ed=<N>` from a WebSocket path into the clean
// HTTP path and sing-box/Clash early data settings.
func ParseWSPathEarlyData(rawPath string) (cleanPath string, maxEarlyData int, headerName string) {
	if rawPath == "" {
		return "", 0, ""
	}
	base, rawQuery, hasQ := strings.Cut(rawPath, "?")
	if !hasQ {
		return rawPath, 0, ""
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawPath, 0, ""
	}
	edStr := q.Get("ed")
	if edStr == "" {
		return rawPath, 0, ""
	}
	n, err := strconv.Atoi(edStr)
	if err != nil || n <= 0 {
		return rawPath, 0, ""
	}
	q.Del("ed")
	if base == "" {
		base = "/"
	}
	if encoded := q.Encode(); encoded != "" {
		base += "?" + encoded
	}
	return base, n, "Sec-WebSocket-Protocol"
}

// FormatWSPathEarlyData attaches `?ed=<N>` onto a WebSocket path for URI output.
func FormatWSPathEarlyData(path string, maxED int) string {
	if maxED <= 0 {
		return path
	}
	if path == "" {
		path = "/"
	}
	if strings.Contains(path, "ed=") {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sed=%d", path, sep, maxED)
}

// ParseBandwidthMbps parses Clash/URI bandwidth values such as 100, "100 Mbps",
// "1 Gbps", or "500 Kbps" into Mbps (rounded to at least 1 if positive).
func ParseBandwidthMbps(raw any) int {
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		s := strings.TrimSpace(strings.ToLower(v))
		if s == "" {
			return 0
		}
		var val float64
		var unit string
		if _, err := fmt.Sscanf(s, "%f%s", &val, &unit); err != nil {
			if _, err2 := fmt.Sscanf(s, "%f", &val); err2 != nil {
				return 0
			}
		}
		if val <= 0 {
			return 0
		}
		switch {
		case strings.HasPrefix(unit, "g"):
			val *= 1000
		case strings.HasPrefix(unit, "k"):
			val /= 1000
		}
		mbps := int(val)
		if mbps <= 0 {
			return 1
		}
		return mbps
	}
	return 0
}

// FormatSingboxDuration normalizes a hop interval string ("30", "30s") into
// a Go duration string for sing-box ("30s") or strips empty values.
func FormatSingboxDuration(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if _, err := strconv.Atoi(s); err == nil {
		return s + "s"
	}
	return s
}

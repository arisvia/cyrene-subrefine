package parser

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

func applyWSEarlyData(node *model.ProxyNode, rawPath string) {
	cleanPath, ed, edHeader := model.ParseWSPathEarlyData(rawPath)
	node.Path = cleanPath
	if ed > 0 {
		node.MaxEarlyData = ed
		node.EarlyDataHeader = edHeader
	}
}

func defaultNodeTag(node *model.ProxyNode, prefix string) {
	if node.Tag == "" {
		node.Tag = fmt.Sprintf("%s-%s:%d", prefix, node.Server, node.Port)
	}
}

func applyURITLS(node *model.ProxyNode, q url.Values, security string, sniFallbackPeer bool, extraInsecureKeys ...string) {
	node.Security = security
	if sniFallbackPeer {
		node.ServerName = firstNonEmpty(q.Get("sni"), q.Get("peer"))
	} else {
		node.ServerName = q.Get("sni")
	}
	node.Fingerprint = q.Get("fp")
	node.ALPN = splitCSV(q.Get("alpn"))
	node.Insecure = parseBoolParam(q, "allowInsecure", "insecure", "allow_insecure") ||
		(len(extraInsecureKeys) > 0 && parseBoolParam(q, extraInsecureKeys...))
}

func parseAnyInt(raw any) int {
	switch val := raw.(type) {
	case int:
		return val
	case int64:
		return int(val)
	case float64:
		return int(val)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(val))
		return n
	}
	return 0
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

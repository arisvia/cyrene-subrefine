package emitter

import (
	"sort"
	"strings"
)

// FamilyOptions describes what the console may offer for one client family:
// whether a full-config template is loaded, and which inbound kinds it
// declares. Lives in emitter so the api interface stays free of a service
// dependency (api defines the registry contract, service implements it).
type FamilyOptions struct {
	Available bool     `json:"available"`
	Inbounds  []string `json:"inbounds"`
}

// FullOptions are the per-delivery switches that turn a generic template into
// a concrete config. They are baked into the delivery URL, never stored on the
// subscription, so one subscription can serve any combination simultaneously.
type FullOptions struct {
	// Inbounds is the selected subset of inbound kinds to keep. Recognised
	// values: "mixed", "tun", "tproxy". Inbounds whose kind is not listed are
	// dropped; any other (custom) inbound is always kept.
	Inbounds []string
	// IPv6, when non-nil, forces the config's IPv6 posture: true => dual-stack
	// (sing-box prefer_ipv4, Clash ipv6: true), false => IPv4-only. nil leaves
	// the template's own setting intact.
	IPv6 *bool
	// Platform names the client platform the config is being delivered to.
	// Recognised values: "linux", "macos", "windows", "android", "ios", "openwrt".
	// Keys the template marks as platform-conditional (see platformKey) are
	// kept only when they list this platform; an empty Platform keeps them all.
	Platform string
}

// platformKey is the template-side marker for platform-conditional keys.
// A template declares it beside the keys it guards, mapping each guarded
// sibling key to the platforms that keep it:
//
//	"route": {
//	  "final": "Available",
//	  "default_mark": "0xff",
//	  "$platform": { "default_mark": ["linux", "openwrt"] }
//	}
//
// A platform named in a key's list keeps it; any other platform drops it, and
// the guard itself never ships. Unguarded siblings (final, rules, ...) are
// always kept. This exists because some keys are meaningful on one platform
// and dead or harmful on another — route.default_mark feeds the tproxy OUTPUT
// chain on Linux/OpenWrt, while Windows and Android have no such chain.
const platformKey = "$platform"

// applyPlatform resolves every "$platform" guard in the document, dropping the
// guarded keys the requested platform does not list. An empty platform keeps
// every guarded key, so a bare &full=1 still yields the template as authored.
// Nested guards are handled depth-first so a guarded subtree can itself contain
// guards. Returns the number of keys dropped, for diagnostics.
func applyPlatform(node any, platform string) int {
	dropped := 0
	switch v := node.(type) {
	case map[string]any:
		if rawGuard, exists := v[platformKey]; exists {
			delete(v, platformKey)
			if guard, ok := rawGuard.(map[string]any); ok {
				if platform != "" {
					for key, platforms := range guard {
						if _, present := v[key]; !present {
							continue
						}
						if !platformListed(platforms, platform) {
							delete(v, key)
							dropped++
						}
					}
				}
			}
		}
		for _, child := range v {
			dropped += applyPlatform(child, platform)
		}
	case []any:
		for _, child := range v {
			dropped += applyPlatform(child, platform)
		}
	}
	return dropped
}

// platformListed reports whether want appears in a guard entry's platform
// list, case-insensitively. A malformed entry (not a list of strings) matches
// nothing, so a typo cannot silently keep a platform-specific key everywhere.
func platformListed(platforms any, want string) bool {
	list, ok := platforms.([]any)
	if !ok {
		return false
	}
	for _, p := range list {
		if s, ok := p.(string); ok && strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

// managedInbounds are the inbound kinds the option switch controls. Everything
// else in a template is operator-authored plumbing that always ships.
var managedInbounds = map[string]bool{"mixed": true, "tun": true, "tproxy": true}

func selected(set []string, want string) bool {
	for _, s := range set {
		if s == want {
			return true
		}
	}
	return false
}

// keepInbound reports whether a sing-box inbound (by its "type") survives the
// selected option set. Unmanaged types are always kept.
func keepInbound(inboundType string, sel []string) bool {
	if !managedInbounds[inboundType] {
		return true
	}
	return selected(sel, inboundType)
}

// clashKeyForOption maps a delivery option to the mihomo top-level keys it
// owns. Selecting an option keeps those keys; deselecting removes them.
var clashKeyForOption = map[string][]string{
	"mixed":  {"mixed-port", "port", "socks-port"},
	"tun":    {"tun"},
	"tproxy": {"tproxy-port", "redir-port"},
}

// applySingboxIPv6 sets the sing-box DNS strategy from the IPv6 switch.
func applySingboxIPv6(doc map[string]any, ipv6 *bool) {
	if ipv6 == nil {
		return
	}
	dns, _ := doc["dns"].(map[string]any)
	if dns == nil {
		dns = map[string]any{}
		doc["dns"] = dns
	}
	if *ipv6 {
		dns["strategy"] = "prefer_ipv4"
	} else {
		dns["strategy"] = "ipv4_only"
	}
}

// applyClashIPv6 sets mihomo's top-level and DNS IPv6 switches.
func applyClashIPv6(doc map[string]any, ipv6 *bool) {
	if ipv6 == nil {
		return
	}
	doc["ipv6"] = *ipv6
	if dns, ok := doc["dns"].(map[string]any); ok {
		dns["ipv6"] = *ipv6
	}
}

// sortOptions returns option names that appear in a template, deterministically.
func sortOptions(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

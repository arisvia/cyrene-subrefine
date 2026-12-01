package emitter

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// allOpts keeps every managed inbound so the injection tests are unaffected
// by the option switch.
func allOpts() FullOptions { return FullOptions{Inbounds: []string{"mixed", "tun", "tproxy"}} }

func fullNodes() []*model.ProxyNode {
	return []*model.ProxyNode{
		{Tag: "HK-01", Type: model.ProtoShadowsocks, Server: "1.2.3.4", Port: 8388, Method: "aes-128-gcm", Password: "p"},
		{Tag: "US-LA", Type: model.ProtoTrojan, Server: "5.6.7.8", Port: 443, Password: "pw", Security: model.SecurityTLS},
		{Tag: "JP-RT", Type: model.ProtoVMess, Server: "9.9.9.9", Port: 443, UUID: "u", Security: model.SecurityTLS},
	}
}

const sbTemplate = `{
  "log": {"level": "info"},
  "inbounds": [{"type": "tun", "tag": "tun-in", "address": ["172.18.0.1/30"], "auto_route": true}],
  "outbounds": [
    {"type": "direct", "tag": "Direct"},
    {"type": "direct", "tag": "@subrefine"},
    {"type": "urltest", "tag": "Auto", "outbounds": ["@subrefine"], "url": "https://www.gstatic.com/generate_204"},
    {"type": "urltest", "tag": "HK", "outbounds": ["@subrefine:(?i)(HK|港)", "Direct"]},
    {"type": "selector", "tag": "Available", "outbounds": ["Auto", "HK", "@subrefine", "Direct"]}
  ],
  "route": {"final": "Available"}
}`

func TestSingboxFullTemplateLoadValidation(t *testing.T) {
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[]}`)); err == nil {
		t.Fatal("template without injection point must fail")
	}
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[
		{"type":"direct","tag":"@subrefine"},{"type":"direct","tag":"@subrefine"}]}`)); err == nil {
		t.Fatal("two injection points must fail")
	}
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[
		{"type":"direct","tag":"@subrefine"},
		{"type":"selector","tag":"G","outbounds":["@subrefine:("]}]}`)); err == nil {
		t.Fatal("invalid marker regex must fail at load")
	}
	if _, err := LoadSingboxTemplate([]byte(sbTemplate)); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
}

func TestSingboxFullRenderInjectsAndExpands(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(sbTemplate))
	if err != nil {
		t.Fatal(err)
	}
	data, err := tmpl.Render(fullNodes(), allOpts())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Outbounds []struct {
			Type      string   `json:"type"`
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
		Route map[string]any `json:"route"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("render is not valid json: %v", err)
	}
	// Explicit both-spelling check: "@subrefine" is NOT a substring of
	// "@cyrene-subrefine", so a single check cannot cover both.
	for _, marker := range []string{"@cyrene-subrefine", "@subrefine"} {
		if strings.Contains(string(data), marker) {
			t.Fatalf("marker %q leaked into output: %s", marker, data)
		}
	}

	byTag := map[string]int{}
	var order []string
	for _, ob := range doc.Outbounds {
		byTag[ob.Tag]++
		order = append(order, ob.Tag)
	}
	// Injection replaced the marker outbound in place: nodes sit between
	// Direct and Auto, marker gone.
	if byTag["@subrefine"] != 0 {
		t.Fatal("injection marker outbound survived")
	}
	for _, want := range []string{"HK-01", "US-LA", "JP-RT"} {
		if byTag[want] != 1 {
			t.Fatalf("node outbound %s missing or duplicated: %v", want, order)
		}
	}
	if order[0] != "Direct" || order[1] != "HK-01" || order[4] != "Auto" {
		t.Fatalf("injection not in place: %v", order)
	}

	var auto, hk, avail []string
	for _, ob := range doc.Outbounds {
		switch ob.Tag {
		case "Auto":
			auto = ob.Outbounds
		case "HK":
			hk = ob.Outbounds
		case "Available":
			avail = ob.Outbounds
		}
	}
	if strings.Join(auto, ",") != "HK-01,US-LA,JP-RT" {
		t.Fatalf("bare marker expansion wrong: %v", auto)
	}
	// regex group keeps literal entries after the matched subset
	if strings.Join(hk, ",") != "HK-01,Direct" {
		t.Fatalf("regex expansion wrong: %v", hk)
	}
	if strings.Join(avail, ",") != "Auto,HK,HK-01,US-LA,JP-RT,Direct" {
		t.Fatalf("mixed group expansion wrong: %v", avail)
	}
}

func TestSingboxFullRenderRegexFallbackAndGuards(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(sbTemplate))
	if err != nil {
		t.Fatal(err)
	}
	// No node matches the HK regex: the group degrades to Direct (compatible)
	// instead of dumping unrelated nodes (like FRA-01) into the group.
	only := []*model.ProxyNode{{Tag: "FRA-01", Type: model.ProtoShadowsocks, Server: "1.1.1.1", Port: 1, Method: "aes-128-gcm", Password: "p"}}
	data, err := tmpl.Render(only, allOpts())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"tag": "HK"`) {
		t.Fatalf("HK group must stay in output: %s", data)
	}
	var doc struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	json.Unmarshal(data, &doc)
	for _, ob := range doc.Outbounds {
		if ob.Tag == "HK" {
			if strings.Join(ob.Outbounds, ",") != "Direct" {
				t.Fatalf("regex-with-no-match must fall back to Direct: %v", ob.Outbounds)
			}
		}
	}

	// Zero deliverable nodes is an explicit error, never an empty config.
	if _, err := tmpl.Render(nil, allOpts()); !errors.Is(err, ErrNoDeliverableNodes) {
		t.Fatalf("empty node set: %v, want ErrNoDeliverableNodes", err)
	}
	// WG-only node set is likewise undeliverable to sing-box.
	wgOnly := []*model.ProxyNode{{Tag: "WG", Type: model.ProtoWireGuard, Server: "1.2.3.4", Port: 51820, PrivateKey: "k", PeerPubKey: "p"}}
	if _, err := tmpl.Render(wgOnly, allOpts()); !errors.Is(err, ErrNoDeliverableNodes) {
		t.Fatalf("wg-only node set: %v, want ErrNoDeliverableNodes", err)
	}
}

func TestSingboxFullRenderRejectsStrayMarker(t *testing.T) {
	// A marker in route (no list expansion happens there) must fail loudly.
	tmpl, err := LoadSingboxTemplate([]byte(`{"outbounds":[{"type":"direct","tag":"@subrefine"}],"route":{"final":"@subrefine"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmpl.Render(fullNodes(), allOpts()); err == nil || !strings.Contains(err.Error(), "outside outbounds group lists") {
		t.Fatalf("stray marker must error, got %v", err)
	}
}

const clashTemplate = `log-level: info
mixed-port: 7890
tun:
  enable: true
  stack: system
proxies:
  - name: Direct-Local
    type: direct
  - name: "@subrefine"
proxy-groups:
  - name: AUTO
    type: url-test
    proxies: ["@subrefine"]
  - name: HK
    type: select
    proxies: ["@subrefine:(?i)(HK|港)", "AUTO"]
rules:
  - GEOSITE,cn,DIRECT
  - MATCH,HK
`

func TestClashFullTemplateRender(t *testing.T) {
	tmpl, err := LoadClashFullTemplate([]byte(clashTemplate))
	if err != nil {
		t.Fatalf("valid clash template rejected: %v", err)
	}
	nodes := fullNodes()
	nodes = append(nodes, &model.ProxyNode{Tag: "WG-DE", Type: model.ProtoWireGuard, Server: "1.2.3.4", Port: 51820, PrivateKey: "a", PeerPubKey: "b", LocalAddr: []string{"10.0.0.2/32"}})
	data, err := tmpl.Render(nodes, allOpts())
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, marker := range []string{"@cyrene-subrefine", "@subrefine"} {
		if strings.Contains(out, marker) {
			t.Fatalf("marker %q leaked: %s", marker, out)
		}
	}
	// clash carries wireguard, unlike the sing-box target.
	for _, want := range []string{"name: HK-01", "name: WG-DE", "type: wireguard"} {
		if !strings.Contains(out, want) {
			t.Fatalf("clash full output missing %q:\n%s", want, out)
		}
	}
	// Group expansion: AUTO all four, HK only HK-01 + literal AUTO.
	for _, want := range []string{"- HK-01", "- AUTO"} {
		if !strings.Contains(out, want) {
			t.Fatalf("clash group expansion missing %q:\n%s", want, out)
		}
	}
}

func TestClashFullTemplateLoadValidation(t *testing.T) {
	if _, err := LoadClashFullTemplate([]byte("proxies: []\n")); err == nil {
		t.Fatal("missing injection must fail")
	}
	if _, err := LoadClashFullTemplate([]byte("proxy-groups:\n  - {name: G, type: select, proxies: [\"@subrefine:(\"]}\nproxies:\n  - {name: \"@subrefine\"}\n")); err == nil {
		t.Fatal("invalid marker regex must fail at load")
	}
}

const sbMultiTemplate = `{
  "dns": {"servers": [], "strategy": "ipv4_only"},
  "inbounds": [
    {"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 7890},
    {"type": "tun", "tag": "tun-in", "address": ["172.18.0.1/30"], "auto_route": true},
    {"type": "tproxy", "tag": "tp-in", "listen": "127.0.0.1", "listen_port": 9000},
    {"type": "redirect", "tag": "keep-me", "listen": "127.0.0.1", "listen_port": 9300}
  ],
  "outbounds": [
    {"type": "direct", "tag": "@subrefine"},
    {"type": "selector", "tag": "G", "outbounds": ["@subrefine"]}
  ]
}`

func TestSingboxFullRenderFiltersInbounds(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(sbMultiTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tmpl.InboundOptions(), ","); got != "mixed,tproxy,tun" {
		t.Fatalf("InboundOptions = %q, want mixed,tproxy,tun (redirect is unmanaged)", got)
	}

	data, err := tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Inbounds []struct {
			Type string `json:"type"`
			Tag  string `json:"tag"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	for _, in := range doc.Inbounds {
		kept[in.Type] = true
	}
	if !kept["tun"] {
		t.Fatal("selected tun dropped")
	}
	if kept["mixed"] || kept["tproxy"] {
		t.Fatalf("unselected managed inbounds survived: %v", kept)
	}
	if !kept["redirect"] {
		t.Fatal("unmanaged (custom) inbound must always be kept")
	}
}

func TestSingboxFullRenderIPv6(t *testing.T) {
	tmpl, _ := LoadSingboxTemplate([]byte(sbMultiTemplate))
	on := true
	off := false
	data, _ := tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}, IPv6: &on})
	if !strings.Contains(string(data), `"strategy": "prefer_ipv4"`) {
		t.Fatalf("ipv6 on must set prefer_ipv4: %s", data)
	}
	data, _ = tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}, IPv6: &off})
	if !strings.Contains(string(data), `"strategy": "ipv4_only"`) {
		t.Fatalf("ipv6 off must set ipv4_only: %s", data)
	}
	// nil leaves the template's own strategy untouched.
	data, _ = tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}})
	if !strings.Contains(string(data), `"strategy": "ipv4_only"`) {
		t.Fatalf("nil ipv6 must not change strategy: %s", data)
	}
}

const clashMultiTemplate = `log-level: info
ipv6: true
mixed-port: 7890
tproxy-port: 9000
redir-port: 9300
tun:
  enable: true
  stack: system
dns:
  enable: true
  ipv6: true
proxies:
  - name: "@subrefine"
proxy-groups:
  - name: AUTO
    type: url-test
    proxies: ["@subrefine"]
rules:
  - MATCH,AUTO
`

func TestClashFullRenderFiltersInbounds(t *testing.T) {
	tmpl, err := LoadClashFullTemplate([]byte(clashMultiTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tmpl.InboundOptions(), ","); got != "mixed,tproxy,tun" {
		t.Fatalf("InboundOptions = %q", got)
	}
	data, err := tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}})
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if !strings.Contains(out, "tun:") {
		t.Fatal("selected tun removed")
	}
	for _, banned := range []string{"mixed-port:", "tproxy-port:", "redir-port:"} {
		if strings.Contains(out, banned) {
			t.Fatalf("unselected listener key %q survived:\n%s", banned, out)
		}
	}
}

func TestClashFullRenderIPv6(t *testing.T) {
	tmpl, _ := LoadClashFullTemplate([]byte(clashMultiTemplate))
	off := false
	data, _ := tmpl.Render(fullNodes(), FullOptions{Inbounds: []string{"tun"}, IPv6: &off})
	out := string(data)
	if !strings.Contains(out, "ipv6: false") {
		t.Fatalf("ipv6 off must set top-level ipv6:false:\n%s", out)
	}
	// dns.ipv6 must follow too.
	if strings.Count(out, "ipv6: false") < 2 {
		t.Fatalf("dns.ipv6 must also be false:\n%s", out)
	}
}

func TestFullTemplatesDeduplicateTagsAndClashDirectFallback(t *testing.T) {
	dupNodes := []*model.ProxyNode{
		{Tag: "HK-01", Type: model.ProtoShadowsocks, Server: "1.1.1.1", Port: 8388, Method: "aes-128-gcm", Password: "p"},
		{Tag: "HK-01", Type: model.ProtoShadowsocks, Server: "2.2.2.2", Port: 8388, Method: "aes-128-gcm", Password: "p"},
	}

	// Singbox full template disambiguates duplicate tags & respects lowercase "direct" fallback.
	sbTmpl, err := LoadSingboxTemplate([]byte(`{
	  "outbounds": [
	    {"type": "direct", "tag": "direct"},
	    {"type": "direct", "tag": "@subrefine"},
	    {"type": "urltest", "tag": "Auto", "outbounds": ["@subrefine"]},
	    {"type": "urltest", "tag": "JP", "outbounds": ["@subrefine:(?i)(JP)"]}
	  ]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	sbOut, err := sbTmpl.Render(dupNodes, allOpts())
	if err != nil {
		t.Fatal(err)
	}
	sbStr := string(sbOut)
	if !strings.Contains(sbStr, `"tag": "HK-01 (2)"`) {
		t.Fatalf("singbox duplicate tag not disambiguated:\n%s", sbStr)
	}
	if strings.Contains(sbStr, `"Direct"`) || !strings.Contains(sbStr, `"direct"`) {
		t.Fatalf("singbox zero-match fallback ignored template direct tag:\n%s", sbStr)
	}

	// Clash full template zero-match falls back to uppercase DIRECT, never "Direct".
	clTmpl, err := LoadClashFullTemplate([]byte(`proxies:
  - name: "@subrefine"
proxy-groups:
  - name: TW
    type: select
    proxies: ["@subrefine:(?i)(TW)"]
`))
	if err != nil {
		t.Fatal(err)
	}
	clOut, err := clTmpl.Render(dupNodes, allOpts())
	if err != nil {
		t.Fatal(err)
	}
	clStr := string(clOut)
	if !strings.Contains(clStr, "HK-01 (2)") {
		t.Fatalf("clash duplicate tag not disambiguated:\n%s", clStr)
	}
	if !strings.Contains(clStr, "- DIRECT") || strings.Contains(clStr, "- Direct") {
		t.Fatalf("clash zero-match fallback must be DIRECT:\n%s", clStr)
	}
}

// --- canonical @cyrene-subrefine marker (legacy @subrefine cases above) ---

// sbCanonicalTemplate is sbTemplate rewritten to the canonical marker.
var sbCanonicalTemplate = strings.ReplaceAll(sbTemplate, "@subrefine", "@cyrene-subrefine")

func TestSingboxFullCanonicalMarkerLoadAndExpand(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(sbCanonicalTemplate))
	if err != nil {
		t.Fatalf("canonical-marker template rejected: %v", err)
	}
	data, err := tmpl.Render(fullNodes(), allOpts())
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	// "@cyrene-subrefine" does NOT contain "@subrefine" as a substring
	// (the "@" is separated by "cyrene-"), so leak checks must test both
	// spellings explicitly.
	for _, marker := range []string{"@cyrene-subrefine", "@subrefine"} {
		if strings.Contains(out, marker) {
			t.Fatalf("marker %q leaked into output: %s", marker, out)
		}
	}
	var doc struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("render is not valid json: %v", err)
	}
	for _, ob := range doc.Outbounds {
		switch ob.Tag {
		case "Auto":
			if strings.Join(ob.Outbounds, ",") != "HK-01,US-LA,JP-RT" {
				t.Fatalf("canonical bare-marker expansion wrong: %v", ob.Outbounds)
			}
		case "HK":
			if strings.Join(ob.Outbounds, ",") != "HK-01,Direct" {
				t.Fatalf("canonical regex expansion wrong: %v", ob.Outbounds)
			}
		case "Available":
			if strings.Join(ob.Outbounds, ",") != "Auto,HK,HK-01,US-LA,JP-RT,Direct" {
				t.Fatalf("canonical mixed group expansion wrong: %v", ob.Outbounds)
			}
		}
	}
}

func TestSingboxFullCanonicalMarkerValidation(t *testing.T) {
	// Two canonical injection points must fail, exactly like the legacy form.
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[
		{"type":"direct","tag":"@cyrene-subrefine"},{"type":"direct","tag":"@cyrene-subrefine"}]}`)); err == nil {
		t.Fatal("two canonical injection points must fail")
	}
	// Exactly one injection across BOTH spellings: a legacy + a canonical
	// injection point together are two, not one.
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[
		{"type":"direct","tag":"@subrefine"},{"type":"direct","tag":"@cyrene-subrefine"}]}`)); err == nil {
		t.Fatal("mixed-spelling double injection must fail")
	}
	// Invalid regex behind the canonical prefix must fail at load.
	if _, err := LoadSingboxTemplate([]byte(`{"outbounds":[
		{"type":"direct","tag":"@cyrene-subrefine"},
		{"type":"selector","tag":"G","outbounds":["@cyrene-subrefine:("]}]}`)); err == nil {
		t.Fatal("invalid canonical marker regex must fail at load")
	}
	// Error message must point at the canonical marker.
	_, err := LoadSingboxTemplate([]byte(`{"outbounds":[]}`))
	if err == nil || !strings.Contains(err.Error(), "@cyrene-subrefine") {
		t.Fatalf("injection error should mention canonical marker, got %v", err)
	}
}

func TestSingboxFullMixedMarkerSpellings(t *testing.T) {
	// Legacy injection point, canonical group references (and vice versa in
	// the clash test below): either spelling works at every site.
	tmpl, err := LoadSingboxTemplate([]byte(`{
	  "outbounds": [
	    {"type": "direct", "tag": "Direct"},
	    {"type": "direct", "tag": "@subrefine"},
	    {"type": "urltest", "tag": "Auto", "outbounds": ["@cyrene-subrefine"]},
	    {"type": "urltest", "tag": "HK", "outbounds": ["@cyrene-subrefine:(?i)(HK|港)", "Direct"]}
	  ]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := tmpl.Render(fullNodes(), allOpts())
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"@cyrene-subrefine", "@subrefine"} {
		if strings.Contains(string(data), marker) {
			t.Fatalf("marker %q leaked with mixed spellings: %s", marker, data)
		}
	}
	var doc struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	json.Unmarshal(data, &doc)
	for _, ob := range doc.Outbounds {
		switch ob.Tag {
		case "Auto":
			if strings.Join(ob.Outbounds, ",") != "HK-01,US-LA,JP-RT" {
				t.Fatalf("mixed-spelling bare expansion wrong: %v", ob.Outbounds)
			}
		case "HK":
			if strings.Join(ob.Outbounds, ",") != "HK-01,Direct" {
				t.Fatalf("mixed-spelling regex expansion wrong: %v", ob.Outbounds)
			}
		}
	}
}

func TestSingboxFullRenderRejectsStrayCanonicalMarker(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(`{"outbounds":[{"type":"direct","tag":"@cyrene-subrefine"}],"route":{"final":"@cyrene-subrefine"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmpl.Render(fullNodes(), allOpts()); err == nil || !strings.Contains(err.Error(), "outside outbounds group lists") {
		t.Fatalf("stray canonical marker must error, got %v", err)
	}
}

func TestClashFullCanonicalMarker(t *testing.T) {
	tmpl, err := LoadClashFullTemplate([]byte(strings.ReplaceAll(clashTemplate, "@subrefine", "@cyrene-subrefine")))
	if err != nil {
		t.Fatalf("canonical clash template rejected: %v", err)
	}
	nodes := fullNodes()
	nodes = append(nodes, &model.ProxyNode{Tag: "WG-DE", Type: model.ProtoWireGuard, Server: "1.2.3.4", Port: 51820, PrivateKey: "a", PeerPubKey: "b", LocalAddr: []string{"10.0.0.2/32"}})
	data, err := tmpl.Render(nodes, allOpts())
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, marker := range []string{"@cyrene-subrefine", "@subrefine"} {
		if strings.Contains(out, marker) {
			t.Fatalf("marker %q leaked: %s", marker, out)
		}
	}
	for _, want := range []string{"name: HK-01", "name: WG-DE", "- HK-01", "- AUTO"} {
		if !strings.Contains(out, want) {
			t.Fatalf("canonical clash output missing %q:\n%s", want, out)
		}
	}
}

func TestClashFullCanonicalMarkerValidationAndStray(t *testing.T) {
	// Mixed-spelling double injection must fail.
	if _, err := LoadClashFullTemplate([]byte("proxies:\n  - {name: \"@subrefine\"}\n  - {name: \"@cyrene-subrefine\"}\n")); err == nil {
		t.Fatal("mixed-spelling double injection must fail")
	}
	// Invalid canonical regex fails at load.
	if _, err := LoadClashFullTemplate([]byte("proxy-groups:\n  - {name: G, type: select, proxies: [\"@cyrene-subrefine:(\"]}\nproxies:\n  - {name: \"@cyrene-subrefine\"}\n")); err == nil {
		t.Fatal("invalid canonical marker regex must fail at load")
	}
	// Canonical injection with legacy group refs, plus a stray canonical
	// marker outside the expansion sites.
	tmpl, err := LoadClashFullTemplate([]byte("proxies:\n  - {name: \"@cyrene-subrefine\"}\nproxy-groups:\n  - {name: G, type: select, proxies: [\"@subrefine\"]}\nrules:\n  - \"MATCH,@cyrene-subrefine\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmpl.Render(fullNodes(), allOpts()); err == nil || !strings.Contains(err.Error(), "outside proxies/proxy-groups lists") {
		t.Fatalf("stray canonical marker must error, got %v", err)
	}
}

func TestMarkerHelpersAcceptBothSpellings(t *testing.T) {
	for _, p := range []string{"@cyrene-subrefine", "@subrefine"} {
		if !isMarkerName(p) {
			t.Fatalf("isMarkerName(%q) = false", p)
		}
		if body, ok := markerRegexBody(p + ":(?i)HK"); !ok || body != "(?i)HK" {
			t.Fatalf("markerRegexBody(%q) = %q, %v", p+":(?i)HK", body, ok)
		}
		if !hasMarker([]byte("prefix " + p + " suffix")) {
			t.Fatalf("hasMarker missed %q", p)
		}
	}
	for _, s := range []string{"@cyrene-subrefine-extra", "node", "@cyrene", "@subrefineX"} {
		if isMarkerName(s) {
			t.Fatalf("isMarkerName(%q) = true, want false", s)
		}
	}
	if _, ok := markerRegexBody("@cyrene-subrefine"); ok {
		t.Fatal("bare marker must not parse as regex form")
	}
	if hasMarker([]byte(`{"tag":"HK-01"}`)) {
		t.Fatal("hasMarker false positive")
	}
}

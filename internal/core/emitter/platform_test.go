package emitter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// guardedTemplate is a minimal sing-box template whose route.default_mark is
// platform-guarded: only linux/openwrt have a tproxy OUTPUT chain to feed, so
// windows/android must not receive it, while the unguarded final must survive.
func guardedTemplate() []byte {
	return []byte(`{
  "outbounds": [
    {"type": "direct", "tag": "Direct"},
    {"type": "direct", "tag": "@cyrene-subrefine"}
  ],
  "route": {
    "default_mark": "0xff",
    "final": "Direct",
    "$platform": { "default_mark": ["linux", "openwrt"] }
  }
}`)
}

func renderGuarded(t *testing.T, platform string) map[string]any {
	t.Helper()
	tmpl, err := LoadSingboxTemplate(guardedTemplate())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	nodes := []*model.ProxyNode{{
		Tag: "n1", Type: model.ProtoShadowsocks,
		Server: "1.2.3.4", Port: 443, Method: "aes-128-gcm", Password: "p",
	}}
	data, err := tmpl.Render(nodes, FullOptions{Inbounds: []string{}, Platform: platform})
	if err != nil {
		t.Fatalf("render(%q): %v", platform, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return doc
}

// A platform listed in the guard keeps the guarded key and loses the wrapper.
func TestPlatformKeepsGuardedKey(t *testing.T) {
	for _, p := range []string{"linux", "openwrt", "OpenWrt", "LINUX"} {
		doc := renderGuarded(t, p)
		route, _ := doc["route"].(map[string]any)
		if route == nil {
			t.Fatalf("%s: route missing", p)
		}
		if _, leaked := route[platformKey]; leaked {
			t.Errorf("%s: %s wrapper leaked into output", p, platformKey)
		}
		if got := route["default_mark"]; got != "0xff" {
			t.Errorf("%s: default_mark = %v, want 0xff", p, got)
		}
		if got := route["final"]; got != "Direct" {
			t.Errorf("%s: unguarded sibling final = %v, want Direct", p, got)
		}
	}
}

// A platform absent from the guard drops the guarded key but keeps siblings.
func TestPlatformDropsGuardedKey(t *testing.T) {
	for _, p := range []string{"windows", "android", "ios", "macos"} {
		doc := renderGuarded(t, p)
		route, _ := doc["route"].(map[string]any)
		if route == nil {
			t.Fatalf("%s: route missing", p)
		}
		if _, present := route["default_mark"]; present {
			t.Errorf("%s: default_mark survived but platform is unsupported", p)
		}
		if got := route["final"]; got != "Direct" {
			t.Errorf("%s: unguarded sibling final = %v, want Direct", p, got)
		}
	}
}

// An omitted platform keeps every guarded key: a bare &full=1 must stay loadable.
func TestPlatformEmptyKeepsEverything(t *testing.T) {
	doc := renderGuarded(t, "")
	route, _ := doc["route"].(map[string]any)
	if got := route["default_mark"]; got != "0xff" {
		t.Errorf("default_mark = %v, want 0xff when platform omitted", got)
	}
}

// A guard must never reach the client, on any platform — it is not valid schema.
func TestPlatformWrapperNeverLeaks(t *testing.T) {
	for _, p := range []string{"", "linux", "windows", "openwrt"} {
		tmpl, err := LoadSingboxTemplate(guardedTemplate())
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		nodes := []*model.ProxyNode{{
			Tag: "n1", Type: model.ProtoShadowsocks,
			Server: "1.2.3.4", Port: 443, Method: "aes-128-gcm", Password: "p",
		}}
		data, err := tmpl.Render(nodes, FullOptions{Inbounds: []string{}, Platform: p})
		if err != nil {
			t.Fatalf("render(%q): %v", p, err)
		}
		if strings.Contains(string(data), platformKey) {
			t.Errorf("platform %q: %s leaked into delivered config", p, platformKey)
		}
	}
}

// A non-string guard entry must not count as a match: a typo cannot silently
// keep a platform-specific key on every platform.
func TestPlatformIgnoresMalformedGuardEntry(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(`{
  "outbounds": [
    {"type": "direct", "tag": "Direct"},
    {"type": "direct", "tag": "@cyrene-subrefine"}
  ],
  "route": {"default_mark": "0xff", "final": "Direct", "$platform": {"default_mark": ["linux", 42]}}
}`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	nodes := []*model.ProxyNode{{
		Tag: "n1", Type: model.ProtoShadowsocks,
		Server: "1.2.3.4", Port: 443, Method: "aes-128-gcm", Password: "p",
	}}
	data, err := tmpl.Render(nodes, FullOptions{Inbounds: []string{}, Platform: "42"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	route, _ := doc["route"].(map[string]any)
	if _, present := route["default_mark"]; present {
		t.Error("malformed guard entry matched a platform; it must not")
	}
}

// A non-map $platform value must still be stripped so it never leaks into the output.
func TestPlatformStripsMalformedNonMapGuard(t *testing.T) {
	tmpl, err := LoadSingboxTemplate([]byte(`{
  "outbounds": [
    {"type": "direct", "tag": "Direct"},
    {"type": "direct", "tag": "@cyrene-subrefine"}
  ],
  "route": {"final": "Direct", "$platform": null}
}`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	nodes := []*model.ProxyNode{{
		Tag: "n1", Type: model.ProtoShadowsocks,
		Server: "1.2.3.4", Port: 443, Method: "aes-128-gcm", Password: "p",
	}}
	data, err := tmpl.Render(nodes, FullOptions{Inbounds: []string{}, Platform: "windows"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(string(data), platformKey) {
		t.Errorf("non-map %s leaked into delivered config", platformKey)
	}
}

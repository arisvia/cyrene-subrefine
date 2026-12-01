package emitter

import (
	"fmt"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"gopkg.in/yaml.v3"
)

// ClashFullTemplate is the mihomo counterpart of SingboxTemplate: an
// operator-authored full config (ports/tun/proxy-groups/rules) with node
// injection markers. mihomo already accepts a full YAML over a subscription
// URL, so this makes cyrene-subrefine the single source for both client families.
//
// Template markers (see fullmarkers.go). Both "@cyrene-subrefine" (canonical)
// and the legacy "@subrefine" are accepted at every marker site:
//
//	proxies entry     {- name: "@cyrene-subrefine" }   injection point, replaced
//	                                                   in place by the node proxies
//	proxy-groups      proxies: ["@cyrene-subrefine"]   expands to every delivered
//	                                                   proxy name
//	regex group       proxies: ["@cyrene-subrefine:(?i)(HK|港)"]
//
// Unlike sing-box, WireGuard nodes are kept (mihomo has a wireguard proxy
// type), so clash full delivery carries the complete node set.
type ClashFullTemplate struct {
	raw     []byte
	regexes markerRegexes
}

// LoadClashFullTemplate parses and validates a clash template.
func LoadClashFullTemplate(data []byte) (*ClashFullTemplate, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("clash template is not valid yaml: %w", err)
	}
	list, _ := doc["proxies"].([]any)
	if list == nil {
		return nil, fmt.Errorf(`clash template needs a "proxies" list to inject into`)
	}

	injections := 0
	regexes := markerRegexes{}
	for _, p := range list {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := m["name"].(string); isMarkerName(name) {
			injections++
		}
	}
	groups, _ := doc["proxy-groups"].([]any)
	for _, g := range groups {
		gm, ok := g.(map[string]any)
		if !ok {
			continue
		}
		refs, _ := gm["proxies"].([]any)
		for _, ref := range refs {
			if s, ok := ref.(string); ok {
				if err := regexes.collectMarker(s); err != nil {
					return nil, err
				}
			}
		}
	}
	if injections != 1 {
		return nil, fmt.Errorf(`clash template needs exactly one {name: "%s"} injection proxy (legacy "%s" also accepted), found %d`, canonicalMarkerPrefix, markerPrefix, injections)
	}

	return &ClashFullTemplate{raw: data, regexes: regexes}, nil
}

// InboundOptions reports which managed listener kinds (mixed/tun/tproxy) this
// clash template declares, by presence of their top-level keys.
func (t *ClashFullTemplate) InboundOptions() []string {
	var doc map[string]any
	if err := yaml.Unmarshal(t.raw, &doc); err != nil {
		return nil
	}
	var found []string
	for opt, keys := range clashKeyForOption {
		for _, k := range keys {
			if _, ok := doc[k]; ok {
				found = append(found, opt)
				break
			}
		}
	}
	return sortOptions(found)
}

// Render splices the node proxies into a fresh copy of the template, keeps
// only the option-enabled listener keys, and applies the IPv6 posture.
func (t *ClashFullTemplate) Render(nodes []*model.ProxyNode, opts FullOptions) ([]byte, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(t.raw, &doc); err != nil {
		return nil, fmt.Errorf("clash template re-parse: %w", err)
	}

	var (
		nodeProxies []any
		nodeNames   []string
	)
	list, _ := doc["proxies"].([]any)
	used := map[string]int{}
	for _, p := range list {
		if m, ok := p.(map[string]any); ok {
			if name, _ := m["name"].(string); name != "" && !isMarkerName(name) {
				used[name] = 1
			}
		}
	}
	for _, n := range nodes {
		if n == nil {
			continue
		}
		cpy := n.Clone()
		cpy.Tag = ensureUniqueTag(used, cpy.Tag)
		p, err := ToClashProxy(cpy)
		if err != nil || p == nil {
			continue
		}
		nodeProxies = append(nodeProxies, p)
		nodeNames = append(nodeNames, cpy.Tag)
	}
	if len(nodeProxies) == 0 {
		return nil, ErrNoDeliverableNodes
	}

	rendered := make([]any, 0, len(list)+len(nodeProxies))
	for _, p := range list {
		m, ok := p.(map[string]any)
		if !ok {
			rendered = append(rendered, p)
			continue
		}
		if name, _ := m["name"].(string); !isMarkerName(name) {
			rendered = append(rendered, p)
			continue
		}
		rendered = append(rendered, nodeProxies...)
	}
	doc["proxies"] = rendered

	groups, _ := doc["proxy-groups"].([]any)
	for _, g := range groups {
		gm, ok := g.(map[string]any)
		if !ok {
			continue
		}
		refs, isList := gm["proxies"].([]any)
		if !isList {
			continue
		}
		expanded, err := expandMarkerList(refs, nodeNames, t.regexes, "DIRECT")
		if err != nil {
			return nil, err
		}
		gm["proxies"] = expanded
	}
	doc["proxy-groups"] = groups

	// Drop listener keys for options that were not selected (mixed-port,
	// tun, tproxy-port/redir-port, ...).
	for opt, keys := range clashKeyForOption {
		if selected(opts.Inbounds, opt) {
			continue
		}
		for _, k := range keys {
			delete(doc, k)
		}
	}
	applyClashIPv6(doc, opts.IPv6)

	// Same leak guard as sing-box: a marker outside the two expansion sites
	// would reach the client as a dangling group member.
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("clash template render: %w", err)
	}
	if hasMarker(out) {
		return nil, fmt.Errorf("clash template contains %s markers outside proxies/proxy-groups lists", canonicalMarkerPrefix)
	}
	return out, nil
}

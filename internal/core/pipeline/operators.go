package pipeline

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// RegexRename applies regex pattern replacement to node tags. An empty
// pattern is a no-op: regexp.Compile("") would match at every rune boundary
// and shred every tag, so it must never reach ReplaceAllString.
func RegexRename(nodes []*model.ProxyNode, pattern, repl string) []*model.ProxyNode {
	if pattern == "" {
		return nodes
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nodes
	}
	out := make([]*model.ProxyNode, len(nodes))
	for i, n := range nodes {
		out[i] = n.Clone()
	}
	renameCompiledInPlace(out, re, repl)
	return out
}

func renameInPlace(nodes []*model.ProxyNode, pattern, repl string) {
	if pattern == "" {
		return
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return
	}
	renameCompiledInPlace(nodes, re, repl)
}

func renameCompiledInPlace(nodes []*model.ProxyNode, re *regexp.Regexp, repl string) {
	for _, n := range nodes {
		n.Tag = strings.TrimSpace(re.ReplaceAllString(n.Tag, repl))
	}
}

// FilterOptions configures node retention across tag regex, protocol allow-list,
// and region allow/deny lists.
type FilterOptions struct {
	IncludePattern string
	ExcludePattern string
	Types          []string
	Regions        []string
	ExcludeRegions []string
}

// Filter retains nodes whose tag matches includePattern but not excludePattern,
// and whose protocol is in types (empty, or nothing recognizable, = all protocols).
// Protocol names accept the usual aliases (ss, hy2, wg, ...); unknown entries are
// dropped rather than treated as a constraint, so a typo can never deliver zero nodes.
func Filter(nodes []*model.ProxyNode, includePattern, excludePattern string, types ...string) []*model.ProxyNode {
	return FilterWithOptions(nodes, FilterOptions{
		IncludePattern: includePattern,
		ExcludePattern: excludePattern,
		Types:          types,
	})
}

// FilterWithOptions filters nodes by tag regex, protocol allow-list, and ISO2
// region allow/deny lists.
func FilterWithOptions(nodes []*model.ProxyNode, opts FilterOptions) []*model.ProxyNode {
	keep := buildFilterPredicate(opts)
	out := make([]*model.ProxyNode, 0, len(nodes))
	for _, n := range nodes {
		if keep(n) {
			out = append(out, n.Clone())
		}
	}
	return out
}

func buildFilterPredicate(opts FilterOptions) func(*model.ProxyNode) bool {
	var incRe, excRe *regexp.Regexp
	if opts.IncludePattern != "" {
		incRe, _ = regexp.Compile(opts.IncludePattern)
	}
	if opts.ExcludePattern != "" {
		excRe, _ = regexp.Compile(opts.ExcludePattern)
	}

	var allowed map[string]bool
	for _, t := range opts.Types {
		canon, ok := normalizeProtocol(t)
		if !ok {
			continue
		}
		if allowed == nil {
			allowed = make(map[string]bool, len(opts.Types))
		}
		allowed[canon] = true
	}

	allowRegions := normalizeRegionSet(opts.Regions)
	denyRegions := normalizeRegionSet(opts.ExcludeRegions)

	return func(n *model.ProxyNode) bool {
		if allowed != nil && !allowed[n.Type] {
			return false
		}
		if incRe != nil && !incRe.MatchString(n.Tag) {
			return false
		}
		if excRe != nil && excRe.MatchString(n.Tag) {
			return false
		}
		if allowRegions != nil || denyRegions != nil {
			region := DetectRegion(n.Tag)
			if allowRegions != nil && !allowRegions[region] {
				return false
			}
			if denyRegions != nil && region != "" && denyRegions[region] {
				return false
			}
		}
		return true
	}
}

func normalizeRegionSet(codes []string) map[string]bool {
	var set map[string]bool
	for _, raw := range codes {
		if c, ok := NormalizeISO2(raw); ok {
			if set == nil {
				set = make(map[string]bool, len(codes))
			}
			set[c] = true
		}
	}
	return set
}

// protoAliases maps the spellings operators and users actually type onto the
// canonical model.Proto* values.
var protoAliases = map[string]string{
	"ss":          model.ProtoShadowsocks,
	"shadowsocks": model.ProtoShadowsocks,
	"vmess":       model.ProtoVMess,
	"vless":       model.ProtoVLESS,
	"tr":          model.ProtoTrojan,
	"trojan":      model.ProtoTrojan,
	"hy":          model.ProtoHysteria2,
	"hy2":         model.ProtoHysteria2,
	"hysteria":    model.ProtoHysteria2,
	"hysteria2":   model.ProtoHysteria2,
	"wg":          model.ProtoWireGuard,
	"wireguard":   model.ProtoWireGuard,
	"anytls":      model.ProtoAnyTLS,
	"at":          model.ProtoAnyTLS,
	"tuic":        model.ProtoTUIC,
}

func normalizeProtocol(s string) (string, bool) {
	canon, ok := protoAliases[strings.TrimSpace(strings.ToLower(s))]
	return canon, ok
}

// SortOptions configures node ordering by tag, protocol, or priority regex buckets.
type SortOptions struct {
	By       string
	Order    string
	Patterns []string
}

// Sort orders nodes stably by tag (default) or protocol, ascending or descending.
func Sort(nodes []*model.ProxyNode, by, order string) []*model.ProxyNode {
	return SortWithOptions(nodes, SortOptions{By: by, Order: order})
}

// SortWithOptions returns a stably sorted copy of nodes without mutating the input slice.
func SortWithOptions(nodes []*model.ProxyNode, opts SortOptions) []*model.ProxyNode {
	out := make([]*model.ProxyNode, len(nodes))
	copy(out, nodes)
	sortByPermutation(len(out), opts, func(i int) *model.ProxyNode { return out[i] }, func(perm []int) {
		reordered := make([]*model.ProxyNode, len(out))
		for dst, src := range perm {
			reordered[dst] = out[src]
		}
		out = reordered
	})
	return out
}

func sortByPermutation(n int, opts SortOptions, at func(int) *model.ProxyNode, apply func([]int)) {
	if n <= 1 {
		return
	}
	perm := make([]int, n)
	for i := range perm {
		perm[i] = i
	}
	desc := strings.EqualFold(opts.Order, "desc")

	if opts.By == "regex" {
		compiled := make([]*regexp.Regexp, 0, len(opts.Patterns))
		for _, p := range opts.Patterns {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if re, err := regexp.Compile(p); err == nil {
				compiled = append(compiled, re)
			}
		}
		ranks := make([]int, n)
		for i := 0; i < n; i++ {
			tag := at(i).Tag
			rank := len(compiled)
			for idx, re := range compiled {
				if re.MatchString(tag) {
					rank = idx
					break
				}
			}
			ranks[i] = rank
		}
		sort.SliceStable(perm, func(i, j int) bool {
			li, lj := perm[i], perm[j]
			if ranks[li] != ranks[lj] {
				return ranks[li] < ranks[lj]
			}
			if desc {
				return at(li).Tag > at(lj).Tag
			}
			return at(li).Tag < at(lj).Tag
		})
		apply(perm)
		return
	}

	key := func(node *model.ProxyNode) string {
		if opts.By == "protocol" || opts.By == "type" {
			return node.Type + "|" + node.Tag
		}
		return node.Tag
	}
	sort.SliceStable(perm, func(i, j int) bool {
		li, lj := perm[i], perm[j]
		if desc {
			return key(at(li)) > key(at(lj))
		}
		return key(at(li)) < key(at(lj))
	})
	apply(perm)
}

// DeduplicateOptions configures endpoint/credential deduplication and tag disambiguation.
type DeduplicateOptions struct {
	RenameDuplicates bool
}

// Deduplicate removes nodes that are the same endpoint *and* the same identity.
func Deduplicate(nodes []*model.ProxyNode) []*model.ProxyNode {
	return DeduplicateWithOptions(nodes, DeduplicateOptions{})
}

// DeduplicateWithOptions removes identity duplicates and optionally suffixes
// remaining nodes whose display tags collide so clients never shadow outbounds.
func DeduplicateWithOptions(nodes []*model.ProxyNode, opts DeduplicateOptions) []*model.ProxyNode {
	seen := make(map[string]bool, len(nodes))
	out := make([]*model.ProxyNode, 0, len(nodes))

	for _, n := range nodes {
		sig := n.Identity()
		if seen[sig] {
			continue
		}
		seen[sig] = true
		out = append(out, n.Clone())
	}
	if opts.RenameDuplicates {
		disambiguateTags(out)
	}
	return out
}

func disambiguateTags(nodes []*model.ProxyNode) {
	reserved := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		if n.Tag != "" {
			reserved[n.Tag] = true
		}
	}
	firstSeen := make(map[string]bool, len(nodes))
	nextSeq := make(map[string]int, len(nodes))
	for _, n := range nodes {
		base := n.Tag
		if base == "" {
			continue
		}
		if !firstSeen[base] {
			firstSeen[base] = true
			continue
		}
		seq := nextSeq[base]
		if seq < 2 {
			seq = 2
		}
		for {
			candidate := fmt.Sprintf("%s %02d", base, seq)
			seq++
			if !reserved[candidate] {
				reserved[candidate] = true
				nextSeq[base] = seq
				n.Tag = candidate
				break
			}
		}
	}
}

// DecoratorOptions updates node properties across a slice of nodes.
type DecoratorOptions struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	Detour      string `json:"detour,omitempty"`
	Insecure    *bool  `json:"insecure,omitempty"`
	UDP         *bool  `json:"udp,omitempty"`
}

func Decorate(nodes []*model.ProxyNode, opts DecoratorOptions) []*model.ProxyNode {
	out := make([]*model.ProxyNode, len(nodes))
	for i, n := range nodes {
		out[i] = n.Clone()
	}
	decorateInPlace(out, opts)
	return out
}

func decorateInPlace(nodes []*model.ProxyNode, opts DecoratorOptions) {
	for _, n := range nodes {
		if opts.Fingerprint != "" {
			n.Fingerprint = opts.Fingerprint
		}
		if opts.Detour != "" {
			n.Detour = opts.Detour
		}
		if opts.Insecure != nil {
			n.Insecure = *opts.Insecure
		}
		if opts.UDP != nil {
			u := *opts.UDP
			n.UDP = &u
		}
	}
}

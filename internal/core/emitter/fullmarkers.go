package emitter

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// Shared marker machinery for full-config templates (sing-box and clash).
// Two marker prefixes are accepted everywhere, the canonical one first:
//
//	"@cyrene-subrefine"            all delivered node names (canonical)
//	"@cyrene-subrefine:<regex>"    node names matching regex (substring search);
//	                               zero matches falls back to the client's direct
//	                               tag so the referencing group stays loadable
//	"@subrefine" / "@subrefine:<regex>"
//	                               legacy spellings, identical semantics
const (
	canonicalMarkerPrefix = "@cyrene-subrefine"
	markerPrefix          = "@subrefine" // legacy spelling, still accepted
)

// markerPrefixes lists every accepted marker prefix, canonical first.
var markerPrefixes = []string{canonicalMarkerPrefix, markerPrefix}

var markerPrefixBytes = [][]byte{[]byte(canonicalMarkerPrefix), []byte(markerPrefix)}

// isMarkerName reports whether s is exactly a bare marker prefix (either
// spelling), i.e. the "all delivered nodes" form / an injection point.
func isMarkerName(s string) bool {
	for _, p := range markerPrefixes {
		if s == p {
			return true
		}
	}
	return false
}

// markerRegexBody extracts the regex from a "<prefix>:<regex>" marker of
// either spelling. ok is false when s is not a regex-form marker.
func markerRegexBody(s string) (string, bool) {
	for _, p := range markerPrefixes {
		if strings.HasPrefix(s, p+":") {
			return strings.TrimPrefix(s, p+":"), true
		}
	}
	return "", false
}

// hasAnyMarkerPrefix reports whether s starts with any accepted marker
// prefix (bare, regex, or malformed form).
func hasAnyMarkerPrefix(s string) bool {
	for _, p := range markerPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// ErrNoDeliverableNodes is returned by full-config renders when the node set
// contributes nothing injectable: a full config whose groups reference zero
// members is rejected by both clients, so callers must fall back to the
// fragment form (which handles empties explicitly) instead.
var ErrNoDeliverableNodes = errors.New("no deliverable nodes for full config")

type markerRegexes map[string]*regexp.Regexp

// ensureUniqueTag returns tag unchanged when unused, or appends " (2)", " (3)"...
// when a duplicate tag is encountered so sing-box/Clash never reject duplicate tags.
func ensureUniqueTag(used map[string]int, tag string) string {
	if tag == "" {
		tag = "node"
	}
	if used[tag] == 0 {
		used[tag] = 1
		return tag
	}
	n := used[tag] + 1
	for {
		cand := tag + " (" + strconv.Itoa(n) + ")"
		if used[cand] == 0 {
			used[tag] = n
			used[cand] = 1
			return cand
		}
		n++
	}
}

// collectMarker compiles (and caches) the regex behind one marker string.
// The cache is keyed by the full marker string, so both spellings coexist.
func (m markerRegexes) collectMarker(s string) error {
	body, isRegex := markerRegexBody(s)
	if !isRegex {
		return nil
	}
	if _, seen := m[s]; seen {
		return nil
	}
	re, err := regexp.Compile(body)
	if err != nil {
		return fmt.Errorf("template marker %q: %w", s, err)
	}
	m[s] = re
	return nil
}

// expandMarkerList rewrites a group's name list, replacing marker entries
// with concrete node names while preserving order and literal entries.
func expandMarkerList(refs []any, nodeNames []string, rx markerRegexes, directFallback string) ([]any, error) {
	if directFallback == "" {
		directFallback = "Direct"
	}
	out := make([]any, 0, len(refs))
	for _, ref := range refs {
		s, ok := ref.(string)
		if !ok || !hasAnyMarkerPrefix(s) {
			out = append(out, ref)
			continue
		}
		if isMarkerName(s) {
			for _, name := range nodeNames {
				out = append(out, name)
			}
			continue
		}
		re, found := rx[s]
		if !found {
			return nil, fmt.Errorf("uncompiled marker %q in template", s)
		}
		matched := 0
		for _, name := range nodeNames {
			if re.MatchString(name) {
				out = append(out, name)
				matched++
			}
		}
		if matched == 0 {
			// When a region filter matches zero nodes, clients reject an empty
			// group list. Fall back to the template's direct tag without
			// dumping unrelated region nodes into the group.
			alreadyDirect := false
			for _, o := range out {
				if o == directFallback {
					alreadyDirect = true
					break
				}
			}
			if !alreadyDirect {
				out = append(out, directFallback)
			}
		}
	}
	// Deduplicate preserving order (e.g. static fallback after an auto-inserted one).
	seen := make(map[any]bool, len(out))
	deduped := make([]any, 0, len(out))
	for _, item := range out {
		if !seen[item] {
			seen[item] = true
			deduped = append(deduped, item)
		}
	}
	return deduped, nil
}

// hasMarker reports whether the serialized document still contains a marker
// of either spelling (which would mean it leaked into a place no list
// expansion covers). Byte-level on purpose: it must catch markers anywhere,
// not just in list entries.
func hasMarker(data []byte) bool {
	for _, b := range markerPrefixBytes {
		if bytes.Contains(data, b) {
			return true
		}
	}
	return false
}

// collectTaggedNodes converts deliverable nodes with unique tags without deep-cloning
// nested maps or slices, since emitters treat node fields read-only except Tag.
func collectTaggedNodes(
	nodes []*model.ProxyNode,
	used map[string]int,
	skip func(*model.ProxyNode) bool,
	convert func(*model.ProxyNode) (map[string]any, error),
) ([]any, []string) {
	entries := make([]any, 0, len(nodes))
	tags := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n == nil || (skip != nil && skip(n)) {
			continue
		}
		cpy := *n
		cpy.Tag = ensureUniqueTag(used, cpy.Tag)
		item, err := convert(&cpy)
		if err != nil || item == nil {
			continue
		}
		entries = append(entries, item)
		tags = append(tags, cpy.Tag)
	}
	return entries, tags
}

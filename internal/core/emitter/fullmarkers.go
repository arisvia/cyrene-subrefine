package emitter

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Shared marker machinery for full-config templates (sing-box and clash).
// A marker is any string starting with "@subrefine":
//
//	"@subrefine"            all delivered node names
//	"@subrefine:<regex>"    node names matching regex (substring search);
//	                        zero matches falls back to the client's direct
//	                        tag so the referencing group stays loadable
const markerPrefix = "@subrefine"

var markerPrefixBytes = []byte(markerPrefix)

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
func (m markerRegexes) collectMarker(s string) error {
	if s == markerPrefix || !strings.HasPrefix(s, markerPrefix+":") {
		return nil
	}
	if _, seen := m[s]; seen {
		return nil
	}
	re, err := regexp.Compile(strings.TrimPrefix(s, markerPrefix+":"))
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
		if !ok || !strings.HasPrefix(s, markerPrefix) {
			out = append(out, ref)
			continue
		}
		if s == markerPrefix {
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
// (which would mean it leaked into a place no list expansion covers).
func hasMarker(data []byte) bool {
	return bytes.Contains(data, markerPrefixBytes)
}

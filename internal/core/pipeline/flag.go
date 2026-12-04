package pipeline

import (
	"regexp"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
)

// A country flag is a pair of Regional Indicator Symbols (U+1F1E6..U+1F1FF).
var flagPairRE = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)

// normalizeFlagKey lower-cases and strips separators/digits so a dictionary
// key and a tag fragment compare on their letters and CJK runes only.
func normalizeFlagKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '\u4e00' && r <= '\u9fff':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// detectISO2 returns the region code for the first (longest) dictionary key
// present in the tag, or "" when nothing recognizable is found.
func detectISO2(tag string) string {
	compact := normalizeFlagKey(tag)
	for _, e := range flagLong {
		if strings.Contains(compact, e.key) {
			return e.code
		}
	}
	// Short abbreviations only fire on whole ALL-CAPS tokens of 2-3 letters,
	// so "US"/"LA" match "US-01"/"LA 03" without slicing longer words like
	// "VULTR" ("VUL"+"TR") or "PLAZA" ("PLA"+"ZA") into false country codes.
	for _, w := range wordRE.FindAllString(tag, -1) {
		if len(w) < 2 || len(w) > 3 || w != strings.ToUpper(w) {
			continue
		}
		if code, ok := flagAbbr[strings.ToLower(w)]; ok {
			return code
		}
	}
	return ""
}

var wordRE = regexp.MustCompile(`[A-Za-z]+`)

// flagEmoji renders an ISO 3166-1 alpha-2 code as a flag; "" for anything else.
func flagEmoji(code string) string {
	code = strings.ToUpper(code)
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return string([]rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')})
}

// NormalizeISO2 validates and upper-cases a two-letter region code.
func NormalizeISO2(code string) (string, bool) {
	c := strings.TrimSpace(strings.ToUpper(code))
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
		return "", false
	}
	return c, true
}

// DetectRegion returns the normalized ISO 3166-1 alpha-2 region code for a node
// tag, consulting the built-in city/country dictionary first and falling back
// to any existing regional-indicator flag emoji in the tag.
func DetectRegion(tag string) string {
	if code := detectISO2(tag); code != "" {
		return code
	}
	return flagEmojiToISO2(tag)
}

func flagEmojiToISO2(tag string) string {
	match := flagPairRE.FindString(tag)
	if match == "" {
		return ""
	}
	runes := []rune(match)
	if len(runes) != 2 {
		return ""
	}
	a := rune('A') + (runes[0] - 0x1F1E6)
	b := rune('A') + (runes[1] - 0x1F1E6)
	if a < 'A' || a > 'Z' || b < 'A' || b > 'Z' {
		return ""
	}
	return string([]rune{a, b})
}

const (
	FlagModeAdd       = "add"
	FlagModeRemove    = "remove"
	FlagModeNormalize = "normalize"
)

// Flag adds or removes country-flag emoji on node tags.
//   - add: prepend the detected flag, but only when the tag has none yet.
//   - remove: strip every flag pair.
//   - normalize: strip first, then re-detect and prepend (idempotent refresh).
//
// Nodes whose tag matches no dictionary key are left untouched; cover those by
// adding a rename step before this one.
func Flag(nodes []*model.ProxyNode, mode string) []*model.ProxyNode {
	out := make([]*model.ProxyNode, len(nodes))
	for i, n := range nodes {
		out[i] = n.Clone()
	}
	flagInPlace(out, mode)
	return out
}

func flagInPlace(nodes []*model.ProxyNode, mode string) {
	for _, n := range nodes {
		n.Tag = applyFlag(n.Tag, mode)
	}
}

func applyFlag(tag, mode string) string {
	switch mode {
	case FlagModeRemove:
		return trimSpaces(flagPairRE.ReplaceAllString(tag, ""))
	case FlagModeNormalize:
		return prependFlag(trimSpaces(flagPairRE.ReplaceAllString(tag, "")))
	default: // add
		if flagPairRE.MatchString(tag) {
			return tag
		}
		return prependFlag(tag)
	}
}

func prependFlag(tag string) string {
	flag := flagEmoji(detectISO2(tag))
	if flag == "" {
		return tag
	}
	return flag + " " + tag
}

var multiSpaceRE = regexp.MustCompile(`\s{2,}`)

func trimSpaces(s string) string {
	return strings.TrimSpace(multiSpaceRE.ReplaceAllString(s, " "))
}

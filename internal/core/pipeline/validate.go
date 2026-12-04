package pipeline

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

// knownTypes mirrors the operators applyPipeline dispatches on. A step outside
// this set is dropped at delivery time, so it must be rejected at save time
// rather than silently delivering unprocessed nodes.
var knownTypes = map[string]bool{
	"rename":      true,
	"filter":      true,
	"deduplicate": true,
	"decorate":    true,
	"sort":        true,
	"flag":        true,
}

// ValidateSteps reports pipeline configuration that would silently do something
// other than what the operator wrote. Compilers are checked here because a bad
// regex is otherwise ignored at delivery time, which turns a typo into a
// subscription that leaks nodes it was supposed to hide.
func ValidateSteps(steps []storage.PipelineStep) error {
	for i, step := range steps {
		if !knownTypes[step.Type] {
			return fmt.Errorf("pipeline step %d: unknown operator %q (supported: rename, filter, deduplicate, decorate, sort, flag)", i+1, step.Type)
		}
		at := func(err error) error {
			return fmt.Errorf("pipeline step %d (%s): %w", i+1, step.Type, err)
		}
		switch step.Type {
		case "rename":
			if step.Pattern == "" {
				return at(fmt.Errorf("pattern is required (an empty pattern would rewrite every tag)"))
			}
			if err := compileIfSet(step.Pattern); err != nil {
				return at(fmt.Errorf("invalid pattern: %w", err))
			}
		case "filter":
			if err := compileIfSet(step.Include); err != nil {
				return at(fmt.Errorf("invalid include pattern: %w", err))
			}
			if err := compileIfSet(step.Exclude); err != nil {
				return at(fmt.Errorf("invalid exclude pattern: %w", err))
			}
			if err := validateTypes(step.Types); err != nil {
				return at(err)
			}
			if err := validateRegions(step.Regions); err != nil {
				return at(err)
			}
			if err := validateRegions(step.ExcludeRegions); err != nil {
				return at(err)
			}
		case "decorate":
			if step.Fingerprint != "" && !knownFingerprints[step.Fingerprint] {
				return at(fmt.Errorf("unknown uTLS fingerprint %q (supported: chrome, firefox, safari, edge, ios, android, random)", step.Fingerprint))
			}
			// A detour names an outbound the client config must define; an
			// arbitrary string here renders a sing-box config that refuses to
			// load. Restrict to tag-shaped identifiers so typos surface now.
			if step.Detour != "" && !detourTagRe.MatchString(step.Detour) {
				return at(fmt.Errorf("detour %q must be a valid outbound tag (letters, digits, _-. )", step.Detour))
			}
		case "sort":
			switch step.By {
			case "", "tag", "protocol", "regex":
			default:
				return at(fmt.Errorf("unknown sort key %q (supported: tag, protocol, regex)", step.By))
			}
			if step.By == "regex" {
				if err := validateSortPatterns(step.SortPatterns); err != nil {
					return at(err)
				}
			}
			switch step.Order {
			case "", "asc", "desc":
			default:
				return at(fmt.Errorf("unknown sort order %q (supported: asc, desc)", step.Order))
			}
		case "flag":
			switch step.FlagMode {
			case "", "add", "remove", "normalize":
			default:
				return at(fmt.Errorf("unknown flag mode %q (supported: add, remove, normalize)", step.FlagMode))
			}
		}
	}
	return nil
}

func compileIfSet(pattern string) error {
	if pattern == "" {
		return nil
	}
	_, err := regexp.Compile(pattern)
	return err
}

// knownFingerprints mirrors the uTLS presets sing-box accepts and the console
// offers; "random" is sing-box's randomized ClientHello.
var knownFingerprints = map[string]bool{
	"chrome": true, "firefox": true, "safari": true, "edge": true,
	"ios": true, "android": true, "random": true,
}

var detourTagRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// validateTypes rejects a protocol allow-list that matches nothing. Unknown
// entries alone are tolerated (Filter drops them), but a list where every
// entry is unrecognizable would fail open and deliver every node.
func validateTypes(types []string) error {
	if len(types) == 0 {
		return nil
	}
	for _, t := range types {
		if _, ok := normalizeProtocol(t); ok {
			return nil
		}
	}
	return fmt.Errorf("no recognizable protocol in %v (accepted names: ss, vmess, vless, trojan, hysteria2, wireguard, ...)", types)
}

func validateRegions(codes []string) error {
	for _, raw := range codes {
		if _, ok := NormalizeISO2(raw); !ok {
			return fmt.Errorf("invalid ISO2 region code %q (expected two letters such as HK, JP, SG, US)", raw)
		}
	}
	return nil
}

func validateSortPatterns(patterns []string) error {
	if len(patterns) == 0 {
		return fmt.Errorf("regex sort requires at least one pattern")
	}
	for i, raw := range patterns {
		p := strings.TrimSpace(raw)
		if p == "" {
			return fmt.Errorf("sort pattern %d must not be empty", i+1)
		}
		if _, err := regexp.Compile(p); err != nil {
			return fmt.Errorf("invalid sort pattern %d (%q): %w", i+1, p, err)
		}
	}
	return nil
}

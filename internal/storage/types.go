package storage

import (
	"errors"
	"fmt"
	"regexp"
)

type PipelineStep struct {
	Type             string   `json:"type"` // rename, filter, deduplicate, decorate, sort, flag
	Pattern          string   `json:"pattern,omitempty"`
	Repl             string   `json:"repl,omitempty"`
	Include          string   `json:"include,omitempty"`
	Exclude          string   `json:"exclude,omitempty"`
	Types            []string `json:"types,omitempty"`             // filter: protocol allow-list
	Regions          []string `json:"regions,omitempty"`           // filter: ISO2 region allow-list
	ExcludeRegions   []string `json:"exclude_regions,omitempty"`   // filter: ISO2 region deny-list
	Fingerprint      string   `json:"fingerprint,omitempty"`       // decorate
	Detour           string   `json:"detour,omitempty"`            // decorate
	Insecure         *bool    `json:"insecure,omitempty"`          // decorate
	UDP              *bool    `json:"udp,omitempty"`               // decorate
	By               string   `json:"by,omitempty"`                // sort: tag | protocol | regex
	Order            string   `json:"order,omitempty"`             // sort: asc | desc
	SortPatterns     []string `json:"sort_patterns,omitempty"`     // sort(regex): priority regex list
	FlagMode         string   `json:"flag_mode,omitempty"`         // flag: add | remove | normalize
	RenameDuplicates bool     `json:"rename_duplicates,omitempty"` // deduplicate: suffix colliding tags
}

// SubKeyRef attaches a global delivery key to a subscription. The blacklist of
// withheld node identities belongs to the (subscription, key) pair, not to the
// key: identities are content hashes of this subscription's node set, so the
// same key attached elsewhere carries no blacklist there.
type SubKeyRef struct {
	ID       string   `json:"id"`
	Disabled []string `json:"disabled,omitempty"`
}

// DeliveryKey is a first-class credential shared by any number of
// subscriptions. One person or device gets one key; every subscription that
// attaches it serves that link, so rotation and revocation happen in one place.
type DeliveryKey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Token     string `json:"token"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type Subscription struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Token mirrors the first attached key's token, kept in sync by the store.
	// Delivery authenticates against every attached key, not just this one.
	Token           string         `json:"token"`
	Keys            []SubKeyRef    `json:"keys,omitempty"`
	Sources         []string       `json:"sources"`                    // URLs or local nodes
	DisabledSources []string       `json:"disabled_sources,omitempty"` // exact entries paused without removal
	StrictSources   bool           `json:"strict_sources,omitempty"`   // fail if any enabled source errors
	UserAgent       string         `json:"user_agent,omitempty"`
	Pipeline        []PipelineStep `json:"pipeline"`
	Enabled         bool           `json:"enabled"`
	CreatedAt       int64          `json:"created_at"`
	UpdatedAt       int64          `json:"updated_at"`
}

// ValidateID keeps an id usable in a URL path segment and inside the data file.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ValidateID(id string) error {
	if id == "" {
		return errors.New("subscription id is required")
	}
	if !idPattern.MatchString(id) {
		return fmt.Errorf("subscription id %q must match [A-Za-z0-9_-]{1,64}", id)
	}
	return nil
}

// ActiveSources returns the enabled source entries of sub in declared order,
// skipping anything listed in sub.DisabledSources.
func ActiveSources(sub *Subscription) []string {
	if sub == nil || len(sub.Sources) == 0 {
		return nil
	}
	if len(sub.DisabledSources) == 0 {
		return append([]string(nil), sub.Sources...)
	}
	disabled := make(map[string]bool, len(sub.DisabledSources))
	for _, s := range sub.DisabledSources {
		disabled[s] = true
	}
	out := make([]string, 0, len(sub.Sources))
	for _, s := range sub.Sources {
		if !disabled[s] {
			out = append(out, s)
		}
	}
	return out
}

// PruneDisabledSources filters disabled entries so removed source lines never
// remain orphaned inside subscriptions.json.
func PruneDisabledSources(sources, disabled []string) []string {
	if len(sources) == 0 || len(disabled) == 0 {
		return nil
	}
	present := make(map[string]bool, len(sources))
	for _, s := range sources {
		present[s] = true
	}
	seen := make(map[string]bool, len(disabled))
	var out []string
	for _, d := range disabled {
		if present[d] && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func cloneSubscription(sub *Subscription) *Subscription {
	if sub == nil {
		return nil
	}
	cpy := *sub
	if len(sub.Keys) > 0 {
		cpy.Keys = make([]SubKeyRef, len(sub.Keys))
		for i, k := range sub.Keys {
			cpy.Keys[i] = SubKeyRef{
				ID:       k.ID,
				Disabled: append([]string(nil), k.Disabled...),
			}
		}
	}
	if len(sub.Sources) > 0 {
		cpy.Sources = append([]string(nil), sub.Sources...)
	}
	if len(sub.DisabledSources) > 0 {
		cpy.DisabledSources = append([]string(nil), sub.DisabledSources...)
	}
	if len(sub.Pipeline) > 0 {
		cpy.Pipeline = make([]PipelineStep, len(sub.Pipeline))
		for i, step := range sub.Pipeline {
			s := step
			if len(step.Types) > 0 {
				s.Types = append([]string(nil), step.Types...)
			}
			if len(step.Regions) > 0 {
				s.Regions = append([]string(nil), step.Regions...)
			}
			if len(step.ExcludeRegions) > 0 {
				s.ExcludeRegions = append([]string(nil), step.ExcludeRegions...)
			}
			if len(step.SortPatterns) > 0 {
				s.SortPatterns = append([]string(nil), step.SortPatterns...)
			}
			if step.Insecure != nil {
				b := *step.Insecure
				s.Insecure = &b
			}
			if step.UDP != nil {
				u := *step.UDP
				s.UDP = &u
			}
			cpy.Pipeline[i] = s
		}
	}
	return &cpy
}

func cloneKey(k *DeliveryKey) *DeliveryKey {
	if k == nil {
		return nil
	}
	cpy := *k
	return &cpy
}

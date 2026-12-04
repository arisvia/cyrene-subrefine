package storage

import (
	"errors"
	"fmt"
	"time"
)

// RestoreReport summarizes what a backup restore wrote or preserved.
type RestoreReport struct {
	Keys          int `json:"keys"`
	Subscriptions int `json:"subscriptions"`
	PreservedKeys int `json:"preserved_keys"`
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

// ExportSnapshot returns sorted deep clones of all delivery keys and
// subscriptions currently held by Store.
func (s *Store) ExportSnapshot() ([]*DeliveryKey, []*Subscription) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rawKeys := s.listKeysLocked()
	keys := make([]*DeliveryKey, len(rawKeys))
	for i, k := range rawKeys {
		keys[i] = cloneKey(k)
	}
	rawSubs := s.listLocked()
	subs := make([]*Subscription, len(rawSubs))
	for i, sub := range rawSubs {
		subs[i] = cloneSubscription(sub)
	}
	return keys, subs
}

// RestoreSnapshot applies an imported key + subscription bundle using either
// "merge" (keep untouched items, upsert incoming ones, preserve live tokens when
// importing redacted keys) or "replace" (overwrite the full dataset). Failure
// rolls back in-memory maps cleanly without leaving partial state.
func (s *Store) RestoreSnapshot(keys []*DeliveryKey, subs []*Subscription, mode string) (RestoreReport, error) {
	var report RestoreReport
	if mode != "merge" && mode != "replace" {
		return report, fmt.Errorf("invalid restore mode %q (expected merge or replace)", mode)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	nextKeys := make(map[string]*DeliveryKey, len(s.keys)+len(keys))
	nextSubs := make(map[string]*Subscription, len(s.subs)+len(subs))
	if mode == "merge" {
		for id, k := range s.keys {
			nextKeys[id] = cloneKey(k)
		}
		for id, sub := range s.subs {
			nextSubs[id] = cloneSubscription(sub)
		}
	}

	now := time.Now().Unix()
	for _, rawKey := range keys {
		if rawKey == nil {
			continue
		}
		k := cloneKey(rawKey)
		if k.ID == "" {
			id, err := generateKeyID()
			if err != nil {
				return report, err
			}
			k.ID = id
		}
		if !idPattern.MatchString(k.ID) {
			return report, fmt.Errorf("delivery key id %q must match [A-Za-z0-9_-]{1,64}", k.ID)
		}
		if k.Name == "" {
			k.Name = "Key"
		}
		if k.Token == "" {
			if existing := s.keys[k.ID]; mode == "merge" && existing != nil && existing.Token != "" {
				k.Token = existing.Token
				report.PreservedKeys++
			} else {
				t, err := generateToken()
				if err != nil {
					return report, err
				}
				k.Token = t
			}
		}
		if other := keyByTokenFrom(nextKeys, k.Token); other != nil && other.ID != k.ID {
			return report, ErrTokenTaken
		}
		if k.CreatedAt == 0 {
			if old, ok := nextKeys[k.ID]; ok && old.CreatedAt != 0 {
				k.CreatedAt = old.CreatedAt
			} else {
				k.CreatedAt = now
			}
		}
		k.UpdatedAt = now
		nextKeys[k.ID] = k
		report.Keys++
	}

	for _, rawSub := range subs {
		if rawSub == nil {
			continue
		}
		sub := cloneSubscription(rawSub)
		if err := ValidateID(sub.ID); err != nil {
			return report, err
		}
		for _, r := range sub.Keys {
			if r.ID == "" {
				return report, errors.New("delivery key reference requires an id")
			}
			if nextKeys[r.ID] == nil {
				return report, fmt.Errorf("%w %q", ErrUnknownKey, r.ID)
			}
		}
		sub.DisabledSources = PruneDisabledSources(sub.Sources, sub.DisabledSources)
		if sub.CreatedAt == 0 {
			if old, ok := nextSubs[sub.ID]; ok && old.CreatedAt != 0 {
				sub.CreatedAt = old.CreatedAt
			} else {
				sub.CreatedAt = now
			}
		}
		sub.UpdatedAt = now
		if _, err := ensureRefsWith(nextKeys, sub); err != nil {
			return report, err
		}
		nextSubs[sub.ID] = sub
		report.Subscriptions++
	}

	prevKeys, prevSubs := s.keys, s.subs
	s.keys, s.subs = nextKeys, nextSubs
	if err := s.saveKeys(); err != nil {
		s.keys, s.subs = prevKeys, prevSubs
		return report, err
	}
	if err := s.save(); err != nil {
		s.keys, s.subs = prevKeys, prevSubs
		_ = s.saveKeys()
		return report, err
	}
	return report, nil
}

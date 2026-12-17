package storage

import (
	"fmt"
	"time"
)

// RestoreReport summarizes what a backup restore wrote or preserved.
type RestoreReport struct {
	Keys          int `json:"keys"`
	Subscriptions int `json:"subscriptions"`
	PreservedKeys int `json:"preserved_keys"`
}

// ExportSnapshot returns sorted deep clones of all delivery keys and
// subscriptions currently held by Store.
func (s *Store) ExportSnapshot() ([]*DeliveryKey, []*Subscription) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rawKeys := sortedKeysLocked(s.keys)
	keys := make([]*DeliveryKey, len(rawKeys))
	for i, k := range rawKeys {
		keys[i] = cloneKey(k)
	}
	rawSubs := sortedSubsLocked(s.subs)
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
	var preserveFrom map[string]*DeliveryKey
	if mode == "merge" {
		for id, k := range s.keys {
			nextKeys[id] = cloneKey(k)
		}
		for id, sub := range s.subs {
			nextSubs[id] = cloneSubscription(sub)
		}
		preserveFrom = s.keys
	}

	now := time.Now().Unix()
	for _, rawKey := range keys {
		if rawKey == nil {
			continue
		}
		k := cloneKey(rawKey)
		preserved, err := normalizeKey(nextKeys, preserveFrom, k, now)
		if err != nil {
			return report, err
		}
		if preserved {
			report.PreservedKeys++
		}
		nextKeys[k.ID] = k
		report.Keys++
	}

	for _, rawSub := range subs {
		if rawSub == nil {
			continue
		}
		sub := cloneSubscription(rawSub)
		if _, err := prepareSubscription(nextKeys, nextSubs, sub, now); err != nil {
			return report, err
		}
		nextSubs[sub.ID] = sub
		report.Subscriptions++
	}

	// Keep mirrored primary tokens in sync for untouched subscriptions when
	// merge mode rotates an existing key's token.
	for _, sub := range nextSubs {
		if len(sub.Keys) > 0 {
			if k := nextKeys[sub.Keys[0].ID]; k != nil {
				sub.Token = k.Token
			}
		}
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

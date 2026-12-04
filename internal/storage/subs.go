package storage

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"sort"
	"time"
)

func (s *Store) Get(id string) (*Subscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sub, ok := s.subs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSubscription(sub), nil
}

func (s *Store) List() []*Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw := sortedSubsLocked(s.subs)
	out := make([]*Subscription, len(raw))
	for i, sub := range raw {
		out[i] = cloneSubscription(sub)
	}
	return out
}

func sortedSubsLocked(m map[string]*Subscription) []*Subscription {
	list := make([]*Subscription, 0, len(m))
	for _, sub := range m {
		list = append(list, sub)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list
}

// prepareSubscription validates IDs, key references, source pruning, and
// timestamps against targetKeys/targetSubs without mutating existing store state.
func prepareSubscription(targetKeys map[string]*DeliveryKey, targetSubs map[string]*Subscription, sub *Subscription, now int64) (bool, error) {
	if err := ValidateID(sub.ID); err != nil {
		return false, err
	}
	for _, r := range sub.Keys {
		if r.ID == "" {
			return false, errors.New("delivery key reference requires an id")
		}
		if targetKeys[r.ID] == nil {
			return false, fmt.Errorf("%w %q", ErrUnknownKey, r.ID)
		}
	}
	if sub.CreatedAt == 0 {
		if old, ok := targetSubs[sub.ID]; ok && old.CreatedAt != 0 {
			sub.CreatedAt = old.CreatedAt
		} else {
			sub.CreatedAt = now
		}
	}
	sub.UpdatedAt = now
	sub.DisabledSources = PruneDisabledSources(sub.Sources, sub.DisabledSources)
	return ensureRefsWith(targetKeys, sub)
}

// Save stores a subscription with rollback if disk persistence fails.
func (s *Store) Save(sub *Subscription) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Snapshot keys map keys/values lightly in case ensureRefsWith inserts a default key.
	prevSub := s.subs[sub.ID]
	prevKeys := make(map[string]*DeliveryKey, len(s.keys))
	for id, k := range s.keys {
		prevKeys[id] = k
	}

	created, err := prepareSubscription(s.keys, s.subs, sub, time.Now().Unix())
	if err != nil {
		s.keys = prevKeys
		return err
	}
	s.subs[sub.ID] = cloneSubscription(sub)
	if err := s.save(); err != nil {
		if prevSub == nil {
			delete(s.subs, sub.ID)
		} else {
			s.subs[sub.ID] = prevSub
		}
		s.keys = prevKeys
		return err
	}
	if created {
		if err := s.saveKeys(); err != nil {
			if prevSub == nil {
				delete(s.subs, sub.ID)
			} else {
				s.subs[sub.ID] = prevSub
			}
			s.keys = prevKeys
			_ = s.save()
			return err
		}
	}
	return nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev, ok := s.subs[id]
	if !ok {
		return ErrNotFound
	}
	delete(s.subs, id)
	if err := s.save(); err != nil {
		s.subs[id] = prev
		return err
	}
	return nil
}

// Authenticate resolves a delivery token against the global key pool in
// constant time and verifies the subscription attaches it.
func (s *Store) Authenticate(subID, token string) (*Subscription, *DeliveryKey, *SubKeyRef, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sub, ok := s.subs[subID]
	if !ok {
		return nil, nil, nil, ErrNotFound
	}
	if token == "" {
		return nil, nil, nil, ErrUnauthorized
	}
	var match *DeliveryKey
	for _, k := range s.keys {
		if subtle.ConstantTimeCompare([]byte(token), []byte(k.Token)) == 1 {
			match = k
		}
	}
	if match == nil {
		return nil, nil, nil, ErrUnauthorized
	}
	for i := range sub.Keys {
		if sub.Keys[i].ID == match.ID {
			subCopy := cloneSubscription(sub)
			return subCopy, cloneKey(match), &subCopy.Keys[i], nil
		}
	}
	return nil, nil, nil, ErrUnauthorized
}

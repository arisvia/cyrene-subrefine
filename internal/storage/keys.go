package storage

import (
	"fmt"
	"sort"
	"time"
)

func (s *Store) ListKeys() []*DeliveryKey {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw := sortedKeysLocked(s.keys)
	out := make([]*DeliveryKey, len(raw))
	for i, k := range raw {
		out[i] = cloneKey(k)
	}
	return out
}

func sortedKeysLocked(m map[string]*DeliveryKey) []*DeliveryKey {
	list := make([]*DeliveryKey, 0, len(m))
	for _, k := range m {
		list = append(list, k)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list
}

func (s *Store) GetKey(id string) (*DeliveryKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	k, ok := s.keys[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneKey(k), nil
}

// KeyUsage lists sorted subscription ids attaching this key; never nil.
func (s *Store) KeyUsage(id string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	used := []string{}
	for sid, sub := range s.subs {
		for _, r := range sub.Keys {
			if r.ID == id {
				used = append(used, sid)
				break
			}
		}
	}
	sort.Strings(used)
	return used
}

// normalizeKey validates/fills defaults on k against targetKeys (optionally
// preserving live tokens from preserveFrom when importing redacted keys).
func normalizeKey(targetKeys, preserveFrom map[string]*DeliveryKey, k *DeliveryKey, now int64) (preserved bool, err error) {
	if k.ID == "" {
		id, err := generateKeyID()
		if err != nil {
			return false, err
		}
		k.ID = id
	}
	if !idPattern.MatchString(k.ID) {
		return false, fmt.Errorf("delivery key id %q must match [A-Za-z0-9_-]{1,64}", k.ID)
	}
	if k.Name == "" {
		k.Name = "Key"
	}
	if k.Token == "" {
		if preserveFrom != nil {
			if existing := preserveFrom[k.ID]; existing != nil && existing.Token != "" {
				k.Token = existing.Token
				preserved = true
			}
		}
		if k.Token == "" {
			t, err := generateToken()
			if err != nil {
				return false, err
			}
			k.Token = t
		}
	}
	if other := keyByTokenFrom(targetKeys, k.Token); other != nil && other.ID != k.ID {
		return false, ErrTokenTaken
	}
	if k.CreatedAt == 0 {
		if old, ok := targetKeys[k.ID]; ok && old.CreatedAt != 0 {
			k.CreatedAt = old.CreatedAt
		} else {
			k.CreatedAt = now
		}
	}
	k.UpdatedAt = now
	return preserved, nil
}

// SaveKey upserts a global key with rollback if disk persistence fails.
func (s *Store) SaveKey(k *DeliveryKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().Unix()
	if old, ok := s.keys[k.ID]; ok {
		k.CreatedAt = old.CreatedAt
	}
	prevKey := s.keys[k.ID]
	rotated := prevKey != nil && k.Token != "" && prevKey.Token != k.Token
	if _, err := normalizeKey(s.keys, nil, k, now); err != nil {
		return err
	}
	if prevKey != nil {
		rotated = prevKey.Token != k.Token
	}

	s.keys[k.ID] = cloneKey(k)
	if err := s.saveKeys(); err != nil {
		if prevKey == nil {
			delete(s.keys, k.ID)
		} else {
			s.keys[k.ID] = prevKey
		}
		return err
	}

	if rotated {
		prevTokens := make(map[string]string)
		for id, sub := range s.subs {
			if len(sub.Keys) > 0 && sub.Keys[0].ID == k.ID {
				prevTokens[id] = sub.Token
				sub.Token = k.Token
			}
		}
		if len(prevTokens) > 0 {
			if err := s.save(); err != nil {
				for id, tok := range prevTokens {
					s.subs[id].Token = tok
				}
				if prevKey == nil {
					delete(s.keys, k.ID)
				} else {
					s.keys[k.ID] = prevKey
				}
				_ = s.saveKeys()
				return err
			}
		}
	}
	return nil
}

// DeleteKey removes a global key (forcing cascade detach when cascade is true)
// with rollback if disk persistence fails.
func (s *Store) DeleteKey(id string, cascade bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.keys[id] == nil {
		return ErrNotFound
	}
	var affected []*Subscription
	for _, sub := range s.subs {
		for _, r := range sub.Keys {
			if r.ID == id {
				affected = append(affected, sub)
				break
			}
		}
	}
	if len(affected) > 0 && !cascade {
		return ErrInUse
	}

	prevKeys := make(map[string]*DeliveryKey, len(s.keys))
	for kid, k := range s.keys {
		prevKeys[kid] = cloneKey(k)
	}
	prevSubs := make(map[string]*Subscription, len(affected))
	for _, sub := range affected {
		prevSubs[sub.ID] = cloneSubscription(sub)
	}

	delete(s.keys, id)
	for _, sub := range affected {
		refs := make([]SubKeyRef, 0, len(sub.Keys))
		for _, r := range sub.Keys {
			if r.ID != id {
				refs = append(refs, r)
			}
		}
		sub.Keys = refs
		if len(refs) == 0 {
			sub.Token = ""
		}
		if _, err := ensureRefsWith(s.keys, sub); err != nil {
			s.keys = prevKeys
			for sid, ps := range prevSubs {
				s.subs[sid] = ps
			}
			return err
		}
	}

	if err := s.save(); err != nil {
		s.keys = prevKeys
		for sid, ps := range prevSubs {
			s.subs[sid] = ps
		}
		return err
	}
	if err := s.saveKeys(); err != nil {
		s.keys = prevKeys
		for sid, ps := range prevSubs {
			s.subs[sid] = ps
		}
		_ = s.save()
		return err
	}
	return nil
}

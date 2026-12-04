package storage

import (
	"encoding/json"
	"errors"
	"os"
	"time"
)

// legacyKey is the pre-global wire shape: keys embedded in the subscription
// with their token inline. A non-empty Token on load means "promote me".
type legacyKey struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Token string `json:"token"`
}

// load reads keys first (subscriptions reference them), then subscriptions,
// promoting any legacy embedded keys into the global pool and healing
// dangling references. If anything changed on disk shape, both files are
// rewritten so migration runs once.
func (s *Store) load() error {
	healed, err := s.loadKeys()
	if err != nil {
		return err
	}
	changed := healed

	data, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}
	if len(data) > 0 {
		var list []*Subscription
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		var wire []struct {
			Keys []legacyKey `json:"keys"`
		}
		_ = json.Unmarshal(data, &wire)

		for i, sub := range list {
			if i < len(wire) && s.promoteLegacy(sub, wire[i].Keys) {
				changed = true
			}
			created, err := ensureRefsWith(s.keys, sub)
			if err != nil {
				return err
			}
			if created {
				changed = true
			}
			s.subs[sub.ID] = sub
		}
	}

	if changed {
		if err := s.save(); err != nil {
			return err
		}
		return s.saveKeys()
	}
	return nil
}

// loadKeys reads keys.json when present. Duplicate tokens (possible only via
// hand-edited data) are healed by regenerating the later key's token.
func (s *Store) loadKeys() (bool, error) {
	data, err := os.ReadFile(s.keysPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if len(data) == 0 {
		return false, nil
	}
	var list []*DeliveryKey
	if err := json.Unmarshal(data, &list); err != nil {
		return false, err
	}
	changed := false
	seen := make(map[string]bool, len(list))
	for _, k := range list {
		if k.ID == "" {
			id, err := generateKeyID()
			if err != nil {
				return false, err
			}
			k.ID = id
			changed = true
		}
		if k.Token == "" || seen[k.Token] {
			t, err := generateToken()
			if err != nil {
				return false, err
			}
			k.Token = t
			changed = true
		}
		seen[k.Token] = true
		if k.Name == "" {
			k.Name = "Key"
			changed = true
		}
		s.keys[k.ID] = k
	}
	return changed, nil
}

func (s *Store) promoteLegacy(sub *Subscription, legacy []legacyKey) bool {
	changed := false
	for i := range sub.Keys {
		if i >= len(legacy) || legacy[i].Token == "" {
			continue
		}
		if existing := keyByTokenFrom(s.keys, legacy[i].Token); existing != nil {
			sub.Keys[i].ID = existing.ID
			changed = true
			continue
		}
		id := sub.Keys[i].ID
		if id == "" || s.keys[id] != nil {
			fresh, err := generateKeyID()
			if err != nil {
				fresh = "k" + sub.ID
			}
			id = fresh
		}
		name := legacy[i].Name
		if name == "" {
			name = "Key"
		}
		now := time.Now().Unix()
		s.keys[id] = &DeliveryKey{ID: id, Name: name, Token: legacy[i].Token, CreatedAt: now, UpdatedAt: now}
		sub.Keys[i].ID = id
		changed = true
	}
	return changed
}

// ensureRefsWith sanitizes a subscription's key references against keys,
// issuing a default key when refs is empty and syncing sub.Token from Keys[0].
func ensureRefsWith(keys map[string]*DeliveryKey, sub *Subscription) (bool, error) {
	seen := make(map[string]bool, len(sub.Keys))
	refs := make([]SubKeyRef, 0, len(sub.Keys))
	for _, r := range sub.Keys {
		if r.ID == "" || keys[r.ID] == nil || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		refs = append(refs, r)
	}
	sub.Keys = refs

	created := false
	if len(sub.Keys) == 0 {
		token := sub.Token
		if token == "" {
			t, err := generateToken()
			if err != nil {
				return false, err
			}
			token = t
		}
		if dup := keyByTokenFrom(keys, token); dup != nil {
			sub.Keys = []SubKeyRef{{ID: dup.ID}}
		} else {
			id, err := generateKeyID()
			if err != nil {
				return false, err
			}
			now := time.Now().Unix()
			keys[id] = &DeliveryKey{ID: id, Name: "Default", Token: token, CreatedAt: now, UpdatedAt: now}
			sub.Keys = []SubKeyRef{{ID: id}}
			created = true
		}
	}
	sub.Token = keys[sub.Keys[0].ID].Token
	return created, nil
}

func keyByTokenFrom(keys map[string]*DeliveryKey, token string) *DeliveryKey {
	if token == "" {
		return nil
	}
	for _, k := range keys {
		if k.Token == token {
			return k
		}
	}
	return nil
}

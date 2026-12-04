package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// adminCredential is the persisted admin password hash. It lives in its own
// file (admin.json) rather than subscriptions.json so a credential rotation
// never rewrites delivery data, and delivery data saves never touch the
// credential.
type adminCredential struct {
	PasswordHash string `json:"password_hash"`
	UpdatedAt    int64  `json:"updated_at"`
}

// adminPath derives the credential file location from the subscriptions file
// so both always live in the same data directory.
func (s *Store) adminPath() string {
	return filepath.Join(filepath.Dir(s.filePath), "admin.json")
}

// GetAdminHash returns the stored argon2id password hash, or "" when no
// credential has been initialized yet (fresh install).
func (s *Store) GetAdminHash() (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := os.ReadFile(s.adminPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read admin credential: %w", err)
	}
	var cred adminCredential
	if err := json.Unmarshal(data, &cred); err != nil {
		return "", fmt.Errorf("parse admin credential: %w", err)
	}
	return cred.PasswordHash, nil
}

// SetAdminHash persists a new password hash atomically with owner-only
// permissions: a half-written credential would lock the operator out after a
// crash, and a readable one leaks an offline cracking target.
func (s *Store) SetAdminHash(hash string) error {
	if hash == "" {
		return errors.New("refusing to persist an empty admin password hash")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(adminCredential{
		PasswordHash: hash,
		UpdatedAt:    time.Now().Unix(),
	}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.adminPath(), data)
}

package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrNotFound     = errors.New("subscription not found")
	ErrUnauthorized = errors.New("unauthorized delivery token")
	// ErrTokenTaken rejects a second key carrying a token that already
	// authenticates: one token must map to exactly one identity.
	ErrTokenTaken = errors.New("delivery token already in use")
	// ErrInUse blocks deleting a key that subscriptions still attach; the
	// caller decides whether to force a cascade detach.
	ErrInUse      = errors.New("delivery key is attached to subscriptions")
	ErrUnknownKey = errors.New("unknown delivery key")
)

type Store struct {
	mu       sync.RWMutex
	filePath string
	keysPath string
	subs     map[string]*Subscription
	keys     map[string]*DeliveryKey
}

func New(dataDir string) (*Store, error) {
	// 0700: the directory holds delivery tokens and upstream credentials.
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir failed: %w", err)
	}

	store := &Store{
		filePath: filepath.Join(dataDir, "subscriptions.json"),
		keysPath: filepath.Join(dataDir, "keys.json"),
		subs:     make(map[string]*Subscription),
		keys:     make(map[string]*DeliveryKey),
	}

	if err := store.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load storage failed: %w", err)
	}

	return store, nil
}

func generateToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func generateKeyID() (string, error) {
	t, err := generateToken()
	if err != nil {
		return "", err
	}
	return "k" + t[:8], nil
}

func (s *Store) save() error {
	list := sortedSubsLocked(s.subs)
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.filePath, data)
}

func (s *Store) saveKeys() error {
	list := sortedKeysLocked(s.keys)
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.keysPath, data)
}

// atomicWrite persists data owner-only (0600) using unlink+O_EXCL+Sync+Rename so
// secrets never share loose pre-existing permissions or half-written files.
func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

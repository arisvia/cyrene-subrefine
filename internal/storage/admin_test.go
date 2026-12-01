package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminHashRoundtrip(t *testing.T) {
	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Fresh install: no credential yet, and that is not an error.
	hash, err := store.GetAdminHash()
	if err != nil || hash != "" {
		t.Fatalf("fresh GetAdminHash = %q, %v; want empty, nil", hash, err)
	}

	if err := store.SetAdminHash("$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA"); err != nil {
		t.Fatalf("SetAdminHash: %v", err)
	}
	hash, err = store.GetAdminHash()
	if err != nil || hash != "$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA" {
		t.Fatalf("GetAdminHash = %q, %v; want the stored hash", hash, err)
	}

	// On-disk shape is the contract with operators inspecting the data dir.
	data, err := os.ReadFile(filepath.Join(dir, "admin.json"))
	if err != nil {
		t.Fatalf("admin.json not written: %v", err)
	}
	var cred struct {
		PasswordHash string `json:"password_hash"`
		UpdatedAt    int64  `json:"updated_at"`
	}
	if err := json.Unmarshal(data, &cred); err != nil {
		t.Fatalf("admin.json is not valid JSON: %v", err)
	}
	if cred.PasswordHash == "" || cred.UpdatedAt <= 0 {
		t.Fatalf("credential fields wrong: %+v", cred)
	}
	if st, _ := os.Stat(filepath.Join(dir, "admin.json")); st != nil && os.PathSeparator == '/' && st.Mode().Perm() != 0o600 {
		t.Fatalf("admin.json mode = %v, want 0600", st.Mode().Perm())
	}
}

// A restart must find the credential: a new Store over the same directory
// reads back exactly what was persisted.
func TestAdminHashSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAdminHash("hash-one"); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := reopened.GetAdminHash()
	if err != nil || hash != "hash-one" {
		t.Fatalf("after reopen GetAdminHash = %q, %v", hash, err)
	}

	// Rotation replaces the hash in place.
	if err := reopened.SetAdminHash("hash-two"); err != nil {
		t.Fatal(err)
	}
	hash, _ = store.GetAdminHash()
	if hash != "hash-two" {
		t.Fatalf("rotation not visible to other Store handle: %q", hash)
	}
}

func TestSetAdminHashRefusesEmpty(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAdminHash(""); err == nil {
		t.Fatal("persisting an empty hash must fail: it would silently disable login")
	}
}

func TestGetAdminHashRejectsCorruptFile(t *testing.T) {
	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAdminHash(); err == nil {
		t.Fatal("corrupt admin.json must surface an error, not report a fresh install")
	}
}

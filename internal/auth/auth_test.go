package auth

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// initTestSecret installs a deterministic signing key for one test and
// restores the previous one afterwards, so tests never depend on each other's
// secret material.
func initTestSecret(t *testing.T) {
	t.Helper()
	if err := InitSecretFile(t.TempDir()); err != nil {
		t.Fatalf("InitSecretFile: %v", err)
	}
	t.Cleanup(func() {
		secretMu.Lock()
		secret = nil
		secretMu.Unlock()
	})
}

func TestHashPasswordRoundtrip(t *testing.T) {
	hash := HashPassword("correct horse battery staple")
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash format = %q, want argon2id encoded form", hash)
	}
	if !VerifyPassword("correct horse battery staple", hash) {
		t.Fatal("VerifyPassword rejected the password that produced the hash")
	}
	if VerifyPassword("wrong password", hash) {
		t.Fatal("VerifyPassword accepted a wrong password")
	}
	// Fresh salts: hashing the same password twice must not repeat the hash.
	if HashPassword("correct horse battery staple") == hash {
		t.Fatal("two hashes of one password are identical; salt is not random")
	}
}

func TestVerifyPasswordFailsClosedOnBadShapes(t *testing.T) {
	good := HashPassword("pw123456")
	for _, bad := range []string{
		"",
		"plaintext-token", // legacy static admin token shape
		"$argon2id$v=19$m=65536,t=3,p=2$not-base64$not-base64",
		"$argon2id$v=19$m=999999999,t=3,p=2$" + strings.Split(good, "$")[4] + "$" + strings.Split(good, "$")[5],
		"$argon2id$v=19$m=65536,t=99,p=2$" + strings.Split(good, "$")[4] + "$" + strings.Split(good, "$")[5],
	} {
		if VerifyPassword("pw123456", bad) {
			t.Fatalf("VerifyPassword accepted malformed/out-of-bounds hash %q", bad)
		}
	}
}

func TestSessionTokenRoundtrip(t *testing.T) {
	initTestSecret(t)
	hash := HashPassword("pw123456")
	token, err := CreateSessionToken(hash)
	if err != nil {
		t.Fatalf("CreateSessionToken: %v", err)
	}
	if !VerifySessionToken(token, hash) {
		t.Fatal("fresh session token rejected")
	}
	if _, err := CreateSessionToken(""); err == nil {
		t.Fatal("CreateSessionToken must refuse an uninitialized password")
	}
	if VerifySessionToken(token, "") {
		t.Fatal("session must not verify against an empty hash")
	}
}

// A password change revokes every outstanding session: the token is signed
// against the old hash and must fail against the new one.
func TestSessionBoundToPasswordHash(t *testing.T) {
	initTestSecret(t)
	oldHash := HashPassword("pw123456")
	newHash := HashPassword("pw654321")
	token, err := CreateSessionToken(oldHash)
	if err != nil {
		t.Fatal(err)
	}
	if VerifySessionToken(token, newHash) {
		t.Fatal("session survived a password change")
	}
}

func TestSessionRejectsTamperedToken(t *testing.T) {
	initTestSecret(t)
	hash := HashPassword("pw123456")
	token, err := CreateSessionToken(hash)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(token, ".", 2)

	for _, bad := range []string{
		"",
		"garbage",
		parts[0],                        // signature stripped
		parts[0] + "." + parts[1] + "x", // tampered signature
		parts[0] + "x." + parts[1],      // tampered payload
	} {
		if VerifySessionToken(bad, hash) {
			t.Fatalf("tampered token %q accepted", bad)
		}
	}

	// A well-formed payload with a flipped claim must fail the HMAC even
	// though it decodes cleanly.
	payload, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	claims["exp"] = time.Now().Add(48 * time.Hour).Unix()
	forged, _ := json.Marshal(claims)
	if VerifySessionToken(base64.RawURLEncoding.EncodeToString(forged)+"."+parts[1], hash) {
		t.Fatal("re-encoded claims with the old signature accepted")
	}
}

func TestSessionRejectsExpiredToken(t *testing.T) {
	initTestSecret(t)
	hash := HashPassword("pw123456")

	// Forge an expired-but-correctly-signed token by signing the same way
	// CreateSessionToken does; only the expiry differs.
	claims := sessionClaims{Authenticated: true, ExpiresAt: time.Now().Add(-time.Hour).Unix()}
	payload, _ := json.Marshal(claims)
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	token := encoded + "." + sign([]byte("session:"+hash+"\x00"+encoded))
	if VerifySessionToken(token, hash) {
		t.Fatal("expired session accepted")
	}
}

func TestInitSecretFilePersistsAndReuses(t *testing.T) {
	dir := t.TempDir()
	if err := InitSecretFile(dir); err != nil {
		t.Fatalf("first init: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "auth-secret"))
	if err != nil {
		t.Fatalf("secret not persisted: %v", err)
	}
	if len(strings.TrimSpace(string(data))) != 64 {
		t.Fatalf("secret = %q, want 32 random bytes as hex", data)
	}
	if st, err := os.Stat(filepath.Join(dir, "auth-secret")); err == nil && st.Mode().Perm() != 0o600 {
		// Windows does not model Unix permission bits; only assert where meaningful.
		if os.PathSeparator == '/' {
			t.Fatalf("auth-secret mode = %v, want 0600", st.Mode().Perm())
		}
	}
	first := string(data)

	// Re-init with cleared memory must reload the SAME secret from disk,
	// otherwise every restart would silently log out all operators.
	secretMu.Lock()
	secret = nil
	secretMu.Unlock()
	if err := InitSecretFile(dir); err != nil {
		t.Fatalf("re-init: %v", err)
	}
	secretMu.RLock()
	reloaded := string(secret)
	secretMu.RUnlock()
	if reloaded != strings.TrimSpace(first) {
		t.Fatal("re-init generated a new secret instead of loading the persisted one")
	}
	secretMu.Lock()
	secret = nil
	secretMu.Unlock()
}

func TestInitSecretFileRejectsShortSecret(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth-secret"), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	secretMu.Lock()
	secret = nil
	secretMu.Unlock()
	if err := InitSecretFile(dir); err == nil {
		t.Fatal("a truncated auth-secret must be refused, not silently used")
	}
}

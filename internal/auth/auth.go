// Package auth implements admin password hashing (argon2id) and HMAC-bound
// dashboard sessions, modeled on cyrene-gateway's auth package. Sessions are
// signed against the CURRENT password hash, so changing the password revokes
// every outstanding session without rotating the signing secret.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

// --- HMAC secret: load from <data>/auth-secret, or generate and persist ---

var (
	secretMu sync.RWMutex
	secret   []byte
)

// InitSecretFile loads the HMAC secret from <dir>/auth-secret, generating and
// persisting one (crypto/rand, 32 bytes hex, 0600) when absent. Called once at
// startup after the data directory is resolved; an already-initialized secret
// is kept so repeated calls are harmless.
func InitSecretFile(dir string) error {
	secretMu.Lock()
	defer secretMu.Unlock()
	if len(secret) >= 32 {
		return nil
	}
	path := filepath.Join(dir, "auth-secret")
	if data, err := os.ReadFile(path); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if len(trimmed) < 32 {
			return fmt.Errorf("auth-secret is too short: must be at least 32 bytes")
		}
		secret = []byte(trimmed)
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read auth-secret: %w", err)
	}
	b := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return fmt.Errorf("generate auth-secret: %w", err)
	}
	generated := hex.EncodeToString(b)
	installed, err := writeSecretFile(dir, generated)
	if err != nil {
		return err
	}
	// A concurrent instance may have won the exclusive create; adopt the
	// persisted winner so both processes sign with the same key.
	secret = []byte(installed)
	return nil
}

// writeSecretFile installs the secret with owner-only permissions and returns
// the content that actually persisted. The final path is created exclusively
// (O_CREATE|O_EXCL): two instances sharing a data dir must not both generate
// and last-writer-wins overwrite each other — the loser re-reads the winner.
// The exclusive create also means the file is complete before any reader can
// open it, so no half-written key is ever observable.
func writeSecretFile(dir, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create auth-secret directory: %w", err)
	}
	path := filepath.Join(dir, "auth-secret")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", fmt.Errorf("read concurrently created auth-secret: %w", readErr)
		}
		trimmed := strings.TrimSpace(string(data))
		if len(trimmed) < 32 {
			return "", fmt.Errorf("auth-secret is too short: must be at least 32 bytes")
		}
		return trimmed, nil
	}
	if err != nil {
		return "", fmt.Errorf("create auth-secret: %w", err)
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(path)
		return "", fmt.Errorf("write auth-secret: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return "", fmt.Errorf("sync auth-secret: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("close auth-secret: %w", err)
	}
	return content, nil
}

func sign(data []byte) string {
	secretMu.RLock()
	key := secret
	secretMu.RUnlock()
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func verify(data []byte, signature string) bool {
	return hmac.Equal([]byte(sign(data)), []byte(signature))
}

// ResetSecretForTesting clears the in-memory secret so the next InitSecretFile
// starts from scratch. Only tests in other packages need this; production
// initializes exactly once at startup.
func ResetSecretForTesting() {
	secretMu.Lock()
	secret = nil
	secretMu.Unlock()
}

// --- Dashboard session tokens ---

type sessionClaims struct {
	Authenticated bool  `json:"auth"`
	ExpiresAt     int64 `json:"exp"`
}

// CreateSessionToken binds a dashboard session to the current password hash.
// Password changes revoke sessions without rotating the signing secret.
func CreateSessionToken(passwordHash string) (string, error) {
	if passwordHash == "" {
		return "", fmt.Errorf("password not initialized")
	}
	claims := sessionClaims{
		Authenticated: true,
		ExpiresAt:     time.Now().Add(24 * time.Hour).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	sig := sign([]byte("session:" + passwordHash + "\x00" + encoded))
	return encoded + "." + sig, nil
}

// VerifySessionToken validates a session against the current password hash
// and expiry. A token signed for an older hash fails the HMAC check, which is
// exactly how a password change revokes it.
func VerifySessionToken(token, passwordHash string) bool {
	if passwordHash == "" {
		return false
	}
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return false
	}
	if !verify([]byte("session:"+passwordHash+"\x00"+parts[0]), parts[1]) {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var claims sessionClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return false
	}
	return claims.Authenticated && time.Now().Unix() < claims.ExpiresAt
}

// --- Password hashing (argon2id) ---

const (
	argonMemory      = 64 * 1024 // 64 MiB
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLen     = 16
	argonKeyLen      = 32
)

// argon2Gate serializes the memory-hard KDF work. Each argon2id op allocates
// 64 MiB regardless of input length, so without a cap N parallel login posts
// demand N×64 MiB and OOM a service with a 15 MB RSS budget before any
// failure accounting lands. One slot bounds the worst case to a single
// working set; excess callers queue on the channel (their HTTP read/write
// deadlines still apply) instead of multiplying memory.
var argon2Gate = make(chan struct{}, 1)

func argon2IDKey(ctx context.Context, password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) ([]byte, bool) {
	select {
	case argon2Gate <- struct{}{}:
		defer func() { <-argon2Gate }()
	case <-ctx.Done():
		return nil, false
	}
	return argon2.IDKey(password, salt, time, memory, threads, keyLen), true
}

// GenerateRandomPassword creates the initial admin password for a fresh
// install. Format: cs-admin-<16 random hex characters>.
func GenerateRandomPassword() string {
	b := make([]byte, 8)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(fmt.Errorf("generate initial admin password: %w", err))
	}
	return "cs-admin-" + hex.EncodeToString(b)
}

// HashPassword creates an argon2id hash in the standard encoded form
// ($argon2id$v=...$m=...,t=...,p=...$salt$hash, raw-std-base64).
func HashPassword(password string) string {
	salt := make([]byte, argonSaltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		panic(fmt.Errorf("generate password salt: %w", err))
	}
	hash, _ := argon2IDKey(context.Background(), []byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash))
}

// VerifyPassword checks a password against a stored argon2id hash. Only the
// argon2id form is accepted: the old static admin token was removed outright,
// so any other stored shape is a hand-edit and must fail closed.
func VerifyPassword(password, storedHash string) bool {
	return VerifyPasswordContext(context.Background(), password, storedHash)
}

// VerifyPasswordContext checks a password against a stored argon2id hash,
// aborting if ctx is canceled while waiting for the KDF slot.
func VerifyPasswordContext(ctx context.Context, password, storedHash string) bool {
	if !strings.HasPrefix(storedHash, "$argon2id$") {
		return false
	}
	return verifyArgon2id(ctx, password, storedHash)
}

func verifyArgon2id(ctx context.Context, password, storedHash string) bool {
	parts := strings.Split(storedHash, "$")
	if len(parts) < 6 {
		return false
	}
	var version int
	var memory uint32
	var iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false
	}
	// Never allocate directly from untrusted/restored hash parameters: a
	// hand-edited admin.json must not be able to OOM or hang the login path.
	if version != argon2.Version || memory < 8*1024 || memory > 256*1024 || iterations < 1 || iterations > 10 || parallelism < 1 || parallelism > 16 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(salt) < 16 || len(salt) > 64 || len(expectedHash) < 16 || len(expectedHash) > 64 {
		return false
	}
	calculatedHash, ok := argon2IDKey(ctx, []byte(password), salt, iterations, memory, parallelism, uint32(len(expectedHash)))
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare(expectedHash, calculatedHash) == 1
}

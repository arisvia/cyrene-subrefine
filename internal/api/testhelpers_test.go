package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/api"
	"github.com/arisvia/cyrene-subrefine/internal/auth"
	"github.com/arisvia/cyrene-subrefine/internal/config"
)

// testAdminPassword is the credential every api test logs in with; the hash
// is computed once per test binary because argon2id at 64MiB is deliberately
// expensive and server setups reuse it.
const testAdminPassword = "test-admin-password"

var testAdminHash = auth.HashPassword(testAdminPassword)

// newAdminCreds builds an in-memory credential store seeded with hash, keeping
// api tests independent of the on-disk storage implementation.
func newAdminCreds(hash string) *memAdminCreds {
	return &memAdminCreds{hash: hash}
}

type memAdminCreds struct {
	hash   string
	setErr error
}

func (m *memAdminCreds) GetAdminHash() (string, error) { return m.hash, nil }
func (m *memAdminCreds) SetAdminHash(hash string) error {
	if m.setErr != nil {
		return m.setErr
	}
	m.hash = hash
	return nil
}

// testServer wires a Server with a seeded admin credential and a fresh HMAC
// secret. The secret is process-global in internal/auth; tests run serially,
// and re-initializing per server keeps signatures independent across tests.
func testServer(t *testing.T, cfg *config.Config, sm api.SubManager, st api.SubStorage, tpl api.TemplateRegistry, creds api.AdminCredentials) http.Handler {
	t.Helper()
	// Re-init the process-global HMAC secret per server so a token minted
	// against one test's secret can never verify against another's.
	auth.ResetSecretForTesting()
	if err := auth.InitSecretFile(t.TempDir()); err != nil {
		t.Fatalf("init auth secret: %v", err)
	}
	if cfg == nil {
		cfg = &config.Config{Host: "127.0.0.1", Port: 3000}
	}
	return api.NewServer(cfg, sm, st, tpl, creds).Handler()
}

// login performs the real password login and returns the session cookie, so
// every authenticated test exercises the same path the console does.
func login(t *testing.T, h http.Handler, password string) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+password+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: status = %d (%s)", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cyrene_auth" && c.Value != "" {
			return c
		}
	}
	t.Fatal("login did not set the cyrene_auth cookie")
	return nil
}

// authed builds a request carrying the session cookie. Body-bearing requests
// declare application/json, matching what the console's api layer sends.
func authed(method, path, body string, cookie *http.Cookie) *http.Request {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(cookie)
	return req
}

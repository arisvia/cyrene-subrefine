package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/config"
)

func newAuthAPI(t *testing.T) (http.Handler, *memAdminCreds) {
	t.Helper()
	creds := newAdminCreds(testAdminHash)
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	return testServer(t, cfg, &mockSubManager{}, nil, nil, creds), creds
}

func postJSON(h http.Handler, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	var req *http.Request
	if cookie != nil {
		req = authed(http.MethodPost, path, body, cookie)
	} else {
		req = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLoginSetsSessionCookie(t *testing.T) {
	h, _ := newAuthAPI(t)
	rec := postJSON(h, "/api/auth/login", `{"password":"`+testAdminPassword+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["ok"] != true {
		t.Fatalf("login body = %s, want {\"ok\":true}", rec.Body.String())
	}
	c := rec.Result().Cookies()
	if len(c) != 1 || c[0].Name != "cyrene_auth" {
		t.Fatalf("cookies = %v, want one cyrene_auth", c)
	}
	sess := c[0]
	if !sess.HttpOnly || sess.Path != "/" || sess.MaxAge != 86400 || sess.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie attributes wrong: %+v", sess)
	}
	if sess.Secure {
		t.Fatal("plain HTTP login must not set Secure (would break local consoles)")
	}

	// The issued cookie must open the admin tier.
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, authed(http.MethodGet, "/api/admin/info", "", sess))
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin with fresh cookie: %d", adminRec.Code)
	}
}

func TestLoginSecureBehindHTTPSProxy(t *testing.T) {
	// X-Forwarded-Proto is only believed when the operator declared the
	// fronting proxy trustworthy; otherwise a client could flip cookie
	// security state on a plain-HTTP deployment.
	creds := newAdminCreds(testAdminHash)
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000, TrustProxy: true}
	h := testServer(t, cfg, &mockSubManager{}, nil, nil, creds)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+testAdminPassword+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cyrene_auth" && !c.Secure {
			t.Fatal("HTTPS-proxied login must mark the cookie Secure")
		}
	}

	// Untrusted proxy: the same header must NOT mark the cookie Secure.
	h2, _ := newAuthAPI(t)
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+testAdminPassword+`"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Forwarded-Proto", "https")
	rec2 := httptest.NewRecorder()
	h2.ServeHTTP(rec2, req2)
	for _, c := range rec2.Result().Cookies() {
		if c.Name == "cyrene_auth" && c.Secure {
			t.Fatal("untrusted X-Forwarded-Proto must not mark the cookie Secure")
		}
	}
}

func TestLoginRejectsWrongPasswordAndBadJSON(t *testing.T) {
	h, _ := newAuthAPI(t)

	rec := postJSON(h, "/api/auth/login", `{"password":"nope"}`, nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid password") {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body.String())
	}
	// An empty password answers identically: no probing oracle.
	rec = postJSON(h, "/api/auth/login", `{"password":""}`, nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid password") {
		t.Fatalf("empty password: %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(h, "/api/auth/login", `{not json`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON: %d %s", rec.Code, rec.Body.String())
	}
}

// A server whose credential vanished must fail closed, never admit everyone.
func TestLoginFailsClosedWithoutCredential(t *testing.T) {
	h, _ := newAuthAPI(t)
	creds := newAdminCreds("")
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	h = testServer(t, cfg, &mockSubManager{}, nil, nil, creds)
	rec := postJSON(h, "/api/auth/login", `{"password":"`+testAdminPassword+`"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no credential: %d, want 401", rec.Code)
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	h, _ := newAuthAPI(t)
	cookie := login(t, h, testAdminPassword)
	rec := postJSON(h, "/api/auth/logout", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout: %d", rec.Code)
	}
	var cleared bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cyrene_auth" && c.MaxAge < 0 && c.Value == "" {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("logout did not clear the cookie: %v", rec.Result().Cookies())
	}
}

func TestStatusReportsAuthentication(t *testing.T) {
	h, _ := newAuthAPI(t)

	probe := func(cookie *http.Cookie) bool {
		t.Helper()
		var req *http.Request
		if cookie != nil {
			req = authed(http.MethodGet, "/api/auth/status", "", cookie)
		} else {
			req = httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status: %d", rec.Code)
		}
		var body struct {
			Authenticated bool `json:"authenticated"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("status body: %v", err)
		}
		return body.Authenticated
	}

	if probe(nil) {
		t.Fatal("anonymous status must be unauthenticated")
	}
	cookie := login(t, h, testAdminPassword)
	if !probe(cookie) {
		t.Fatal("logged-in status must be authenticated")
	}
}

// The status probe neither consumes nor consults the failure budget: an
// anonymous page load must still get 200 while the address is locked out.
func TestStatusStaysAvailableWhileThrottled(t *testing.T) {
	h, _ := newAuthAPI(t)
	for range 20 {
		postJSON(h, "/api/auth/login", `{"password":"wrong"}`, nil)
	}
	if rec := postJSON(h, "/api/auth/login", `{"password":"`+testAdminPassword+`"}`, nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("login should be locked: %d", rec.Code)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status while throttled: %d, want 200", rec.Code)
	}
}

// A credential-store write failure surfaces as 500, not a silent success.
func TestPasswordChangeStoreFailureIs500(t *testing.T) {
	creds := newAdminCreds(testAdminHash)
	creds.setErr = errors.New("disk on fire")
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	h := testServer(t, cfg, &mockSubManager{}, nil, nil, creds)
	cookie := login(t, h, testAdminPassword)
	rec := postJSON(h, "/api/auth/password", `{"currentPassword":"`+testAdminPassword+`","password":"new-password"}`, cookie)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("store failure: %d, want 500", rec.Code)
	}
}

// The admin tier also accepts the session token as a Bearer credential for
// scripted callers; a static password is NOT a session and must be rejected.
func TestAdminAcceptsBearerSessionToken(t *testing.T) {
	h, _ := newAuthAPI(t)
	cookie := login(t, h, testAdminPassword)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/info", nil)
	req.Header.Set("Authorization", "Bearer "+cookie.Value)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer session: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/admin/info", nil)
	req.Header.Set("Authorization", "Bearer "+testAdminPassword)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("raw password as bearer: %d, want 401", rec.Code)
	}
}

func TestAdminInfoReportsName(t *testing.T) {
	h, _ := newAuthAPI(t)
	cookie := login(t, h, testAdminPassword)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authed(http.MethodGet, "/api/admin/info", "", cookie))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["name"] != "cyrene-subrefine" {
		t.Fatalf("info name = %v, want cyrene-subrefine", body["name"])
	}
}

func TestPasswordChangeRevokesOldSessions(t *testing.T) {
	h, creds := newAuthAPI(t)
	oldCookie := login(t, h, testAdminPassword)

	// Too short.
	rec := postJSON(h, "/api/auth/password", `{"currentPassword":"`+testAdminPassword+`","password":"12345"}`, oldCookie)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at least 6 characters") {
		t.Fatalf("short password: %d %s", rec.Code, rec.Body.String())
	}
	// Wrong current password: 403 (credential re-check failed), NOT 401 —
	// the session itself stays valid so a Settings typo cannot log you out.
	rec = postJSON(h, "/api/auth/password", `{"currentPassword":"wrong","password":"new-password"}`, oldCookie)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid current password") {
		t.Fatalf("wrong current: %d %s", rec.Code, rec.Body.String())
	}
	alive := httptest.NewRecorder()
	h.ServeHTTP(alive, authed(http.MethodGet, "/api/admin/info", "", oldCookie))
	if alive.Code != http.StatusOK {
		t.Fatalf("session did not survive a wrong-current typo: %d, want 200", alive.Code)
	}
	// No session at all.
	rec = postJSON(h, "/api/auth/password", `{"currentPassword":"`+testAdminPassword+`","password":"new-password"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous change: %d, want 401", rec.Code)
	}

	// Successful change: fresh cookie issued, old session revoked.
	rec = postJSON(h, "/api/auth/password", `{"currentPassword":"`+testAdminPassword+`","password":"new-password"}`, oldCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	var fresh *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cyrene_auth" && c.Value != "" {
			fresh = c
		}
	}
	if fresh == nil || fresh.Value == oldCookie.Value {
		t.Fatal("password change must issue a fresh session cookie")
	}

	oldRec := httptest.NewRecorder()
	h.ServeHTTP(oldRec, authed(http.MethodGet, "/api/admin/info", "", oldCookie))
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("old session survived the change: %d", oldRec.Code)
	}
	newRec := httptest.NewRecorder()
	h.ServeHTTP(newRec, authed(http.MethodGet, "/api/admin/info", "", fresh))
	if newRec.Code != http.StatusOK {
		t.Fatalf("fresh session rejected: %d", newRec.Code)
	}

	// The new password logs in; the old one no longer does.
	if rec := postJSON(h, "/api/auth/login", `{"password":"new-password"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("login with new password: %d", rec.Code)
	}
	if rec := postJSON(h, "/api/auth/login", `{"password":"`+testAdminPassword+`"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("login with old password: %d, want 401", rec.Code)
	}
	if creds.hash == testAdminHash {
		t.Fatal("credential store was not updated")
	}
}

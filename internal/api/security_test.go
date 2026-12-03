package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/config"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

// authFixture bundles a handler with its logged-in session cookie; the
// credential is the shared test password hash.
type authFixture struct {
	handler http.Handler
	cookie  *http.Cookie
	mock    *mockSubManager
}

func newAuthFixture(t *testing.T) authFixture {
	t.Helper()
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}
	mock := &mockSubManager{expectedID: "sub1", expectedToken: "tok123"}
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	h := testServer(t, cfg, mock, store, nil, newAdminCreds(testAdminHash))
	return authFixture{handler: h, cookie: login(t, h, testAdminPassword), mock: mock}
}

func newAuthServer(t *testing.T) (http.Handler, *mockSubManager) {
	t.Helper()
	f := newAuthFixture(t)
	return f.handler, f.mock
}

func (f authFixture) adminReq(body string) *http.Request {
	return authed(http.MethodPost, "/api/admin/subscriptions", body, f.cookie)
}

// The admin tier guards a password-derived session, so repeated failures must
// stop being free before an unattended script can grind through candidates.
func TestAdminAuthFailuresAreThrottled(t *testing.T) {
	f := newAuthFixture(t)

	for i := range 20 {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions", nil)
		req.Header.Set("Authorization", "Bearer wrong-session")
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer wrong-session")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 after the failure budget", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("429 must carry Retry-After so the console can back off")
	}

	// The throttle is per address: a valid session from a different client
	// still works while the attacker's bucket is locked.
	other := authed(http.MethodGet, "/api/admin/subscriptions", "", f.cookie)
	other.RemoteAddr = "198.51.100.7:4444"
	otherRec := httptest.NewRecorder()
	f.handler.ServeHTTP(otherRec, other)
	if otherRec.Code != http.StatusOK {
		t.Fatalf("other client status = %d, want 200 (throttle is per address)", otherRec.Code)
	}

	// Login shares the same budget: the locked address cannot even try the
	// password endpoint, correct password or not.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+testAdminPassword+`"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	f.handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login status = %d, want 429 (shared budget)", loginRec.Code)
	}
}

// Wrong passwords burn the same budget as invalid sessions, so an unattended
// script cannot switch to the login endpoint and keep grinding for free.
func TestLoginFailuresAreThrottled(t *testing.T) {
	f := newAuthFixture(t)

	for i := range 20 {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong-password"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("status = %d Retry-After = %q, want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}

	// The admin tier is locked too: same address, same budget.
	adminRec := httptest.NewRecorder()
	f.handler.ServeHTTP(adminRec, authed(http.MethodGet, "/api/admin/subscriptions", "", f.cookie))
	if adminRec.Code != http.StatusTooManyRequests {
		t.Fatalf("admin status = %d, want 429 (shared budget)", adminRec.Code)
	}
}

// A successful login resets the budget, so an operator who mistypes repeatedly
// is never locked out by their own earlier mistakes once they get it right.
func TestSuccessfulAuthClearsFailureBudget(t *testing.T) {
	f := newAuthFixture(t)

	for range 19 {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		f.handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	// The real login endpoint clears the budget on success.
	login(t, f.handler, testAdminPassword)

	for range 19 {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions", nil)
		req.Header.Set("Authorization", "Bearer wrong-session")
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("after a success, status = %d, want 401", rec.Code)
		}
	}
}

// Configuration the delivery engine would silently ignore must be refused at the
// save boundary, because the console makes a typo one keystroke away.
func TestAdminSaveRejectsUnusableConfig(t *testing.T) {
	f := newAuthFixture(t)

	cases := []struct {
		name    string
		body    string
		wantMsg string
	}{
		{
			name:    "empty id",
			body:    `{"id":"","sources":["ss://a@b:1"]}`,
			wantMsg: "id is required",
		},
		{
			name:    "id with separator",
			body:    `{"id":"a/b","sources":["ss://a@b:1"]}`,
			wantMsg: "must match",
		},
		{
			name:    "unknown operator",
			body:    `{"id":"ok","sources":["ss://a@b:1"],"pipeline":[{"type":"quantum"}]}`,
			wantMsg: "unknown operator",
		},
		{
			name:    "bad rename regex",
			body:    `{"id":"ok","sources":["ss://a@b:1"],"pipeline":[{"type":"rename","pattern":"([","repl":"x"}]}`,
			wantMsg: "invalid pattern",
		},
		{
			name:    "bad filter regex",
			body:    `{"id":"ok","sources":["ss://a@b:1"],"pipeline":[{"type":"filter","include":"*bad("}]}`,
			wantMsg: "invalid include pattern",
		},
		{
			name:    "no recognizable protocol",
			body:    `{"id":"ok","sources":["ss://a@b:1"],"pipeline":[{"type":"filter","types":["nope","nada"]}]}`,
			wantMsg: "no recognizable protocol",
		},
		{
			name:    "bad sort key",
			body:    `{"id":"ok","sources":["ss://a@b:1"],"pipeline":[{"type":"sort","by":"latency"}]}`,
			wantMsg: "unknown sort key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, f.adminReq(tc.body))

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
			}
			var payload map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("error body is not JSON: %v (%s)", err, rec.Body.String())
			}
			if !strings.Contains(payload["error"], tc.wantMsg) {
				t.Fatalf("error = %q, want it to mention %q", payload["error"], tc.wantMsg)
			}
		})
	}

	// A partially recognizable allow-list is still accepted, and a valid body saves.
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, f.adminReq(`{"id":"ok","name":"OK","token":"t","sources":["ss://a@b:1"],"pipeline":[{"type":"filter","types":["ss","bogus"]},{"type":"sort","by":"tag","order":"desc"}]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid save: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
}

// A disabled subscription is expected in stored data (e2e off1, the enable
// toggle); its preview is a client-visible conflict, not a 500.
func TestAdminPreviewOfDisabledSubIs409(t *testing.T) {
	f := newAuthFixture(t)

	seed := httptest.NewRecorder()
	f.handler.ServeHTTP(seed, f.adminReq(`{"id":"off","token":"t","sources":["ss://a@b:1"],"enabled":false}`))
	if seed.Code != http.StatusOK {
		t.Fatalf("seed save: status = %d (%s)", seed.Code, seed.Body.String())
	}

	req := authed(http.MethodGet, "/api/admin/subscriptions/off/nodes", "", f.cookie)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("disabled preview: status = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "disabled") {
		t.Fatalf("body = %s, want it to say why", rec.Body.String())
	}
}

func TestAdminDeleteInvalidatesDeliveryCache(t *testing.T) {
	f := newAuthFixture(t)

	seed := httptest.NewRecorder()
	f.handler.ServeHTTP(seed, f.adminReq(`{"id":"bye","token":"t","sources":["ss://a@b:1"]}`))
	if seed.Code != http.StatusOK {
		t.Fatalf("seed save: status = %d", seed.Code)
	}

	req := authed(http.MethodDelete, "/api/admin/subscriptions/bye", "", f.cookie)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("delete: status = %d, want 200", rec.Code)
	}
	if len(f.mock.invalidated) != 1 || f.mock.invalidated[0] != "bye" {
		t.Fatalf("invalidated = %v, want [bye] so cached nodes are released", f.mock.invalidated)
	}
}

// A Delete that fails for a reason other than "unknown id" means the row is
// gone from memory but may resurrect from disk; the client must hear 500,
// not a comforting 404, and the cache must still be released.
func TestAdminDeletePersistenceErrorIs500(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}
	mock := &mockSubManager{expectedID: "haunt", expectedToken: "t"}
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	handler := testServer(t, cfg, mock, flakyStore{store}, nil, newAdminCreds(testAdminHash))
	cookie := login(t, handler, testAdminPassword)

	seed := httptest.NewRecorder()
	handler.ServeHTTP(seed, authed(http.MethodPost, "/api/admin/subscriptions", `{"id":"haunt","token":"t","sources":["ss://a@b:1"]}`, cookie))
	if seed.Code != http.StatusOK {
		t.Fatalf("seed save: status = %d", seed.Code)
	}

	req := authed(http.MethodDelete, "/api/admin/subscriptions/haunt", "", cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	if len(mock.invalidated) != 1 {
		t.Fatalf("invalidated = %v, want the cache released even on failure", mock.invalidated)
	}
}

type flakyStore struct{ *storage.Store }

func (f flakyStore) Delete(id string) error {
	if id == "haunt" {
		return errors.New("sync to disk failed")
	}
	return f.Store.Delete(id)
}

// The sing-box target drops WG (no such outbound since sing-box 1.13.0) but
// must announce it - a silently vanished node is the anti-pattern this
// project outlawed everywhere else.
func TestSingboxDeliveryAnnouncesWireGuardSkip(t *testing.T) {
	nodes := []*model.ProxyNode{
		{Tag: "WG-1", Type: model.ProtoWireGuard, Server: "1.2.3.4", Port: 51820,
			PrivateKey: "a", PeerPubKey: "b", LocalAddr: []string{"10.0.0.2/32"}},
		{Tag: "SS-1", Type: model.ProtoShadowsocks, Server: "5.6.7.8", Port: 8388,
			Method: "aes-128-gcm", Password: "p"},
	}
	mock := &mockSubManager{expectedID: "sub1", expectedToken: "tok123", nodes: nodes}
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000}
	handler := testServer(t, cfg, mock, nil, nil, newAdminCreds(testAdminHash))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123&target=sing-box", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Cyrene-Subrefine-Skipped"); got != "wireguard=1" {
		t.Fatalf("X-Cyrene-Subrefine-Skipped = %q, want wireguard=1", got)
	}
	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("delivery is not valid JSON: %v", err)
	}
	if len(doc.Outbounds) != 1 || doc.Outbounds[0]["tag"] != "SS-1" {
		t.Fatalf("outbounds = %v, want only SS-1", doc.Outbounds)
	}

	// Clash keeps WG: the same list must arrive intact there.
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123&target=clash", nil))
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "WG-1") {
		t.Fatalf("clash target lost WG: %d %s", rec2.Code, rec2.Body.String())
	}

	// Nothing dropped, nothing announced: the header must stay absent for an
	// all-eligible node list.
	mock.nodes = nodes[1:]
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123&target=sing-box", nil))
	if got, ok := rec3.Header()["X-Cyrene-Subrefine-Skipped"]; ok || (len(got) == 1 && got[0] == "") {
		t.Fatalf("header present for a complete delivery: %v", got)
	}
	if !strings.Contains(rec3.Body.String(), "SS-1") {
		t.Fatalf("wg-free delivery lost the SS node: %s", rec3.Body.String())
	}
}

// The console session lives in an HttpOnly cookie, but an injected same-origin
// script could still call admin APIs with the ambient cookie — shipped scripts
// must stay same-origin-only for the whole model to be safe.
func TestDashboardSendsHardeningHeaders(t *testing.T) {
	handler, _ := newAuthServer(t)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "font-src 'self' data:", "img-src 'self';"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP %q missing %q", csp, want)
		}
	}
	if strings.Contains(csp, "img-src 'self' data:") {
		t.Fatalf("CSP %q grants data: to img-src; images require none", csp)
	}
	if strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("CSP %q must not allow eval", csp)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

// A mistyped API path must not be answered with the console shell: airport
// clients would cache that HTML as subscription content.
func TestUnknownAPIPathIsNotTheShell(t *testing.T) {
	handler, _ := newAuthServer(t)

	for _, path := range []string{"/api/admin/subscriptions", "/api/admin/typo", "/subscriptions"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))

		if rec.Code == http.StatusOK && strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("POST %s returned the console shell: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}

// With a trusted append-mode proxy the real peer is the RIGHTMOST XFF entry;
// the leftmost is client-chosen and must not select the throttle bucket.
func TestClientKeyTakesRightmostForwardedEntry(t *testing.T) {
	creds := newAdminCreds(testAdminHash)
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000, TrustProxy: true}
	h := testServer(t, cfg, &mockSubManager{}, nil, nil, creds)

	// Burn the budget of the real peer (203.0.113.9) while spoofing a
	// rotating leftmost entry; a leftmost-keyed limiter would never lock.
	for range 20 {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100.7, 203.0.113.9")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+testAdminPassword+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "192.0.2.1, 203.0.113.9")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed leftmost entry escaped the lock: %d", rec.Code)
	}
}

// Attempts are counted BEFORE the memory-hard verify: once the budget is
// burned, even the correct password is refused until the window lapses, and
// a concurrent burst cannot all slip under a budget that only records
// completed failures.
func TestLoginBurstIsThrottled(t *testing.T) {
	h, _ := newAuthAPI(t)
	for range 20 {
		postJSON(h, "/api/auth/login", `{"password":"wrong"}`, nil)
	}
	const burst = 16
	results := make(chan int, burst)
	for range burst {
		go func() {
			rec := postJSON(h, "/api/auth/login", `{"password":"`+testAdminPassword+`"}`, nil)
			results <- rec.Code
		}()
	}
	for range burst {
		if code := <-results; code != http.StatusTooManyRequests {
			t.Fatalf("locked-out burst got %d, want 429 for every attempt", code)
		}
	}
}

// The current-password re-check on /api/auth/password consumes the same
// failure budget as login: a held session must not be an unthrottled
// cracking channel.
func TestPasswordChangeFailuresAreThrottled(t *testing.T) {
	h, _ := newAuthAPI(t)
	cookie := login(t, h, testAdminPassword)
	for i := range 20 {
		rec := postJSON(h, "/api/auth/password", `{"currentPassword":"wrong","password":"new-password"}`, cookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d: status = %d, want 403", i, rec.Code)
		}
	}
	// The 21st attempt hits the burned budget — even with the right current
	// password, proving the re-check is throttled like login.
	rec := postJSON(h, "/api/auth/password", `{"currentPassword":"`+testAdminPassword+`","password":"new-password"}`, cookie)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("after 20 failures: status = %d, want 429", rec.Code)
	}
}

// Cookie-authenticated mutations must reject cross-site requests and
// non-JSON content types (the no-cors text/plain form vector).
func TestMutationsRejectCrossSiteAndNonJSON(t *testing.T) {
	f := newAuthFixture(t)

	req := f.adminReq(`{"id":"x","sources":["ss://a@b:1"]}`)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: %d, want 403", rec.Code)
	}

	req = f.adminReq(`{"id":"x","sources":["ss://a@b:1"]}`)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("same-site subdomain POST: %d, want 403", rec.Code)
	}

	req = f.adminReq(`{"id":"x","sources":["ss://a@b:1"]}`)
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain POST: %d, want 415", rec.Code)
	}

	// DELETE carries no body; the origin check is its CSRF layer.
	req = authed(http.MethodDelete, "/api/admin/subscriptions/x", "", f.cookie)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin DELETE: %d, want 403", rec.Code)
	}

	// Same-origin JSON still passes the guards (reaches validation).
	req = f.adminReq(`{"id":"x","sources":["ss://a@b:1"]}`)
	req.Header.Set("Origin", "http://127.0.0.1:3000")
	req.Host = "127.0.0.1:3000"
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnsupportedMediaType {
		t.Fatalf("same-origin JSON rejected: %d", rec.Code)
	}
}

// Concurrent wrong-password attempts from a fresh IP must never slip past the
// 20-attempt cap via a check-then-act race before recordFailure lands.
func TestUnlockedBurstCannotExceedAuthBudget(t *testing.T) {
	h, _ := newAuthAPI(t)

	const total = 30
	codes := make(chan int, total)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			rec := postJSON(h, "/api/auth/login", `{"password":"wrong"}`, nil)
			codes <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(codes)

	var unauthorized, throttled int
	for c := range codes {
		switch c {
		case http.StatusUnauthorized:
			unauthorized++
		case http.StatusTooManyRequests:
			throttled++
		default:
			t.Fatalf("unexpected status %d during login burst", c)
		}
	}
	if unauthorized != 20 || throttled != 10 {
		t.Fatalf("got 401=%d 429=%d, want exactly 20 and 10", unauthorized, throttled)
	}
}

// Header-appending proxies emit a second X-Forwarded-For header line instead of
// joining into the client's first header; clientKey must read the rightmost
// header line too.
func TestClientKeyTakesRightmostAcrossMultipleForwardedHeaders(t *testing.T) {
	creds := newAdminCreds(testAdminHash)
	cfg := &config.Config{Host: "127.0.0.1", Port: 3000, TrustProxy: true}
	h := testServer(t, cfg, &mockSubManager{}, nil, nil, creds)

	for range 20 {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Add("X-Forwarded-For", "198.51.100.1")
		req.Header.Add("X-Forwarded-For", "203.0.113.55")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+testAdminPassword+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("X-Forwarded-For", "192.0.2.88")
	req.Header.Add("X-Forwarded-For", "203.0.113.55")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("multi-header XFF bypass got %d, want 429", rec.Code)
	}
}

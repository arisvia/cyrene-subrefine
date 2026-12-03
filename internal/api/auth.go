package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/arisvia/cyrene-subrefine/internal/auth"
)

// AdminCredentials is the persistence seam for the admin password hash. The
// concrete implementation is storage.Store (admin.json); tests supply fakes.
type AdminCredentials interface {
	GetAdminHash() (string, error)
	SetAdminHash(hash string) error
}

// sessionCookieName is the console's session cookie. HttpOnly keeps it out of
// reach of any injected script; localStorage holds no credential at all.
const sessionCookieName = "cyrene_auth"

// sessionMaxAge mirrors the 24h expiry baked into the session token, so the
// browser drops the cookie exactly when the server would reject it anyway.
const sessionMaxAge = 86400

// currentAdminHash reads the stored password hash. Startup guarantees one
// exists; an empty hash here means the credential file vanished underneath a
// running server, and every auth path must fail closed on it.
func (s *Server) currentAdminHash() (string, error) {
	if s.admin == nil {
		return "", nil
	}
	return s.admin.GetAdminHash()
}

// sessionToken extracts the caller's session credential: the HttpOnly cookie
// first (the console's path), then Authorization: Bearer for scripted callers.
func sessionToken(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	h := r.Header.Get("Authorization")
	parts := strings.SplitN(h, " ", 2)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

// setSessionCookie issues (or clears, with maxAge < 0) the session cookie.
// Secure follows the effective request scheme; X-Forwarded-Proto is only
// believed when the operator declared the fronting proxy trustworthy, so a
// random client cannot flip cookie security state on a plain-HTTP deployment.
func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	secure := r.TLS != nil
	if !secure && s.cfg != nil && s.cfg.TrustProxy {
		if protos := r.Header.Values("X-Forwarded-Proto"); len(protos) > 0 {
			last := strings.TrimSpace(protos[len(protos)-1])
			if idx := strings.LastIndex(last, ","); idx >= 0 {
				last = strings.TrimSpace(last[idx+1:])
			}
			secure = strings.EqualFold(last, "https")
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

// sameOriginMutation rejects cross-site state-changing requests. SameSite=Lax
// already blocks cross-site cookie delivery, but "site" is the registrable
// domain: an untrusted sibling subdomain is still same-site, and a no-cors
// text/plain form post would otherwise ride the ambient cookie. Requiring
// application/json forces a CORS preflight for browsers (which we never
// grant), and an explicit Origin/Sec-Fetch-Site check closes the rest.
// Requests without either header (curl, scripts using Bearer) pass through.
func sameOriginMutation(w http.ResponseWriter, r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		writeJSONError(w, http.StatusForbidden, "cross-site request rejected")
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			writeJSONError(w, http.StatusForbidden, "cross-origin request rejected")
			return false
		}
	}
	return true
}

// decodeJSONBody enforces the JSON content type on mutating endpoints and
// caps the body. text/plain is exactly what a no-cors cross-site form can
// send, so accepting it would undo sameOriginMutation's browser guarantee.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "application/json") {
		writeJSONError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !sameOriginMutation(w, r) {
		return
	}
	key := s.limiter.clientKey(r)
	if wait := s.limiter.retryAfter(key); wait > 0 {
		w.Header().Set("Retry-After", retryAfterHeader(wait))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed attempts")
		return
	}

	// The body is one password field; anything beyond 64KiB is abuse, and
	// argon2id must never be handed an unbounded input to chew on.
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSONBody(w, r, 64<<10, &req) {
		return
	}

	hash, err := s.currentAdminHash()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Atomically reserve an attempt slot BEFORE argon2id verify: parallel posts
	// must not slip past the cap, and a canceled request leaves the gate fast.
	if wait := s.limiter.consumeAttempt(key); wait > 0 {
		w.Header().Set("Retry-After", retryAfterHeader(wait))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed attempts")
		return
	}
	// A wrong password and an empty password answer identically, so probing
	// cannot distinguish the two.
	if hash == "" || !auth.VerifyPasswordContext(r.Context(), req.Password, hash) {
		writeJSONError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	s.limiter.clear(key)

	token, err := auth.CreateSessionToken(hash)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	s.setSessionCookie(w, r, token, sessionMaxAge)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !sameOriginMutation(w, r) {
		return
	}
	s.setSessionCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAuthStatus is the console's boot probe. It deliberately neither
// counts against nor consults the failure budget: an anonymous page load
// must not consume the operator's login attempts.
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	authenticated := false
	if hash, err := s.currentAdminHash(); err == nil && hash != "" {
		authenticated = auth.VerifySessionToken(sessionToken(r), hash)
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": authenticated})
}

func (s *Server) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	if !sameOriginMutation(w, r) {
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		Password        string `json:"password"`
	}
	if !decodeJSONBody(w, r, 64<<10, &req) {
		return
	}
	// Count code points, not bytes: the console advertises "6 characters"
	// and a CJK password must satisfy the same rule on both sides.
	if utf8.RuneCountInString(req.Password) < 6 {
		writeJSONError(w, http.StatusBadRequest, "password must be at least 6 characters")
		return
	}

	hash, err := s.currentAdminHash()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Re-checking the current password means a stolen session alone cannot
	// lock the operator out by rotating the credential — and the re-check
	// consumes the same failure budget as login, or a held session would be
	// an unthrottled online cracking channel.
	key := s.limiter.clientKey(r)
	if wait := s.limiter.consumeAttempt(key); wait > 0 {
		w.Header().Set("Retry-After", retryAfterHeader(wait))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed attempts")
		return
	}
	if hash == "" || !auth.VerifyPasswordContext(r.Context(), req.CurrentPassword, hash) {
		// 403, not 401: the session itself is valid, only the credential
		// re-check failed. A 401 would make the console tear down a working
		// session on a mere typo in Settings.
		writeJSONError(w, http.StatusForbidden, "invalid current password")
		return
	}
	s.limiter.clear(key)

	newHash := auth.HashPassword(req.Password)
	if err := s.admin.SetAdminHash(newHash); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to save password")
		return
	}

	// The new hash revokes every old session (the HMAC binding); hand the
	// caller a fresh one so changing the password does not log them out.
	token, err := auth.CreateSessionToken(newHash)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	s.setSessionCookie(w, r, token, sessionMaxAge)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// writeJSON emits a success payload; writeJSONError in server.go handles the
// failure shape.
func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(payload)
}

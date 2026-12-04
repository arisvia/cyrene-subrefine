package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/auth"
	"github.com/arisvia/cyrene-subrefine/internal/config"
	"github.com/arisvia/cyrene-subrefine/internal/core/emitter"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/core/pipeline"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

type SubStorage interface {
	Get(id string) (*storage.Subscription, error)
	List() []*storage.Subscription
	Save(sub *storage.Subscription) error
	Delete(id string) error
	ListKeys() []*storage.DeliveryKey
	GetKey(id string) (*storage.DeliveryKey, error)
	SaveKey(k *storage.DeliveryKey) error
	DeleteKey(id string, cascade bool) error
	KeyUsage(id string) []string
}

// SubManager is the interface for retrieving subscription nodes and verifying sub tokens.
type SubManager interface {
	GetSubscription(id string, token string) ([]*model.ProxyNode, error)
	// Resolve authenticates a delivery token against the global key pool and
	// returns the subscription's reference for that key; callers apply
	// ref.Disabled per request.
	Resolve(id, token string) (*storage.Subscription, *storage.SubKeyRef, []*model.ProxyNode, error)
	// Invalidate drops cached delivery results for a subscription, so a deleted
	// subscription's nodes (which include credentials) are not held until the TTL
	// lapses.
	Invalidate(id string)
	// UserInfo returns the merged account metadata (expiry/traffic) plus the
	// per-source breakdown; all nil when no upstream reported any.
	UserInfo(id string) (*model.SubscriptionInfo, []*model.SourceInfo, error)
}

// TemplateRegistry supplies the startup-loaded full-config templates.
type TemplateRegistry interface {
	SingboxTemplate() *emitter.SingboxTemplate
	ClashTemplate() *emitter.ClashFullTemplate
	Options() (singbox, clash emitter.FamilyOptions)
}

// Optional capability interfaces implemented by the real service/storage types
// so unit-test mocks stay minimal while production wires full console features.
type CompareManager interface {
	Compare(id string) *pipeline.CompareResult
}

type BulkInvalidator interface {
	InvalidateAll()
}

type TemplateManager interface {
	Inspect() service.TemplateInspection
	Reload() error
}

type BackupStore interface {
	ExportSnapshot() ([]*storage.DeliveryKey, []*storage.Subscription)
	RestoreSnapshot(keys []*storage.DeliveryKey, subs []*storage.Subscription, mode string) (storage.RestoreReport, error)
}

// Target formats
const (
	TargetSingbox = "sing-box"
	TargetClash   = "clash"
	TargetURI     = "uri"
)

type Server struct {
	cfg        *config.Config
	subManager SubManager
	storage    SubStorage
	templates  TemplateRegistry
	admin      AdminCredentials
	mux        *http.ServeMux
	limiter    *AuthLimiter
}

func NewServer(cfg *config.Config, sm SubManager, st SubStorage, tpl TemplateRegistry, admin AdminCredentials) *Server {
	s := &Server{
		cfg:        cfg,
		subManager: sm,
		storage:    st,
		templates:  tpl,
		admin:      admin,
		mux:        http.NewServeMux(),
		limiter:    NewAuthLimiter(cfg != nil && cfg.TrustProxy),
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/password", s.adminAuthMiddleware(s.handleAuthPassword))
	s.mux.HandleFunc("GET /s/{id}", s.handleSubscribe)
	s.mux.HandleFunc("GET /api/admin/info", s.adminAuthMiddleware(s.handleAdminInfo))
	s.mux.HandleFunc("GET /api/admin/templates", s.adminAuthMiddleware(s.handleAdminTemplates))
	s.mux.HandleFunc("POST /api/admin/templates/reload", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminReloadTemplates)))
	s.mux.HandleFunc("GET /api/admin/backup", s.adminAuthMiddleware(s.handleAdminExportBackup))
	s.mux.HandleFunc("POST /api/admin/restore", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminRestoreBackup)))
	s.mux.HandleFunc("GET /api/admin/keys", s.adminAuthMiddleware(s.handleAdminListKeys))
	s.mux.HandleFunc("POST /api/admin/keys", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminCreateKey)))
	s.mux.HandleFunc("PUT /api/admin/keys/{id}", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminUpdateKey)))
	s.mux.HandleFunc("DELETE /api/admin/keys/{id}", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminDeleteKey)))
	s.mux.HandleFunc("GET /api/admin/subscriptions", s.adminAuthMiddleware(s.handleAdminListSubscriptions))
	s.mux.HandleFunc("POST /api/admin/subscriptions", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminSaveSubscription)))
	s.mux.HandleFunc("DELETE /api/admin/subscriptions/{id}", s.adminAuthMiddleware(s.mutationGuard(s.handleAdminDeleteSubscription)))
	s.mux.HandleFunc("GET /api/admin/subscriptions/{id}/nodes", s.adminAuthMiddleware(s.handleAdminPreviewNodes))

	// Everything else is the embedded console; unknown paths are 404, never the shell.
	s.mux.Handle("GET /", NewDashboardHandler(s.cfg.DashboardDir))
}

func (s *Server) adminAuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Admin responses carry delivery tokens and node credentials.
		w.Header().Set("Cache-Control", "no-store")
		key := s.limiter.clientKey(r)
		if wait := s.limiter.retryAfter(key); wait > 0 {
			w.Header().Set("Retry-After", retryAfterHeader(wait))
			writeJSONError(w, http.StatusTooManyRequests, "too many failed attempts")
			return
		}
		hash, err := s.currentAdminHash()
		if err != nil || hash == "" || !auth.VerifySessionToken(sessionToken(r), hash) {
			s.limiter.recordFailure(key)
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		// A valid session does NOT clear the failure budget: only a successful
		// password login does. Otherwise every authenticated request would
		// reset the counter, and the current-password re-check on
		// /api/auth/password could be ground without limit from a held session.
		next(w, r)
	}
}

// mutationGuard rejects cross-site state-changing requests before the handler
// runs. Body-bearing handlers additionally enforce application/json via
// decodeJSONBody; DELETE carries no body, so this origin check is its only
// CSRF layer beyond SameSite.
func (s *Server) mutationGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOriginMutation(w, r) {
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleAdminInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "ok",
		"version": Version,
		"name":    "cyrene-subrefine",
		"host":    s.cfg.Host,
		"port":    s.cfg.Port,
	})
}
func (s *Server) handleAdminListSubscriptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.storage == nil {
		json.NewEncoder(w).Encode([]any{})
		return
	}
	subs := s.storage.List()
	json.NewEncoder(w).Encode(subs)
}

func (s *Server) handleAdminSaveSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.storage == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	var sub storage.Subscription
	if !decodeJSONBody(w, r, 2<<20, &sub) {
		return
	}
	// Reject configuration that delivery would otherwise ignore, so a typo in
	// the console cannot turn into a subscription that leaks hidden nodes.
	if err := storage.ValidateID(sub.ID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := pipeline.ValidateSteps(sub.Pipeline); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(sub.Sources) > 0 && len(storage.ActiveSources(&sub)) == 0 {
		writeJSONError(w, http.StatusBadRequest, "at least one active source is required")
		return
	}
	if err := s.storage.Save(&sub); err != nil {
		// A stale key reference means the console (or a hand-edit) named a
		// delivery key that does not exist; that is operator error, not 500.
		if errors.Is(err, storage.ErrUnknownKey) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "save failed: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{"status": "ok", "sub": sub})
}

// writeJSONError reports a failure with a correctly escaped message, since
// validation errors quote the operator's own input.
func writeJSONError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func (s *Server) handleAdminDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id := r.PathValue("id")
	if s.storage == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	if err := s.storage.Delete(id); err != nil {
		// The row is always dropped from memory first; a persistence failure
		// means it will resurrect on restart, which is a server error, not a
		// missing subscription. Invalidate either way so credentials held in
		// the delivery cache are never left behind.
		if s.subManager != nil {
			s.subManager.Invalidate(id)
		}
		if errors.Is(err, storage.ErrNotFound) {
			writeJSONError(w, http.StatusNotFound, "not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "delete failed: "+err.Error())
		return
	}
	if s.subManager != nil {
		s.subManager.Invalidate(id)
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
}

func (s *Server) handleAdminPreviewNodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id := r.PathValue("id")
	sub, err := s.storage.Get(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "subscription not found")
		return
	}
	if !sub.Enabled {
		// Previews of a disabled subscription are a conflict, not a server
		// failure; the overview flags them and moves on.
		writeJSONError(w, http.StatusConflict, "subscription is disabled")
		return
	}
	if r.URL.Query().Get("refresh") == "1" && s.subManager != nil {
		s.subManager.Invalidate(id)
	}

	nodes, err := s.subManager.GetSubscription(id, sub.Token)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrUpstream) {
			status = http.StatusBadGateway
		}
		writeJSONError(w, status, "failed to fetch nodes: "+err.Error())
		return
	}

	// uris is index-aligned with nodes: the shareable client link for each node,
	// empty when that node cannot be encoded as a URI.
	uris := make([]string, len(nodes))
	// ids is index-aligned with nodes: the stable per-node identity the console
	// records in a key's disabled list.
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		if uri, err := emitter.ToURI(n); err == nil {
			uris[i] = uri
		}
		ids[i] = n.Identity()
	}

	info, sources, _ := s.subManager.UserInfo(id)
	var compare *pipeline.CompareResult
	if cm, ok := s.subManager.(CompareManager); ok {
		compare = cm.Compare(id)
	}

	payload := map[string]any{
		"id":       id,
		"count":    len(nodes),
		"nodes":    nodes,
		"uris":     uris,
		"ids":      ids,
		"userinfo": info,
		"sources":  sources,
	}
	if compare != nil {
		payload["compare"] = compare
	}
	json.NewEncoder(w).Encode(payload)
}

// DetectTarget negotiates the target format based on query parameter 'target' or client User-Agent.
func DetectTarget(r *http.Request) string {
	qTarget := strings.ToLower(r.URL.Query().Get("target"))
	switch qTarget {
	case "sing-box", "singbox", "sb":
		return TargetSingbox
	case "clash", "clash.meta", "mihomo":
		return TargetClash
	case "uri", "base64", "v2ray":
		return TargetURI
	}

	ua := strings.ToLower(r.Header.Get("User-Agent"))
	if strings.Contains(ua, "sing-box") ||
		strings.Contains(ua, "nekobox") ||
		strings.Contains(ua, "nekoray") ||
		strings.Contains(ua, "hiddify") ||
		strings.Contains(ua, "karing") ||
		strings.HasPrefix(ua, "sfa/") ||
		strings.HasPrefix(ua, "sfi/") ||
		strings.HasPrefix(ua, "sfm/") ||
		strings.HasPrefix(ua, "sft/") {
		return TargetSingbox
	}
	if strings.Contains(ua, "clash") ||
		strings.Contains(ua, "mihomo") ||
		strings.Contains(ua, "stash") ||
		strings.Contains(ua, "flclash") ||
		strings.Contains(ua, "metacubex") {
		return TargetClash
	}

	// Default fallback to standard base64 URI list
	return TargetURI
}

func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	// The delivery URL carries the token and the body carries node credentials.
	w.Header().Set("Cache-Control", "no-store")
	subID := r.PathValue("id")
	token := r.URL.Query().Get("token")
	if token == "" {
		// Allow token passed in Authorization: Bearer <token>
		if parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2); len(parts) == 2 {
			token = parts[1]
		}
	}

	_, ref, nodes, err := s.subManager.Resolve(subID, token)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnauthorized), errors.Is(err, service.ErrDisabled):
			writeJSONError(w, http.StatusForbidden, "invalid subscription or token")
		case errors.Is(err, service.ErrUpstream):
			// Authenticated, but nothing could be fetched: say so instead of
			// 403, which clients read as a revoked link, or an empty 200,
			// which they would apply over a working config.
			log.Printf("[cyrene-subrefine] %s: %v", subID, err)
			writeJSONError(w, http.StatusBadGateway, "upstream sources unavailable")
		default:
			log.Printf("[cyrene-subrefine] %s: resolve failed: %v", subID, err)
			writeJSONError(w, http.StatusInternalServerError, "subscription unavailable")
		}
		return
	}
	// Per-key blacklist: the shared upstream cache keeps the full set; only
	// this delivery drops withheld nodes.
	nodes = model.FilterDisabled(nodes, ref.Disabled)

	// Re-emit the airport's account metadata so clients show expiry/traffic.
	// Usage is account-level, so the merged view is served to every key.
	if info, _, err := s.subManager.UserInfo(subID); err == nil && info != nil {
		w.Header().Set("subscription-userinfo",
			"upload="+strconv.FormatInt(info.Upload, 10)+
				"; download="+strconv.FormatInt(info.Download, 10)+
				"; total="+strconv.FormatInt(info.Total, 10)+
				"; expire="+strconv.FormatInt(info.Expire, 10))
		if info.UpdateInterval > 0 {
			w.Header().Set("profile-update-interval", strconv.Itoa(info.UpdateInterval))
		}
	}

	target := DetectTarget(r)

	wantFull, inbounds, ipv6 := resolveFull(r)

	switch target {
	case TargetSingbox:
		if skipped := emitter.SingboxSkipped(nodes); len(skipped) > 0 {
			w.Header().Set("X-Cyrene-Subrefine-Skipped", "wireguard="+strconv.Itoa(len(skipped)))
			log.Printf("[cyrene-subrefine] %s: sing-box target dropped %d wireguard node(s) (no wireguard outbound since sing-box 1.13); clash and uri targets still carry them", subID, len(skipped))
		}
		if wantFull {
			var tmpl *emitter.SingboxTemplate
			if s.templates != nil {
				tmpl = s.templates.SingboxTemplate()
			}
			if tmpl == nil {
				w.Header().Set("X-Cyrene-Subrefine-Full", "no-template")
				log.Printf("[cyrene-subrefine] %s: sing-box full requested but no template loaded, serving fragment", subID)
			} else {
				data, err := tmpl.Render(nodes, fullOptionsFor(tmpl.InboundOptions(), inbounds, ipv6))
				switch {
				case err == nil:
					w.Header().Set("X-Cyrene-Subrefine-Full", "singbox")
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Write(data)
					return
				case errors.Is(err, emitter.ErrNoDeliverableNodes):
					w.Header().Set("X-Cyrene-Subrefine-Full", "empty-nodes")
					log.Printf("[cyrene-subrefine] %s: sing-box full has no deliverable nodes, serving fragment", subID)
				default:
					log.Printf("[cyrene-subrefine] %s: sing-box full render failed: %v", subID, err)
					writeJSONError(w, http.StatusInternalServerError, "render sing-box full config failed")
					return
				}
			}
		}
		data, err := emitter.ToSingboxJSON(nodes)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "generate singbox config failed")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(data)

	case TargetClash:
		if wantFull {
			var tmpl *emitter.ClashFullTemplate
			if s.templates != nil {
				tmpl = s.templates.ClashTemplate()
			}
			if tmpl == nil {
				w.Header().Set("X-Cyrene-Subrefine-Full", "no-template")
				log.Printf("[cyrene-subrefine] %s: clash full requested but no template loaded, serving fragment", subID)
			} else {
				data, err := tmpl.Render(nodes, fullOptionsFor(tmpl.InboundOptions(), inbounds, ipv6))
				switch {
				case err == nil:
					w.Header().Set("X-Cyrene-Subrefine-Full", "clash")
					w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
					w.Write(data)
					return
				case errors.Is(err, emitter.ErrNoDeliverableNodes):
					w.Header().Set("X-Cyrene-Subrefine-Full", "empty-nodes")
					log.Printf("[cyrene-subrefine] %s: clash full has no deliverable nodes, serving fragment", subID)
				default:
					log.Printf("[cyrene-subrefine] %s: clash full render failed: %v", subID, err)
					writeJSONError(w, http.StatusInternalServerError, "render clash full config failed")
					return
				}
			}
		}
		data, err := emitter.ToClashYAML(nodes)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "generate clash config failed")
			return
		}
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		w.Write(data)

	default: // TargetURI (Base64)
		var sb strings.Builder
		for _, n := range nodes {
			u, err := emitter.ToURI(n)
			if err == nil {
				sb.WriteString(u)
				sb.WriteString("\n")
			}
		}
		b64 := base64.StdEncoding.EncodeToString([]byte(sb.String()))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(b64))
	}
}

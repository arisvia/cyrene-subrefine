package api

import (
	"errors"
	"net/http"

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

type MetaCacheManager interface {
	CachedMeta(id string) (*model.SubscriptionInfo, []*model.SourceInfo, *pipeline.CompareResult)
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

func (s *Server) subscriptionMeta(id string) (*model.SubscriptionInfo, []*model.SourceInfo, *pipeline.CompareResult) {
	if s.subManager == nil {
		return nil, nil, nil
	}
	if mc, ok := s.subManager.(MetaCacheManager); ok {
		return mc.CachedMeta(id)
	}
	info, sources, _ := s.subManager.UserInfo(id)
	var compare *pipeline.CompareResult
	if cm, ok := s.subManager.(CompareManager); ok {
		compare = cm.Compare(id)
	}
	return info, sources, compare
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleAdminInfo(w http.ResponseWriter, r *http.Request) {
	writeJSONPayload(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": Version,
		"name":    "cyrene-subrefine",
		"host":    s.cfg.Host,
		"port":    s.cfg.Port,
	})
}

func (s *Server) handleAdminListSubscriptions(w http.ResponseWriter, r *http.Request) {
	if s.storage == nil {
		writeJSONPayload(w, http.StatusOK, []any{})
		return
	}
	writeJSONPayload(w, http.StatusOK, s.storage.List())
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
	if err := validateSubscriptionInput(&sub); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.storage.Save(&sub); err != nil {
		writeStorageError(w, "save failed", err)
		return
	}
	writeJSONPayload(w, http.StatusOK, map[string]any{"status": "ok", "sub": sub})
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
		writeStorageError(w, "delete failed", err)
		return
	}
	if s.subManager != nil {
		s.subManager.Invalidate(id)
	}
	writeJSONPayload(w, http.StatusOK, map[string]any{"status": "ok"})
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

	info, sources, compare := s.subscriptionMeta(id)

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
	writeJSONPayload(w, http.StatusOK, payload)
}

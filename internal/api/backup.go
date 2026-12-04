package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/pipeline"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

const (
	backupFormat  = "cyrene-subrefine-backup"
	backupVersion = 1
)

type backupPayload struct {
	Format        string                  `json:"format"`
	Version       int                     `json:"version"`
	ExportedAt    int64                   `json:"exported_at"`
	Redacted      bool                    `json:"redacted"`
	Keys          []*storage.DeliveryKey  `json:"keys"`
	Subscriptions []*storage.Subscription `json:"subscriptions"`
}

func (s *Server) handleAdminExportBackup(w http.ResponseWriter, r *http.Request) {
	bs, ok := s.storage.(BackupStore)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	redact := r.URL.Query().Get("redact") == "1" || strings.EqualFold(r.URL.Query().Get("redact"), "true")
	keys, subs := bs.ExportSnapshot()

	if redact {
		for _, k := range keys {
			k.Token = ""
		}
		for _, sub := range subs {
			sub.Token = ""
			sub.Sources = redactSourceList(sub.Sources)
			sub.DisabledSources = redactSourceList(sub.DisabledSources)
		}
	}

	payload := backupPayload{
		Format:        backupFormat,
		Version:       backupVersion,
		ExportedAt:    time.Now().Unix(),
		Redacted:      redact,
		Keys:          keys,
		Subscriptions: subs,
	}

	filename := fmt.Sprintf("cyrene-subrefine-backup-%s.json", time.Now().Format("20060102"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func (s *Server) handleAdminRestoreBackup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	bs, ok := s.storage.(BackupStore)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}

	var req struct {
		Mode   string         `json:"mode"`
		Backup *backupPayload `json:"backup"`
	}
	if !decodeJSONBody(w, r, 4<<20, &req) {
		return
	}
	if req.Backup == nil {
		writeJSONError(w, http.StatusBadRequest, "backup payload is required")
		return
	}
	if req.Backup.Format != backupFormat || req.Backup.Version != backupVersion {
		writeJSONError(w, http.StatusBadRequest, "unsupported backup format or version")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "merge"
	}
	if req.Backup.Redacted && mode == "replace" {
		writeJSONError(w, http.StatusBadRequest, "cannot run full replace from a redacted backup")
		return
	}

	_, existingSubs := bs.ExportSnapshot()
	existingByID := make(map[string]*storage.Subscription, len(existingSubs))
	for _, es := range existingSubs {
		existingByID[es.ID] = es
	}

	for _, sub := range req.Backup.Subscriptions {
		if sub == nil {
			continue
		}
		if req.Backup.Redacted {
			if prev := existingByID[sub.ID]; prev != nil && hasRedactedSource(sub.Sources) {
				sub.Sources = prev.Sources
				sub.DisabledSources = prev.DisabledSources
			} else if hasRedactedSource(sub.Sources) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("subscription %q has redacted sources and does not exist locally", sub.ID))
				return
			}
		}
		if err := pipeline.ValidateSteps(sub.Pipeline); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("subscription %q: %v", sub.ID, err))
			return
		}
		if len(sub.Sources) > 0 && len(storage.ActiveSources(sub)) == 0 {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("subscription %q: at least one active source is required", sub.ID))
			return
		}
	}

	report, err := bs.RestoreSnapshot(req.Backup.Keys, req.Backup.Subscriptions, mode)
	if err != nil {
		if errors.Is(err, storage.ErrTokenTaken) {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, storage.ErrUnknownKey) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if bi, ok := s.subManager.(BulkInvalidator); ok {
		bi.InvalidateAll()
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"status":         "ok",
		"keys":           report.Keys,
		"subscriptions":  report.Subscriptions,
		"preserved_keys": report.PreservedKeys,
	})
}

func hasRedactedSource(list []string) bool {
	for _, s := range list {
		if strings.Contains(s, "://<redacted>") || s == "<inline-redacted>" || strings.Contains(s, "__cyrene_redacted__=1") {
			return true
		}
	}
	return false
}

func redactSourceList(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, len(list))
	for i, src := range list {
		out[i] = redactBackupSource(src)
	}
	return out
}

func redactBackupSource(src string) string {
	trimmed := strings.TrimSpace(src)
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		if scheme, _, ok := strings.Cut(trimmed, "://"); ok && len(scheme) > 0 && len(scheme) <= 16 && !strings.ContainsAny(scheme, " \t\r\n") {
			return scheme + "://<redacted>"
		}
		return "<inline-redacted>"
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "<invalid-url>"
	}
	if u.User != nil {
		u.User = url.User("redacted")
	}
	if u.RawQuery != "" {
		u.RawQuery = "__cyrene_redacted__=1"
	}
	u.Fragment = ""
	return u.String()
}

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/config"
	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func TestAPICompareBackupAndTemplateReload(t *testing.T) {
	dir := t.TempDir()
	sbBody := `{"inbounds":[{"type":"mixed","tag":"m","listen":"127.0.0.1","listen_port":7890}],"outbounds":[{"type":"direct","tag":"@cyrene-subrefine"}]}`
	if err := os.WriteFile(filepath.Join(dir, "singbox.json"), []byte(sbBody), 0o600); err != nil {
		t.Fatal(err)
	}
	ts, err := service.NewTemplateStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveKey(&storage.DeliveryKey{ID: "k1", Name: "Main", Token: "tok-secret"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(&storage.Subscription{
		ID:      "s1",
		Name:    "Sub 1",
		Keys:    []storage.SubKeyRef{{ID: "k1"}},
		Sources: []string{"ss://YWVzLTEyOC1nY206cA==@1.1.1.1:8388#HK-01", "ss://YWVzLTEyOC1nY206cA==@1.1.1.1:8388#HK-Dup"},
		Pipeline: []storage.PipelineStep{
			{Type: "deduplicate"},
			{Type: "flag", FlagMode: "add"},
		},
		Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	mgr := service.NewManager(st, fetcher.New(5*time.Second), time.Hour)
	h := testServer(t, &config.Config{Host: "127.0.0.1", Port: 3000, TemplatesDir: dir}, mgr, st, ts, newAdminCreds(testAdminHash))
	cookie := login(t, h, testAdminPassword)

	t.Run("PreviewIncludesCompare", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authed(http.MethodGet, "/api/admin/subscriptions/s1/nodes", "", cookie))
		if rec.Code != http.StatusOK {
			t.Fatalf("preview status=%d body=%s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		cmp, ok := out["compare"].(map[string]any)
		if !ok || int(cmp["raw_count"].(float64)) != 2 || int(cmp["final_count"].(float64)) != 1 {
			t.Fatalf("unexpected compare payload: %#v", out["compare"])
		}
	})

	t.Run("SaveRejectsAllSourcesDisabled", func(t *testing.T) {
		body := `{"id":"s2","name":"S2","sources":["https://a.example/sub"],"disabled_sources":["https://a.example/sub"],"pipeline":[],"enabled":true}`
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authed(http.MethodPost, "/api/admin/subscriptions", body, cookie))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when all sources disabled, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("TemplateReloadHotSwapsClash", func(t *testing.T) {
		clBody := "mixed-port: 7890\nproxies:\n  - {name: \"@cyrene-subrefine\"}\n"
		if err := os.WriteFile(filepath.Join(dir, "clash.yaml"), []byte(clBody), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authed(http.MethodPost, "/api/admin/templates/reload", "{}", cookie))
		if rec.Code != http.StatusOK {
			t.Fatalf("reload status=%d body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"clash_file":"clash.yaml"`) {
			t.Fatalf("clash template missing after reload: %s", rec.Body.String())
		}
	})

	t.Run("BackupExportRedactAndRestore", func(t *testing.T) {
		// Redacted export clears secrets and blocks replace restore.
		redRec := httptest.NewRecorder()
		h.ServeHTTP(redRec, authed(http.MethodGet, "/api/admin/backup?redact=1", "", cookie))
		if redRec.Code != http.StatusOK {
			t.Fatalf("backup redacted status=%d", redRec.Code)
		}
		redJSON := redRec.Body.String()
		if strings.Contains(redJSON, "tok-secret") {
			t.Fatal("redacted backup leaked delivery key token")
		}
		replaceRec := httptest.NewRecorder()
		h.ServeHTTP(replaceRec, authed(http.MethodPost, "/api/admin/restore", `{"mode":"replace","backup":`+redJSON+`}`, cookie))
		if replaceRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 replacing with redacted backup, got %d", replaceRec.Code)
		}

		// Merge redacted backup onto existing installation preserves tok-secret and live sources.
		mergeRec := httptest.NewRecorder()
		h.ServeHTTP(mergeRec, authed(http.MethodPost, "/api/admin/restore", `{"mode":"merge","backup":`+redJSON+`}`, cookie))
		if mergeRec.Code != http.StatusOK {
			t.Fatalf("merge redacted status=%d body=%s", mergeRec.Code, mergeRec.Body.String())
		}
		if k, err := st.GetKey("k1"); err != nil || k.Token != "tok-secret" {
			t.Fatalf("key token lost after merge redacted restore: %+v err=%v", k, err)
		}

		// Full backup & replace restores exact key + subscription.
		fullRec := httptest.NewRecorder()
		h.ServeHTTP(fullRec, authed(http.MethodGet, "/api/admin/backup", "", cookie))
		if fullRec.Code != http.StatusOK || !strings.Contains(fullRec.Body.String(), "tok-secret") {
			t.Fatalf("full backup missing expected secret")
		}
		fullReplace := httptest.NewRecorder()
		h.ServeHTTP(fullReplace, authed(http.MethodPost, "/api/admin/restore", `{"mode":"replace","backup":`+fullRec.Body.String()+`}`, cookie))
		if fullReplace.Code != http.StatusOK {
			t.Fatalf("full replace failed: %d (%s)", fullReplace.Code, fullReplace.Body.String())
		}
	})

	t.Run("RedactedBasicAuthSourcePreservedOnMerge", func(t *testing.T) {
		if err := st.Save(&storage.Subscription{
			ID:      "s-basic",
			Name:    "Basic Auth Sub",
			Keys:    []storage.SubKeyRef{{ID: "k1"}},
			Sources: []string{"https://user:secretpass@airport.example/sub"},
			Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
		redRec := httptest.NewRecorder()
		h.ServeHTTP(redRec, authed(http.MethodGet, "/api/admin/backup?redact=1", "", cookie))
		if redRec.Code != http.StatusOK || strings.Contains(redRec.Body.String(), "secretpass") {
			t.Fatalf("redacted backup leaked basic auth password or failed: %d", redRec.Code)
		}
		mergeRec := httptest.NewRecorder()
		h.ServeHTTP(mergeRec, authed(http.MethodPost, "/api/admin/restore", `{"mode":"merge","backup":`+redRec.Body.String()+`}`, cookie))
		if mergeRec.Code != http.StatusOK {
			t.Fatalf("merge redacted basic auth failed: %d (%s)", mergeRec.Code, mergeRec.Body.String())
		}
		got, err := st.Get("s-basic")
		if err != nil || len(got.Sources) != 1 || got.Sources[0] != "https://user:secretpass@airport.example/sub" {
			t.Fatalf("basic auth source not preserved: %+v err=%v", got, err)
		}
	})
}

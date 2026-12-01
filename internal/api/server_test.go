package api_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/api"
	"github.com/arisvia/cyrene-subrefine/internal/config"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

type mockSubManager struct {
	expectedID    string
	expectedToken string
	nodes         []*model.ProxyNode
	disabled      []string // per-key blacklist the mock's Resolve key carries
	info          *model.SubscriptionInfo
	sources       []*model.SourceInfo
	invalidated   []string
}

func (m *mockSubManager) GetSubscription(id string, token string) ([]*model.ProxyNode, error) {
	if id != m.expectedID || token != m.expectedToken {
		return nil, service.ErrUnauthorized
	}
	return m.nodes, nil
}

func (m *mockSubManager) Resolve(id, token string) (*storage.Subscription, *storage.SubKeyRef, []*model.ProxyNode, error) {
	if id != m.expectedID || token != m.expectedToken {
		return nil, nil, nil, service.ErrUnauthorized
	}
	sub := &storage.Subscription{ID: id, Token: token, Enabled: true}
	ref := &storage.SubKeyRef{ID: "default", Disabled: m.disabled}
	return sub, ref, m.nodes, nil
}

func (m *mockSubManager) Invalidate(id string) {
	m.invalidated = append(m.invalidated, id)
}

func (m *mockSubManager) UserInfo(id string) (*model.SubscriptionInfo, []*model.SourceInfo, error) {
	if id != m.expectedID {
		return nil, nil, errors.New("not found")
	}
	return m.info, m.sources, nil
}

func TestAPIServer(t *testing.T) {
	cfg := &config.Config{
		Host:       "127.0.0.1",
		Port:       3000,
		AdminToken: "my_admin_secret",
	}

	mockSM := &mockSubManager{
		expectedID:    "sub1",
		expectedToken: "tok123",
		nodes: []*model.ProxyNode{
			{
				Tag:      "Node1",
				Type:     model.ProtoShadowsocks,
				Server:   "1.2.3.4",
				Port:     8388,
				Method:   "aes-128-gcm",
				Password: "pass",
			},
		},
	}

	server := api.NewServer(cfg, mockSM, nil, nil)
	handler := server.Handler()

	t.Run("Healthz", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("Admin Auth Unauthorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/info", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("Admin Auth Authorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/info", nil)
		req.Header.Set("Authorization", "Bearer my_admin_secret")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("Subscribe Forbidden On Wrong Token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/s/sub1?token=wrong", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("Subscribe Target Singbox via UA", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123", nil)
		req.Header.Set("User-Agent", "sing-box/1.15.0")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"outbounds"`) {
			t.Fatalf("expected sing-box json outbounds, got %s", rec.Body.String())
		}
	})

	t.Run("Subscribe Target Clash via Param", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123&target=clash", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "proxies:") {
			t.Fatalf("expected clash yaml proxies, got %s", rec.Body.String())
		}
	})

	t.Run("Subscribe Target Base64 Default", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/s/sub1?token=tok123", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		decoded, err := base64.StdEncoding.DecodeString(rec.Body.String())
		if err != nil {
			t.Fatalf("expected valid base64, got err %v", err)
		}
		if !strings.Contains(string(decoded), "ss://") {
			t.Fatalf("expected decoded content to contain ss://, got %s", string(decoded))
		}
	})

	t.Run("Version Is Reported", func(t *testing.T) {
		api.Version = "v9.9.9-test"
		defer func() { api.Version = "dev" }()

		req := httptest.NewRequest(http.MethodGet, "/api/admin/info", nil)
		req.Header.Set("Authorization", "Bearer my_admin_secret")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("bad json: %v (%s)", err, rec.Body.String())
		}
		if body["version"] != "v9.9.9-test" {
			t.Fatalf("admin info must report the stamped build version, got %v", body["version"])
		}
	})

	t.Run("Console Shell Is Mounted At Root", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("expected an HTML shell, got Content-Type %q", ct)
		}
		// The shell must never be cached, or a redeployed bundle would only
		// reach clients that dropped their cache.
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected no-store shell, got Cache-Control %q", cc)
		}
	})

	t.Run("DetectTarget Distinguishes Real Clients From Generic UAs", func(t *testing.T) {
		cases := []struct {
			ua   string
			want string
		}{
			{"SFI/1.11.0 (iOS)", api.TargetSingbox},
			{"NekoBox/Android/1.3", api.TargetSingbox},
			{"Clash.Meta/1.18", api.TargetClash},
			{"Dropbox/1.0", api.TargetURI},
			{"MetaMask/10.0", api.TargetURI},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(http.MethodGet, "/s/sub1", nil)
			req.Header.Set("User-Agent", tc.ua)
			if got := api.DetectTarget(req); got != tc.want {
				t.Fatalf("DetectTarget(%q) = %q, want %q", tc.ua, got, tc.want)
			}
		}
	})

	t.Run("Preview Refresh Query Invalidates Cache", func(t *testing.T) {
		store, err := storage.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(&storage.Subscription{ID: "sub1", Token: "tok123", Enabled: true, Sources: []string{"ss://YWVzLTEyOC1nY206cA==@1.1.1.1:8388#A"}}); err != nil {
			t.Fatal(err)
		}
		mock := &mockSubManager{expectedID: "sub1", expectedToken: "tok123", nodes: mockSM.nodes}
		srv := api.NewServer(cfg, mock, store, nil).Handler()

		req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions/sub1/nodes?refresh=1", nil)
		req.Header.Set("Authorization", "Bearer my_admin_secret")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
		}
		if len(mock.invalidated) != 1 || mock.invalidated[0] != "sub1" {
			t.Fatalf("refresh=1 did not invalidate cache: %v", mock.invalidated)
		}
	})
}

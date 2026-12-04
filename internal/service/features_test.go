package service_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func TestDisabledAndStrictSourcesAndCompare(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ss://YWVzLTEyOC1nY206cA==@1.1.1.1:8388#HK-01\ntrojan://p2@2.2.2.2:443#Trash\n"))
	}))
	defer good.Close()

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()

	paused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("disabled source must never be fetched")
	}))
	defer paused.Close()

	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub := &storage.Subscription{
		ID:              "demo",
		Token:           "tok",
		Enabled:         true,
		Sources:         []string{good.URL, bad.URL, paused.URL},
		DisabledSources: []string{paused.URL},
		Pipeline: []storage.PipelineStep{
			{Type: "filter", Exclude: "Trash"},
			{Type: "flag", FlagMode: "add"},
		},
	}
	if err := st.Save(sub); err != nil {
		t.Fatal(err)
	}

	mgr := service.NewManager(st, fetcher.New(5*time.Second), time.Hour)
	nodes, err := mgr.GetSubscription("demo", "tok")
	if err != nil {
		t.Fatalf("default ignore-failed should succeed: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Tag != "🇭🇰 HK-01" {
		t.Fatalf("unexpected nodes: %+v", nodes)
	}

	_, sources, _ := mgr.UserInfo("demo")
	if len(sources) != 3 || !sources[2].Disabled || sources[1].Error == "" || sources[0].Nodes != 2 {
		t.Fatalf("per-source diagnostics wrong: %+v", sources)
	}

	cmp := mgr.Compare("demo")
	if cmp == nil || cmp.RawCount != 2 || cmp.FinalCount != 1 || len(cmp.Dropped) != 1 || len(cmp.Renamed) != 1 {
		t.Fatalf("compare mismatch: %+v", cmp)
	}

	// Enabling StrictSources turns partial upstream errors into ErrUpstream.
	sub.StrictSources = true
	if err := st.Save(sub); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.GetSubscription("demo", "tok"); !errors.Is(err, service.ErrUpstream) {
		t.Fatalf("expected ErrUpstream in strict mode, got %v", err)
	}

	mgr.InvalidateAll()
}

func TestTemplateStoreHotReloadKeepsPreviousOnError(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "singbox.json", sbTunMixed)

	ts, err := service.NewTemplateStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	insp := ts.Inspect()
	if !insp.DirConfigured || !insp.Singbox.Available || insp.SingboxFile != "singbox.json" {
		t.Fatalf("unexpected inspect: %+v", insp)
	}

	// Write a broken template and reload: must fail AND preserve prior live template.
	writeTemplate(t, dir, "singbox.json", `{"outbounds":[]}`)
	if err := ts.Reload(); err == nil {
		t.Fatal("expected reload error on broken template")
	}
	if ts.SingboxTemplate() == nil {
		t.Fatal("prior valid template was lost after failed reload")
	}

	// Fix and add Clash template: reload succeeds atomically.
	writeTemplate(t, dir, "singbox.json", sbTunMixed)
	writeTemplate(t, dir, "clash.yaml", clTun)
	if err := ts.Reload(); err != nil {
		t.Fatalf("valid reload failed: %v", err)
	}
	insp2 := ts.Inspect()
	if !insp2.Clash.Available || insp2.ClashFile != "clash.yaml" {
		t.Fatalf("clash not picked up on reload: %+v", insp2)
	}
}

package service_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func TestStorageAndService(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_test_*")
	if err != nil {
		t.Fatalf("create temp dir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage failed: %v", err)
	}

	sub := &storage.Subscription{
		ID:      "sub-hk",
		Name:    "Hong Kong Cluster",
		Token:   "secret-token",
		Enabled: true,
		Sources: []string{
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#HK-01-Duplicate",
			"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@2.2.2.2:8388#US-01",
		},
		Pipeline: []storage.PipelineStep{
			{
				Type:    "filter",
				Include: "HK",
			},
			{
				Type:    "rename",
				Pattern: "HK-(\\d+)",
				Repl:    "🇭🇰 Hong Kong $1",
			},
			{
				Type: "deduplicate",
			},
			{
				Type:        "decorate",
				Fingerprint: "safari",
				Detour:      "WARP",
			},
		},
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
	}

	if err := store.Save(sub); err != nil {
		t.Fatalf("save sub failed: %v", err)
	}

	// Verify persistence file exists
	if _, err := os.Stat(filepath.Join(tmpDir, "subscriptions.json")); err != nil {
		t.Fatalf("persistence file not created: %v", err)
	}

	f := fetcher.New(5 * time.Second)
	mgr := service.NewManager(store, f, 1*time.Minute)

	// Unauthorized test
	_, err = mgr.GetSubscription("sub-hk", "wrong-token")
	if err == nil {
		t.Fatalf("expected unauthorized error")
	}

	// Authorized test
	nodes, err := mgr.GetSubscription("sub-hk", "secret-token")
	if err != nil {
		t.Fatalf("get sub failed: %v", err)
	}

	// Filter retained HK (US dropped), deduplicate removed HK duplicate -> exactly 1 node
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}

	node := nodes[0]
	if node.Tag != "🇭🇰 Hong Kong 01" {
		t.Fatalf("unexpected tag after rename: %s", node.Tag)
	}
	if node.Fingerprint != "safari" || node.Detour != "WARP" {
		t.Fatalf("unexpected decoration values: fp=%s detour=%s", node.Fingerprint, node.Detour)
	}
}

// Inline sources must survive: a base64 subscription blob pasted straight into
// the source list, a bare protocol URI, and sources whose length happens to be
// exactly 7 bytes (which used to index out of range while sniffing "http://").
func TestInlineSourcesAreDetected(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_inline_*")
	if err != nil {
		t.Fatalf("create temp dir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage failed: %v", err)
	}

	blob := base64.StdEncoding.EncodeToString([]byte(
		"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ=@1.1.1.1:8388#Inline-A\n" +
			"trojan://tp@2.2.2.2:443#Inline-B\n"))

	sub := &storage.Subscription{
		ID:      "inline",
		Token:   "tok",
		Enabled: true,
		Sources: []string{
			blob,
			"vless://aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee@3.3.3.3:443",
			"1234567",
		},
	}
	if err := store.Save(sub); err != nil {
		t.Fatalf("save sub failed: %v", err)
	}

	mgr := service.NewManager(store, fetcher.New(time.Second), time.Minute)
	nodes, err := mgr.GetSubscription("inline", "tok")
	if err != nil {
		t.Fatalf("get sub failed: %v", err)
	}

	tags := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		tags[n.Tag] = true
	}
	for _, want := range []string{"Inline-A", "Inline-B", "VLESS-3.3.3.3:443"} {
		if !tags[want] {
			t.Fatalf("source payload lost %q, got tags %v", want, tags)
		}
	}
}

// Editing a subscription must take effect on the very next request: the node
// cache is pinned to the subscription definition, not just to its id + TTL.
func TestEditTakesEffectImmediately(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_edit_*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}

	one := "ss://YWVzLTEyOC1nY206cDpwQDEuMS4xLjE6ODM4OCAjT25l"
	two := "trojan://tp@2.2.2.2:443#Two"

	if err := store.Save(&storage.Subscription{ID: "live", Token: "t", Enabled: true, Sources: []string{one}}); err != nil {
		t.Fatalf("save: %v", err)
	}

	mgr := service.NewManager(store, fetcher.New(time.Second), time.Hour)
	nodes, err := mgr.GetSubscription("live", "t")
	if err != nil || len(nodes) != 1 {
		t.Fatalf("first read: %d nodes, err %v", len(nodes), err)
	}

	// Same id, changed definition: sources plus a protocol filter.
	if err := store.Save(&storage.Subscription{
		ID: "live", Token: "t", Enabled: true, Sources: []string{one, two},
		Pipeline: []storage.PipelineStep{{Type: "filter", Types: []string{model.ProtoTrojan}}},
	}); err != nil {
		t.Fatalf("re-save: %v", err)
	}

	nodes, err = mgr.GetSubscription("live", "t")
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Type != model.ProtoTrojan {
		t.Fatalf("stale cache served after edit: %+v", nodes)
	}

	// Unchanged definition still hits the cache: same backing array, no refetch.
	cached, err := mgr.GetSubscription("live", "t")
	if err != nil || len(cached) != 1 {
		t.Fatalf("cached read: %d nodes, err %v", len(cached), err)
	}
	if &cached[0] != &nodes[0] {
		t.Fatal("expected cache hit to return the previously computed slice")
	}
}

// Several clients arriving together as a cache entry lapses must produce one
// upstream fetch, not one per request.
func TestConcurrentMissesFetchOnce(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_flight_*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte("trojan://tp@2.2.2.2:443#Two\n"))
	}))
	defer upstream.Close()

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}
	if err := store.Save(&storage.Subscription{ID: "burst", Token: "t", Enabled: true, Sources: []string{upstream.URL}}); err != nil {
		t.Fatalf("save: %v", err)
	}

	mgr := service.NewManager(store, fetcher.New(2*time.Second), time.Hour)

	const callers = 8
	results := make([]int, callers)
	var wg sync.WaitGroup
	// Barrier: every caller must be parked on `start` before the first fetch
	// begins, or a slow -race box can let the leader finish before the last
	// goroutine even reads the (now warm) cache.
	start := make(chan struct{})
	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			nodes, err := mgr.GetSubscription("burst", "t")
			if err != nil {
				results[i] = -1
				return
			}
			results[i] = len(nodes)
		}(i)
	}
	close(start)
	wg.Wait()

	if got := hits.Load(); got != 1 {
		t.Fatalf("upstream fetched %d times, want 1 (concurrent misses must coalesce)", got)
	}
	for i, n := range results {
		if n != 1 {
			t.Fatalf("caller %d got %d nodes, want 1", i, n)
		}
	}
}

// Deleting a subscription must release its cached nodes, which carry credentials,
// instead of holding them until the TTL lapses.
func TestInvalidateDropsCachedNodes(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_inval_*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	var hits atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("trojan://tp@2.2.2.2:443#Two\n"))
	}))
	defer upstream.Close()

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}
	if err := store.Save(&storage.Subscription{ID: "gone", Token: "t", Enabled: true, Sources: []string{upstream.URL}}); err != nil {
		t.Fatalf("save: %v", err)
	}

	mgr := service.NewManager(store, fetcher.New(2*time.Second), time.Hour)
	if _, err := mgr.GetSubscription("gone", "t"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	if _, err := mgr.GetSubscription("gone", "t"); err != nil {
		t.Fatalf("second read: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("upstream fetched %d times with a warm cache, want 1", got)
	}

	mgr.Invalidate("gone")
	if _, err := mgr.GetSubscription("gone", "t"); err != nil {
		t.Fatalf("read after invalidate: %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("upstream fetched %d times after invalidate, want 2 (cache entry survived)", got)
	}
}

func TestUserAgentStaleIfErrorAndDecorateInsecure(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "subrefine_ua_*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	var gotUA string
	var failUpstream atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if failUpstream.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte("trojan://tp@2.2.2.2:443#UA-Node\n"))
	}))
	defer upstream.Close()

	store, err := storage.New(tmpDir)
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}
	insecureTrue := true
	sub := &storage.Subscription{
		ID:        "ua-sub",
		Token:     "t",
		Enabled:   true,
		UserAgent: "clash.meta/1.19",
		Sources:   []string{upstream.URL},
		Pipeline:  []storage.PipelineStep{{Type: "decorate", Insecure: &insecureTrue}},
	}
	if err := store.Save(sub); err != nil {
		t.Fatalf("save: %v", err)
	}

	mgr := service.NewManager(store, fetcher.New(2*time.Second), 50*time.Millisecond)
	nodes, err := mgr.GetSubscription("ua-sub", "t")
	if err != nil || len(nodes) != 1 {
		t.Fatalf("initial fetch: err=%v nodes=%v", err, nodes)
	}
	if gotUA != "clash.meta/1.19" {
		t.Fatalf("User-Agent = %q, want clash.meta/1.19", gotUA)
	}
	if !nodes[0].Insecure {
		t.Fatal("decorate insecure=true was not applied")
	}

	// Wait for TTL expiry while upstream returns 502: stale-if-error must keep
	// previous nodes instead of wiping the subscription empty.
	failUpstream.Store(true)
	time.Sleep(80 * time.Millisecond)

	staleNodes, err := mgr.GetSubscription("ua-sub", "t")
	if err != nil || len(staleNodes) != 1 || staleNodes[0].Tag != "UA-Node" {
		t.Fatalf("stale-if-error failed: err=%v nodes=%v", err, staleNodes)
	}
	_, sources, err := mgr.UserInfo("ua-sub")
	if err != nil || len(sources) != 1 || sources[0].Error == "" {
		t.Fatalf("expected source failure diagnostic, got err=%v sources=%+v", err, sources)
	}
}

// Building one subscription after TTL expiry must not wipe another subscription's
// expired cache entry before it can serve stale-if-error during an outage.
func TestOtherBuildDoesNotEvictStaleIfErrorFallback(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}

	var failB atomic.Bool
	upA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("trojan://pw@1.1.1.1:443#Node-A\n"))
	}))
	defer upA.Close()
	upB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failB.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte("trojan://pw@2.2.2.2:443#Node-B\n"))
	}))
	defer upB.Close()

	if err := store.Save(&storage.Subscription{ID: "sub-a", Token: "ta", Enabled: true, Sources: []string{upA.URL}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(&storage.Subscription{ID: "sub-b", Token: "tb", Enabled: true, Sources: []string{upB.URL}}); err != nil {
		t.Fatal(err)
	}

	mgr := service.NewManager(store, fetcher.New(2*time.Second), 40*time.Millisecond)
	if _, err := mgr.GetSubscription("sub-a", "ta"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.GetSubscription("sub-b", "tb"); err != nil {
		t.Fatal(err)
	}

	failB.Store(true)
	time.Sleep(70 * time.Millisecond)

	// Rebuilding sub-a must leave sub-b's stale cache intact.
	if _, err := mgr.GetSubscription("sub-a", "ta"); err != nil {
		t.Fatal(err)
	}
	nodesB, err := mgr.GetSubscription("sub-b", "tb")
	if err != nil || len(nodesB) != 1 || nodesB[0].Tag != "Node-B" {
		t.Fatalf("sub-b stale-if-error fallback was evicted by sub-a build: err=%v nodes=%+v", err, nodesB)
	}
}

// A ?refresh=1 Invalidate() or definition edit mid-flight must not let the
// second caller attach to the obsolete pre-refresh/pre-edit flight.
func TestInvalidateAndEditDoNotCoalesceOntoObsoleteFlight(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("init storage: %v", err)
	}

	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			w.Write([]byte("trojan://pw@1.1.1.1:443#Stale-1\n"))
			return
		}
		w.Write([]byte("trojan://pw@2.2.2.2:443#Fresh-2\n"))
	}))
	defer upstream.Close()

	if err := store.Save(&storage.Subscription{ID: "race", Token: "t", Enabled: true, Sources: []string{upstream.URL}}); err != nil {
		t.Fatal(err)
	}
	mgr := service.NewManager(store, fetcher.New(2*time.Second), time.Hour)

	doneFirst := make(chan []*model.ProxyNode, 1)
	go func() {
		nodes, _ := mgr.GetSubscription("race", "t")
		doneFirst <- nodes
	}()
	<-firstStarted

	// Force refresh while flight #1 is still blocked on the network.
	mgr.Invalidate("race")
	nodesSecond, err := mgr.GetSubscription("race", "t")
	if err != nil || len(nodesSecond) != 1 || nodesSecond[0].Tag != "Fresh-2" {
		t.Fatalf("refreshed read got wrong nodes: err=%v nodes=%+v", err, nodesSecond)
	}

	close(releaseFirst)
	<-doneFirst

	// Cache must retain Fresh-2, not be overwritten by the late Stale-1 build.
	cached, err := mgr.GetSubscription("race", "t")
	if err != nil || len(cached) != 1 || cached[0].Tag != "Fresh-2" {
		t.Fatalf("late obsolete flight overwrote cache: err=%v nodes=%+v", err, cached)
	}
}

func TestRedactSourceNeverLeaksInlineOrMalformedSecrets(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(&storage.Subscription{
		ID:      "bad",
		Token:   "t",
		Enabled: true,
		Sources: []string{
			"https://user:supersecret@evil.example/sub%ZZ?token=TOPSECRET",
			"trojan://inlinepass@1.2.3.4:badport#Tag",
		},
	}); err != nil {
		t.Fatal(err)
	}

	mgr := service.NewManager(store, fetcher.New(time.Second), time.Minute)
	_, err = mgr.GetSubscription("bad", "t")
	if err == nil {
		t.Fatal("expected upstream failure")
	}
	for _, secret := range []string{"TOPSECRET", "supersecret", "inlinepass"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret %q: %v", secret, err)
		}
	}
}

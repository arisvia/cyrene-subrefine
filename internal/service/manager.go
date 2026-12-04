package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/core/parser"
	"github.com/arisvia/cyrene-subrefine/internal/core/pipeline"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

var (
	ErrUnauthorized = errors.New("unauthorized subscription token")
	ErrDisabled     = errors.New("subscription is disabled")
	// ErrUpstream means every source failed and no earlier result could stand
	// in. Delivery answers 502 rather than an empty subscription, which a
	// client would happily replace its working config with.
	ErrUpstream = errors.New("all upstream sources failed")
)

const maxConcurrentSourceFetches = 4

type cacheItem struct {
	nodes     []*model.ProxyNode
	fetchedAt time.Time
	// def pins the cache to the exact subscription definition it was built
	// from, so editing sources, user-agent or the pipeline takes effect on the
	// next request instead of waiting out the TTL.
	def string
	// info is the merged account metadata (expiry/traffic) of the same fetch;
	// sources keeps each upstream's own numbers and diagnostics for the console.
	info    *model.SubscriptionInfo
	sources []*model.SourceInfo
	compare *pipeline.CompareResult
}

// fingerprint covers ONLY the node-affecting definition. Key edits (names,
// tokens, disabled lists) must not force an upstream re-fetch - they filter
// the cached node set at request time instead.
func fingerprint(sub *storage.Subscription) string {
	data, err := json.Marshal(struct {
		Sources         []string               `json:"sources"`
		DisabledSources []string               `json:"disabled_sources,omitempty"`
		StrictSources   bool                   `json:"strict_sources,omitempty"`
		UserAgent       string                 `json:"user_agent,omitempty"`
		Pipeline        []storage.PipelineStep `json:"pipeline"`
	}{sub.Sources, sub.DisabledSources, sub.StrictSources, sub.UserAgent, sub.Pipeline})
	if err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return string(data)
}

type Manager struct {
	store   *storage.Store
	fetcher *fetcher.Fetcher
	cache   map[string]*cacheItem
	cacheMu sync.RWMutex
	ttl     time.Duration
	// flights coalesces concurrent misses for the same (subscription, definition,
	// invalidation epoch), so edits and ?refresh=1 never ride a stale flight.
	flights  map[flightKey]*fetchCall
	epochs   map[string]uint64
	flightMu sync.Mutex
}

type flightKey struct {
	id    string
	fp    string
	epoch uint64
}

// fetchCall is one in-flight build of a subscription's nodes.
type fetchCall struct {
	done  chan struct{}
	nodes []*model.ProxyNode
	err   error
}

func NewManager(store *storage.Store, f *fetcher.Fetcher, cacheTTL time.Duration) *Manager {
	if cacheTTL <= 0 {
		cacheTTL = 5 * time.Minute
	}
	return &Manager{
		store:   store,
		fetcher: f,
		cache:   make(map[string]*cacheItem),
		flights: make(map[flightKey]*fetchCall),
		epochs:  make(map[string]uint64),
		ttl:     cacheTTL,
	}
}

// GetSubscription fetches, pipelines, and returns the full node set for a
// subscription, authenticating the token against the global delivery-key pool.
// Callers that miss the cache wait on whoever else is already building the same
// subscription instead of re-fetching every upstream source.
func (m *Manager) GetSubscription(id string, token string) ([]*model.ProxyNode, error) {
	sub, _, _, err := m.store.Authenticate(id, token)
	if err != nil {
		return nil, translateAuth(err)
	}
	if !sub.Enabled {
		return nil, ErrDisabled
	}
	return m.nodes(sub)
}

// Resolve authenticates the token against the global key pool, checks that the
// subscription attaches it, and returns the (subscription, key) pair's
// reference plus the full (unfiltered) node set. The caller applies
// ref.Disabled per request, so per-key blacklists never poison or re-fetch the
// shared upstream cache.
func (m *Manager) Resolve(id, token string) (*storage.Subscription, *storage.SubKeyRef, []*model.ProxyNode, error) {
	sub, ref, err := m.auth(id, token)
	if err != nil {
		return nil, nil, nil, err
	}
	nodes, err := m.nodes(sub)
	if err != nil {
		return sub, ref, nil, err
	}
	return sub, ref, nodes, nil
}

func (m *Manager) auth(id, token string) (*storage.Subscription, *storage.SubKeyRef, error) {
	sub, _, ref, err := m.store.Authenticate(id, token)
	if err != nil {
		return nil, nil, translateAuth(err)
	}
	if !sub.Enabled {
		return nil, nil, ErrDisabled
	}
	return sub, ref, nil
}

// translateAuth maps store auth failures onto the service error vocabulary so
// the API can answer 403 without inspecting storage internals. Unknown ids
// collapse into unauthorized: delivery must not enumerate subscriptions.
func translateAuth(err error) error {
	switch {
	case errors.Is(err, storage.ErrNotFound), errors.Is(err, storage.ErrUnauthorized):
		return ErrUnauthorized
	default:
		return err
	}
}

// nodes returns the cached full node set, building it under singleflight on a
// miss.
func (m *Manager) nodes(sub *storage.Subscription) ([]*model.ProxyNode, error) {
	id := sub.ID
	fp := fingerprint(sub)
	m.cacheMu.RLock()
	item, ok := m.cache[id]
	m.cacheMu.RUnlock()
	if ok && item.def == fp && time.Since(item.fetchedAt) < m.ttl {
		return item.nodes, nil
	}

	call, key, leader := m.join(id, fp)
	if !leader {
		<-call.done
		return call.nodes, call.err
	}
	// Unconditional handoff: build() does real work (regex, JSON, network
	// results) and a panic there must release the followers waiting on
	// call.done instead of hanging them and stranding the flights entry.
	settled := false
	defer func() {
		if !settled {
			call.err = fmt.Errorf("subscription %q build aborted", id)
			close(call.done)
			m.leave(key, call)
		}
	}()
	nodes, err := m.build(sub, fp, key.epoch)
	call.nodes, call.err = nodes, err
	close(call.done)
	m.leave(key, call)
	settled = true
	return nodes, err
}

// join registers the caller as the builder for (id, fp, current epoch), or
// attaches it to the matching builder already running.
func (m *Manager) join(id, fp string) (*fetchCall, flightKey, bool) {
	m.flightMu.Lock()
	defer m.flightMu.Unlock()
	key := flightKey{id: id, fp: fp, epoch: m.epochs[id]}
	if call, ok := m.flights[key]; ok {
		return call, key, false
	}
	call := &fetchCall{done: make(chan struct{})}
	m.flights[key] = call
	return call, key, true
}

func (m *Manager) leave(key flightKey, call *fetchCall) {
	m.flightMu.Lock()
	defer m.flightMu.Unlock()
	if m.flights[key] == call {
		delete(m.flights, key)
	}
}

// Invalidate drops cached delivery results for one subscription and advances
// its flight epoch, so in-flight pre-refresh fetches never coalesce onto or
// overwrite subsequent refreshes.
func (m *Manager) Invalidate(id string) {
	m.flightMu.Lock()
	m.epochs[id]++
	m.flightMu.Unlock()
	m.cacheMu.Lock()
	delete(m.cache, id)
	m.cacheMu.Unlock()
}

// InvalidateAll drops every cached subscription result (used after a bulk
// config restore) and advances epochs for cached and in-flight entries.
func (m *Manager) InvalidateAll() {
	m.flightMu.Lock()
	for id := range m.epochs {
		m.epochs[id]++
	}
	for k := range m.flights {
		m.epochs[k.id]++
	}
	m.flightMu.Unlock()

	m.cacheMu.Lock()
	clear(m.cache)
	m.cacheMu.Unlock()
}

type sourceResult struct {
	nodes    []*model.ProxyNode
	info     *model.SubscriptionInfo
	disabled bool
	err      error
}

// build fetches all enabled sources concurrently (preserving source order),
// executes the pipeline, and republishes the cache. Partial errors are ignored
// unless strict_sources is set; when the build fails and a compatible non-empty
// stale cache entry exists, stale-if-error preserves delivery with a short retry.
func (m *Manager) build(sub *storage.Subscription, fp string, epoch uint64) ([]*model.ProxyNode, error) {
	disabledSet := make(map[string]bool, len(sub.DisabledSources))
	for _, s := range sub.DisabledSources {
		disabledSet[s] = true
	}

	results := make([]sourceResult, len(sub.Sources))
	activeCount := 0
	for i, src := range sub.Sources {
		if disabledSet[src] {
			results[i] = sourceResult{disabled: true}
		} else {
			activeCount++
		}
	}
	if activeCount == 0 {
		return nil, fmt.Errorf("%w: no active sources", ErrUpstream)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	sem := make(chan struct{}, maxConcurrentSourceFetches)
	var wg sync.WaitGroup
	for i, src := range sub.Sources {
		if results[i].disabled {
			continue
		}
		wg.Add(1)
		go func(idx int, rawSrc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			nodes, info, err := m.fetchSource(ctx, rawSrc, sub.UserAgent)
			results[idx] = sourceResult{nodes: nodes, info: info, err: err}
		}(i, src)
	}
	wg.Wait()

	var (
		collected []*model.ProxyNode
		infos     []*model.SubscriptionInfo
		sources   []*model.SourceInfo
		failCount int
	)
	for i, src := range sub.Sources {
		res := results[i]
		if res.disabled {
			sources = append(sources, &model.SourceInfo{
				Source:   redactSource(src),
				Disabled: true,
			})
			continue
		}
		if res.err != nil {
			failCount++
			log.Printf("[cyrene-subrefine] %s: fetch source failed (%s): %v", sub.ID, redactSource(src), res.err)
			sources = append(sources, &model.SourceInfo{
				Source: redactSource(src),
				Error:  res.err.Error(),
			})
			continue
		}
		if len(res.nodes) > 0 {
			collected = append(collected, res.nodes...)
		}
		si := model.SourceInfo{
			Source: redactSource(src),
			Nodes:  len(res.nodes),
		}
		if res.info != nil {
			infos = append(infos, res.info)
			si.SubscriptionInfo = *res.info
		}
		sources = append(sources, &si)
	}

	failed := failCount == activeCount || (sub.StrictSources && failCount > 0)
	merged := model.MergeSubscriptionInfos(infos)
	processed, compare := pipeline.Execute(collected, sub.Pipeline)

	now := time.Now()
	staleGrace := max(m.ttl*12, time.Hour)
	m.flightMu.Lock()
	currentEpoch := m.epochs[sub.ID]
	m.flightMu.Unlock()

	m.cacheMu.Lock()
	prev := m.cache[sub.ID]
	for key, it := range m.cache {
		if time.Since(it.fetchedAt) > staleGrace {
			delete(m.cache, key)
		}
	}
	curSub, err := m.store.Get(sub.ID)
	if err != nil {
		delete(m.cache, sub.ID)
		m.cacheMu.Unlock()
		return processed, nil
	}
	if currentEpoch != epoch || fingerprint(curSub) != fp {
		m.cacheMu.Unlock()
		if failed {
			return nil, fmt.Errorf("%w: %s", ErrUpstream, describeFailures(sub.Sources, results))
		}
		return processed, nil
	}

	if failed && !(prev != nil && prev.def == fp && len(prev.nodes) > 0) {
		m.cacheMu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrUpstream, describeFailures(sub.Sources, results))
	}

	if failed {
		// Retain last known good nodes with a 30s retry window.
		retryAt := now.Add(-m.ttl + 30*time.Second)
		if m.ttl <= 30*time.Second {
			retryAt = now
		}
		m.cache[sub.ID] = &cacheItem{
			nodes:     prev.nodes,
			fetchedAt: retryAt,
			def:       fp,
			info:      prev.info,
			sources:   sources,
			compare:   prev.compare,
		}
		m.cacheMu.Unlock()
		return prev.nodes, nil
	}

	m.cache[sub.ID] = &cacheItem{
		nodes:     processed,
		fetchedAt: now,
		def:       fp,
		info:      merged,
		sources:   sources,
		compare:   compare,
	}
	m.cacheMu.Unlock()

	return processed, nil
}

// describeFailures lists each failed source (query redacted) with its cause, so
// the console can show why a subscription has no nodes.
func describeFailures(sources []string, results []sourceResult) string {
	parts := make([]string, 0, len(sources))
	for i, src := range sources {
		if results[i].err == nil {
			continue
		}
		parts = append(parts, redactSource(src)+": "+results[i].err.Error())
	}
	return strings.Join(parts, "; ")
}

func redactSource(src string) string {
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		// Never echo inline proxy URIs (which carry passwords/UUIDs) into logs
		// or errors; show only the URI scheme when identifiable.
		if scheme, _, ok := strings.Cut(src, "://"); ok && len(scheme) > 0 && len(scheme) <= 16 && !strings.ContainsAny(scheme, " \t\r\n") {
			return scheme + "://…"
		}
		return "<inline>"
	}
	u, err := url.Parse(src)
	if err != nil {
		return "<invalid-url>"
	}
	if u.User != nil {
		u.User = url.User("…")
	}
	if u.RawQuery != "" {
		u.RawQuery = "…"
	}
	u.Fragment = ""
	return u.String()
}

// UserInfo returns the merged account metadata and the per-source breakdown
// for a subscription, building it (via the same singleflight as the node set)
// if it is not cached. Both are nil when no upstream reported any.
func (m *Manager) UserInfo(id string) (*model.SubscriptionInfo, []*model.SourceInfo, error) {
	sub, err := m.store.Get(id)
	if err != nil {
		return nil, nil, err
	}
	if _, err := m.nodes(sub); err != nil {
		return nil, nil, err
	}
	m.cacheMu.RLock()
	defer m.cacheMu.RUnlock()
	if it, ok := m.cache[id]; ok {
		return it.info, it.sources, nil
	}
	return nil, nil, nil
}

// Compare returns the pipeline before/after comparison summary captured on
// the latest build of subscription id, or nil when unavailable.
func (m *Manager) Compare(id string) *pipeline.CompareResult {
	m.cacheMu.RLock()
	defer m.cacheMu.RUnlock()
	if it, ok := m.cache[id]; ok {
		return it.compare
	}
	return nil
}

func (m *Manager) fetchSource(ctx context.Context, src, userAgent string) ([]*model.ProxyNode, *model.SubscriptionInfo, error) {
	switch {
	case strings.HasPrefix(src, "http://"), strings.HasPrefix(src, "https://"):
		return m.fetcher.FetchSubscription(ctx, src, userAgent)
	default:
		// Inline payload: single URI, base64 blob, Clash YAML or sing-box JSON fragment.
		nodes, err := parser.ParseSubscription([]byte(src))
		if err == nil && len(nodes) > 0 {
			return nodes, nil, nil
		}
		return nil, nil, fmt.Errorf("unrecognized source")
	}
}

package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// authWindow is how long failed admin authentications are remembered, and
// authMaxFailures how many are tolerated within it. The limit is deliberately
// generous: it exists to stop an unattended script grinding through password
// or session candidates, not to punish an operator who mistypes once or twice.
const (
	authWindow      = 5 * time.Minute
	authMaxFailures = 20
)

type failureRecord struct {
	count   int
	firstAt time.Time
	// locked marks a bucket that has already tripped the limit. Eviction
	// must never drop a live lockout to make room for a fresh (possibly
	// spoofed) bucket, or flooding distinct keys would reset real locks.
	locked bool
}

// AuthLimiter throttles repeated failed admin authentication per client
// address. Subscription delivery is exempt on purpose: airport clients retry
// on their own schedule and locking them out would break the service the
// panel exists to provide.
type AuthLimiter struct {
	mu        sync.Mutex
	failures  map[string]*failureRecord
	now       func() time.Time
	trustProp bool
}

func NewAuthLimiter(trustProxy bool) *AuthLimiter {
	return &AuthLimiter{
		failures:  make(map[string]*failureRecord),
		now:       time.Now,
		trustProp: trustProxy,
	}
}

// clientKey resolves the address bucket a request counts against. A reverse
// proxy collapses every browser onto one address, so X-Forwarded-For is only
// consulted when the operator declares the fronting proxy trustworthy — and
// then from the RIGHT: append-mode proxies ($proxy_add_x_forwarded_for) add
// the real peer as the last entry, while everything left of it is whatever
// the client chose to send. Taking the leftmost entry would let an attacker
// rotate buckets at will and defeat the throttle entirely.
func (l *AuthLimiter) clientKey(r *http.Request) string {
	if l.trustProp {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			origin := strings.TrimSpace(parts[len(parts)-1])
			// Only a literal IP is a usable bucket; anything else falls back
			// to the socket address rather than trusting a crafted token.
			if net.ParseIP(origin) != nil {
				return origin
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// retryAfter reports how long the address must wait, or 0 when allowed.
func (l *AuthLimiter) retryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.failures[key]
	if !ok {
		return 0
	}
	age := l.now().Sub(rec.firstAt)
	if age > authWindow {
		delete(l.failures, key)
		return 0
	}
	if rec.count < authMaxFailures {
		return 0
	}
	rec.locked = true
	return authWindow - age
}

func (l *AuthLimiter) recordFailure(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	rec, ok := l.failures[key]
	if !ok {
		// Bound the map: an attacker spoofing many addresses must not grow it
		// without limit. Expired buckets are swept before inserting a new one.
		for k, v := range l.failures {
			if now.Sub(v.firstAt) > authWindow {
				delete(l.failures, k)
			}
		}
		if len(l.failures) >= 4096 {
			l.evictOldestLocked(now)
		}
		l.failures[key] = &failureRecord{count: 1, firstAt: now}
		return
	}
	if now.Sub(rec.firstAt) > authWindow {
		rec.count, rec.firstAt, rec.locked = 1, now, false
		return
	}
	rec.count++
	if rec.count >= authMaxFailures {
		rec.locked = true
	}
}

// evictOldestLocked drops the oldest UNLOCKED bucket. A live lockout is never
// evicted: otherwise an attacker flooding fresh (spoofed) keys could evict
// their own lock and keep grinding. When every bucket is locked the map may
// temporarily exceed its soft bound — bounded by the window sweep — which is
// preferable to resetting a real lockout.
func (l *AuthLimiter) evictOldestLocked(now time.Time) {
	var oldestKey string
	var oldest time.Time
	for k, v := range l.failures {
		if v.locked {
			continue
		}
		if oldestKey == "" || v.firstAt.Before(oldest) {
			oldestKey, oldest = k, v.firstAt
		}
	}
	if oldestKey != "" {
		delete(l.failures, oldestKey)
	}
}

func (l *AuthLimiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, key)
}

// retryAfterHeader renders a Retry-After value for a throttled client, so the
// console can show when to try again instead of spinning.
func retryAfterHeader(wait time.Duration) string {
	seconds := int64(wait / time.Second)
	if wait%time.Second != 0 {
		seconds++
	}
	return strconv.FormatInt(seconds, 10)
}

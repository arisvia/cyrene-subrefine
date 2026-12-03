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
		// Inspect all X-Forwarded-For header lines from rightmost line to first:
		// header-appending proxies add a new header line at the end, whereas
		// comma-appending proxies append to the last value.
		vals := r.Header.Values("X-Forwarded-For")
		for i := len(vals) - 1; i >= 0; i-- {
			parts := strings.Split(vals[i], ",")
			for j := len(parts) - 1; j >= 0; j-- {
				origin := strings.TrimSpace(parts[j])
				if origin == "" {
					continue
				}
				// Only a literal IP is a usable bucket; anything else falls back
				// to the socket address rather than trusting a crafted token.
				if ip := net.ParseIP(origin); ip != nil {
					return ip.String()
				}
				goto socketFallback
			}
		}
	}
socketFallback:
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

// consumeAttempt atomically checks the rate limit and consumes one attempt slot
// before running an expensive password verification, preventing concurrent
// bursts from exceeding authMaxFailures. Returns >0 if the bucket is locked.
func (l *AuthLimiter) consumeAttempt(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if rec, ok := l.failures[key]; ok {
		age := now.Sub(rec.firstAt)
		if age <= authWindow {
			if rec.count >= authMaxFailures {
				rec.locked = true
				return authWindow - age
			}
			rec.count++
			if rec.count >= authMaxFailures {
				rec.locked = true
			}
			return 0
		}
		delete(l.failures, key)
	}
	l.insertFailureLocked(key, now)
	return 0
}

func (l *AuthLimiter) recordFailure(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	rec, ok := l.failures[key]
	if !ok {
		l.insertFailureLocked(key, now)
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

func (l *AuthLimiter) insertFailureLocked(key string, now time.Time) {
	// Bound the map: an attacker spoofing many addresses must not grow it
	// without limit. Expired buckets are swept before inserting a new one.
	for k, v := range l.failures {
		if now.Sub(v.firstAt) > authWindow {
			delete(l.failures, k)
		}
	}
	if len(l.failures) >= 4096 {
		l.evictOldestLocked()
	}
	l.failures[key] = &failureRecord{count: 1, firstAt: now}
}

// evictOldestLocked prefers dropping the oldest UNLOCKED bucket so flooding
// fresh keys cannot trivially unlock an active lockout. If all 4096 buckets are
// locked, it falls back to the oldest locked bucket to guarantee bounded memory
// under the tight GOMEMLIMIT budget.
func (l *AuthLimiter) evictOldestLocked() {
	var oldestUnlocked, oldestAny string
	var unlockedAt, anyAt time.Time
	for k, v := range l.failures {
		if oldestAny == "" || v.firstAt.Before(anyAt) {
			oldestAny, anyAt = k, v.firstAt
		}
		if v.locked {
			continue
		}
		if oldestUnlocked == "" || v.firstAt.Before(unlockedAt) {
			oldestUnlocked, unlockedAt = k, v.firstAt
		}
	}
	if oldestUnlocked != "" {
		delete(l.failures, oldestUnlocked)
	} else if oldestAny != "" {
		delete(l.failures, oldestAny)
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

// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"sync"
	"time"
)

// Limiter counts FAILED attempts per key in a sliding window. Successful
// logins are never recorded, so they can't lock the owner out.
type Limiter struct {
	mu        sync.Mutex
	max       int
	window    time.Duration
	hits      map[string][]time.Time
	lastSweep time.Time
}

// NewLimiter allows max failures per key per window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// Blocked reports whether key has used up its failures in the window.
func (l *Limiter) Blocked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, now)) >= l.max
}

// Fail records a failed attempt by key.
func (l *Limiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[key] = append(l.recent(key, now), now)
	l.sweep(now)
}

// recent drops expired timestamps of key and returns the rest.
func (l *Limiter) recent(key string, now time.Time) []time.Time {
	cutoff := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = kept
	}
	return kept
}

// sweep deletes keys whose timestamps are all stale, once per window, so the
// map cannot grow without bound.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.window {
		return
	}
	for k := range l.hits {
		l.recent(k, now)
	}
	l.lastSweep = now
}

// GlobalLimiter guards the single account across all clients: after max
// failures in a window it blocks, and every further failure after a block
// doubles the block (capped), so a distributed guess can't go on at a steady
// rate. A success resets the backoff.
type GlobalLimiter struct {
	mu           sync.Mutex
	max          int
	window       time.Duration
	base, cap    time.Duration
	failures     []time.Time
	strikes      int
	blockedUntil time.Time
}

// NewGlobalLimiter blocks after max failures within window; blocks last base,
// then double each time, up to cap.
func NewGlobalLimiter(max int, window, base, cap time.Duration) *GlobalLimiter {
	return &GlobalLimiter{max: max, window: window, base: base, cap: cap}
}

// Blocked reports whether logins are currently refused.
func (g *GlobalLimiter) Blocked(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now.Before(g.blockedUntil)
}

// Fail records a failed login.
func (g *GlobalLimiter) Fail(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cutoff := now.Add(-g.window)
	kept := g.failures[:0]
	for _, t := range g.failures {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	g.failures = append(kept, now)
	if len(g.failures) > g.max {
		d := g.base
		for i := 0; i < g.strikes && d < g.cap; i++ {
			d *= 2
		}
		if d > g.cap {
			d = g.cap
		}
		g.strikes++
		g.blockedUntil = now.Add(d)
	}
}

// Success clears the backoff.
func (g *GlobalLimiter) Success() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.strikes = 0
}

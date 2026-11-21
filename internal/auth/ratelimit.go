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

// Reserve atomically claims an attempt slot for key: it refuses when the key
// is already at its limit, otherwise records the attempt as pending. Checking
// and recording under one lock is what stops parallel requests from all
// passing the check before any failure is counted. The caller must Release the
// slot if the attempt turns out to be a success; keeping it counts a failure.
func (l *Limiter) Reserve(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.recent(key, now)
	if len(kept) >= l.max {
		return false
	}
	l.hits[key] = append(kept, now)
	l.sweep(now)
	return true
}

// Release discards a slot taken by Reserve at now (a successful attempt).
func (l *Limiter) Release(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	hits := l.hits[key]
	for i, t := range hits {
		if t.Equal(now) {
			l.hits[key] = append(hits[:i], hits[i+1:]...)
			break
		}
	}
	if len(l.hits[key]) == 0 {
		delete(l.hits, key)
	}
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

// Pacer slows password verification down as failures pile up across all
// clients, without ever refusing one: a distributed guesser is throttled to a
// trickle while the owner's correct password still gets through, just later.
// The delay is step per failure seen in the window, capped, and so decays back
// to zero as the failures age out.
type Pacer struct {
	mu       sync.Mutex
	window   time.Duration
	step     time.Duration
	cap      time.Duration
	failures []time.Time
}

// NewPacer builds a Pacer adding step of delay per recent failure, up to cap.
func NewPacer(window, step, cap time.Duration) *Pacer {
	return &Pacer{window: window, step: step, cap: cap}
}

// Fail records a failed verification.
func (p *Pacer) Fail(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(now)
	p.failures = append(p.failures, now)
}

// Delay is how long to wait before verifying a password now.
func (p *Pacer) Delay(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(now)
	d := time.Duration(len(p.failures)) * p.step
	if d > p.cap {
		d = p.cap
	}
	return d
}

func (p *Pacer) prune(now time.Time) {
	cutoff := now.Add(-p.window)
	kept := p.failures[:0]
	for _, t := range p.failures {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	p.failures = kept
}

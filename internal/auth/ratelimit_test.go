// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"
	"time"
)

func TestLimiterBlocksAfterMaxFailures(t *testing.T) {
	l := NewLimiter(5, 15*time.Minute)
	now := time.Now()
	for i := 0; i < 5; i++ {
		if l.Blocked("1.2.3.4", now) {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("1.2.3.4", now)
	}
	if !l.Blocked("1.2.3.4", now) {
		t.Error("not blocked after 5 failures")
	}
	if l.Blocked("5.6.7.8", now) {
		t.Error("a different client was blocked")
	}
	if l.Blocked("1.2.3.4", now.Add(16*time.Minute)) {
		t.Error("still blocked after the window elapsed")
	}
}

func TestLimiterCheckingDoesNotCount(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	now := time.Now()
	for i := 0; i < 10; i++ {
		if l.Blocked("k", now) {
			t.Fatal("Blocked must not record an attempt")
		}
	}
}

func TestLimiterSweepsExpiredKeys(t *testing.T) {
	window := 15 * time.Minute
	l := NewLimiter(5, window)
	now := time.Now()
	for i := 0; i < 10; i++ {
		l.Fail("1.2.3."+string(rune('0'+i)), now)
	}
	if len(l.hits) != 10 {
		t.Fatalf("map has %d entries, want 10", len(l.hits))
	}
	l.Fail("1.2.3.99", now.Add(2*window))
	if len(l.hits) != 1 {
		t.Errorf("after sweep, map has %d entries, want 1", len(l.hits))
	}
}

func TestGlobalLimiterBackoff(t *testing.T) {
	g := NewGlobalLimiter(3, 15*time.Minute, time.Minute, 10*time.Minute)
	now := time.Now()
	for i := 0; i < 3; i++ {
		g.Fail(now)
	}
	if g.Blocked(now) {
		t.Fatal("blocked at exactly max failures")
	}
	g.Fail(now) // over the limit: 1 minute
	if !g.Blocked(now.Add(59 * time.Second)) {
		t.Error("not blocked within the first backoff")
	}
	if g.Blocked(now.Add(61 * time.Second)) {
		t.Error("still blocked after the first backoff")
	}
	later := now.Add(2 * time.Minute)
	g.Fail(later) // second strike: 2 minutes
	if !g.Blocked(later.Add(119 * time.Second)) {
		t.Error("second backoff did not double")
	}
	g.Success()
	g.Fail(later.Add(5 * time.Minute)) // strikes reset: back to 1 minute
	if g.Blocked(later.Add(5*time.Minute + 61*time.Second)) {
		t.Error("success did not reset the backoff")
	}
}

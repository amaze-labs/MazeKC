// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"
	"time"
)

func TestLimiterReserveBlocksAfterMax(t *testing.T) {
	l := NewLimiter(5, 15*time.Minute)
	now := time.Now()
	for i := 0; i < 5; i++ {
		if !l.Reserve("1.2.3.4", now) {
			t.Fatalf("refused attempt %d", i+1)
		}
	}
	if l.Reserve("1.2.3.4", now) {
		t.Error("6th attempt reserved")
	}
	if !l.Reserve("5.6.7.8", now) {
		t.Error("a different client was refused")
	}
	if !l.Reserve("1.2.3.4", now.Add(16*time.Minute)) {
		t.Error("still refused after the window elapsed")
	}
}

func TestLimiterReleaseFreesSlot(t *testing.T) {
	l := NewLimiter(1, time.Minute)
	now := time.Now()
	if !l.Reserve("k", now) {
		t.Fatal("first reserve refused")
	}
	l.Release("k", now)
	if !l.Reserve("k", now) {
		t.Error("a released (successful) attempt still counted")
	}
	if l.Reserve("k", now) {
		t.Error("a kept (failed) attempt did not count")
	}
}

func TestLimiterSweepsExpiredKeys(t *testing.T) {
	window := 15 * time.Minute
	l := NewLimiter(5, window)
	now := time.Now()
	for i := 0; i < 10; i++ {
		l.Reserve("1.2.3."+string(rune('0'+i)), now)
	}
	if len(l.hits) != 10 {
		t.Fatalf("map has %d entries, want 10", len(l.hits))
	}
	l.Reserve("1.2.3.99", now.Add(2*window))
	if len(l.hits) != 1 {
		t.Errorf("after sweep, map has %d entries, want 1", len(l.hits))
	}
}

func TestPacerDelayGrowsCapsAndDecays(t *testing.T) {
	p := NewPacer(time.Minute, 100*time.Millisecond, time.Second)
	now := time.Now()
	if d := p.Delay(now); d != 0 {
		t.Errorf("idle delay = %v", d)
	}
	for i := 0; i < 3; i++ {
		p.Fail(now)
	}
	if d := p.Delay(now); d != 300*time.Millisecond {
		t.Errorf("delay after 3 failures = %v, want 300ms", d)
	}
	for i := 0; i < 50; i++ {
		p.Fail(now)
	}
	if d := p.Delay(now); d != time.Second {
		t.Errorf("delay = %v, want the 1s cap", d)
	}
	if d := p.Delay(now.Add(2 * time.Minute)); d != 0 {
		t.Errorf("delay did not decay: %v", d)
	}
}

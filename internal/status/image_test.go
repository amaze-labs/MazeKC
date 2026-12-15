// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"
	"time"
)

func TestImageAge(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		released time.Time
		state    State
		label    string
	}{
		{"unknown date", time.Time{}, Unknown, "?"},
		{"a day old", now.Add(-day), OK, "1 d"},
		{"exactly a month is still fresh", now.Add(-30 * day), OK, "30 d"},
		{"a month and a day", now.Add(-31 * day), Warn, "31 d"},
		{"exactly two months is still warn", now.Add(-60 * day), Warn, "60 d"},
		{"past two months", now.Add(-61 * day), Bad, "61 d"},
		{"74 days", now.Add(-74 * day), Bad, "74 d"},
		{"14 months", now.Add(-440 * day), Bad, "14 mo"},
		{"eight years", now.Add(-8*365*day - 10*day), Bad, "8 yr"},
		{"a release dated in the future counts as fresh", now.Add(time.Hour), OK, "0 d"},
	}
	for _, c := range cases {
		got := ImageAge(c.released, now)
		if got.State != c.state || got.Label != c.label {
			t.Errorf("%s: got %s %q, want %s %q", c.name, got.State, got.Label, c.state, c.label)
		}
	}
}

func TestAgeShort(t *testing.T) {
	cases := map[time.Duration]string{
		0:          "0 d",
		89 * day:   "89 d",
		90 * day:   "2 mo",
		729 * day:  "23 mo",
		730 * day:  "2 yr",
		3000 * day: "8 yr",
	}
	for d, want := range cases {
		if got := AgeShort(d); got != want {
			t.Errorf("AgeShort(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestUnmaintained(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	if Unmaintained(time.Time{}, now) {
		t.Error("an unknown date must not say unmaintained")
	}
	if Unmaintained(now.Add(-365*day), now) {
		t.Error("exactly a year is not yet unmaintained")
	}
	if !Unmaintained(now.Add(-366*day), now) {
		t.Error("over a year without a release is unmaintained")
	}
}

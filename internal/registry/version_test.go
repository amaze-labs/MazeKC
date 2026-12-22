// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"slices"
	"testing"
)

func TestParseVersion(t *testing.T) {
	for _, tag := range []string{"16.4", "v1.8.2", "8.4.0-alpine", "17", "2024.10.1.3", "1.29-alpine3.22"} {
		if !IsVersion(tag) {
			t.Errorf("%q should read as a version", tag)
		}
	}
	for _, tag := range []string{"latest", "main", "sha-1a2b3c", "nightly", "v", "1.2.3.4.5", "-1"} {
		if IsVersion(tag) {
			t.Errorf("%q should not read as a version", tag)
		}
	}
}

func TestUpgradesFor(t *testing.T) {
	pg := []string{"16", "16.4", "16.10", "16.11", "17", "17.6", "17.7", "17.8-rc1", "16.11-alpine", "latest", "18beta1"}
	u := upgradesFor("16.4", pg)
	if u.Newest != "17.7" {
		t.Errorf("Newest = %q, want 17.7 (no floating 17, no rc, no alpine)", u.Newest)
	}
	if u.InLine != "16.11" {
		t.Errorf("InLine = %q, want 16.11", u.InLine)
	}
	if u.Above != 4 {
		t.Errorf("Above = %d, want 4 (16.10 16.11 17.6 17.7)", u.Above)
	}
	if !slices.Equal(u.Recent, []string{"17.7", "17.6", "16.11", "16.10"}) {
		t.Errorf("Recent = %v", u.Recent)
	}

	if u := upgradesFor("17.7", pg); u.Newest != "" || u.InLine != "" || u.Above != 0 {
		t.Errorf("the newest in use has nothing above it: %+v", u)
	}
	if u := upgradesFor("16.11-alpine", append(pg, "17.7-alpine")); u.Newest != "17.7-alpine" {
		t.Errorf("an alpine tag compares with alpine tags: %+v", u)
	}
	if u := upgradesFor("v1.8.2", []string{"v1.8.2", "v1.10.2", "1.11.0", "v1.9.0"}); u.Newest != "v1.10.2" || u.InLine != "" {
		t.Errorf("v-prefixed: %+v", u)
	}
	if u := upgradesFor("latest", []string{"latest", "12.2.1", "12.3.0", "12.3", "12.4.0-beta1"}); u.Newest != "12.3.0" || u.Above != 0 {
		t.Errorf("a non-version tag gets the newest plain release: %+v", u)
	}
	if u := upgradesFor("latest", []string{"latest", "main"}); u.Newest != "" {
		t.Errorf("no release numbers, no newest: %+v", u)
	}
	// The line is the major version: InLine only appears when the newest is in another major.
	if u := upgradesFor("3.5.2", []string{"3.5.2", "3.6.4", "3.6.3"}); u.InLine != "" || u.Newest != "3.6.4" {
		t.Errorf("same major: %+v", u)
	}
}

func TestUpgradesForKeepsInLineInRecent(t *testing.T) {
	var tags []string
	for _, v := range []string{"1.0", "2.0", "2.1", "2.2", "2.3", "2.4", "2.5", "1.1"} {
		tags = append(tags, v)
	}
	u := upgradesFor("1.0", tags)
	if u.InLine != "1.1" || u.Newest != "2.5" {
		t.Fatalf("%+v", u)
	}
	if len(u.Recent) != recentShown || u.Recent[len(u.Recent)-1] != "1.1" {
		t.Errorf("Recent must end with the in-line release: %v", u.Recent)
	}
}

func TestUpgradesForIgnoresDatesAmongVersions(t *testing.T) {
	tags := []string{"17", "18", "20240101", "20260127"}
	if u := upgradesFor("17", tags); u.Newest != "18" || u.Above != 1 {
		t.Errorf("a date is not a release above 17: %+v", u)
	}
	if u := upgradesFor("20240101", tags); u.Newest != "20260127" {
		t.Errorf("dates compare with dates: %+v", u)
	}
	if u := upgradesFor("latest", []string{"3.22", "3.23", "20260127"}); u.Newest != "3.23" {
		t.Errorf("latest: a version wins over a date: %+v", u)
	}
	if u := upgradesFor("latest", []string{"20240101", "20260127"}); u.Newest != "20260127" {
		t.Errorf("latest: dates are all there is: %+v", u)
	}
}

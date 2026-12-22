// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// version is a tag read as a release number: "v1.8.2", "16.4",
// "8.4.0-alpine" (variant "alpine").
type version struct {
	tag     string
	v       bool // written with a leading "v"
	nums    []int
	variant string
}

var versionRE = regexp.MustCompile(`^(v?)(\d{1,9}(?:\.\d{1,9}){0,3})(?:-([0-9A-Za-z][0-9A-Za-z._-]*))?$`)

// parseVersion reads tag as a release number, or reports false (latest,
// main, sha-1a2b3c, nightly).
func parseVersion(tag string) (version, bool) {
	m := versionRE.FindStringSubmatch(tag)
	if m == nil {
		return version{}, false
	}
	v := version{tag: tag, v: m[1] == "v", variant: m[3]}
	for _, p := range strings.Split(m[2], ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return version{}, false
		}
		v.nums = append(v.nums, n)
	}
	return v, true
}

// compareNums orders release numbers, a missing component counting as 0;
// on a tie the one with more components is the newer ("1.2.0" > "1.2").
func compareNums(a, b []int) int {
	for i := range max(len(a), len(b)) {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x - y
		}
	}
	return len(a) - len(b)
}

// dated reports whether v is a date written as one number ("20260127", as
// some repositories tag their snapshots) and not a release number.
func (v version) dated() bool {
	n := v.nums[0]
	month, day := n/100%100, n%100
	return n >= 1990_00_00 && n <= 2999_99_99 && month >= 1 && month <= 12 && day >= 1 && day <= 31
}

// comparable reports whether c is a release of the same series as in: the
// same "v" habit, the same number of components (a floating "17" is not
// compared with "16.4") and the same variant ("8.4.1-alpine" for
// "8.4.0-alpine"). A pre-release ("17.8-rc1") has a variant and is
// therefore never a newer release of a plain "17.7"; a date is compared
// with dates only.
func (in version) comparable(c version) bool {
	return in.v == c.v && len(in.nums) == len(c.nums) && in.variant == c.variant && in.dated() == c.dated()
}

// Upgrades is what a repository offers above the tag in use.
type Upgrades struct {
	// Newest is the newest release of the same series ("" when the tag in
	// use is the newest, or no release can be compared with it).
	Newest string
	// InLine is the newest release with the same major version, when it is
	// neither the tag in use nor Newest ("16.11" for "16.4" when 17.7 is out).
	InLine string
	// Recent are the newest releases of the series above the tag in use,
	// newest first, Newest and InLine included, at most recentShown.
	Recent []string
	// Above counts every release of the series above the tag in use.
	Above int
}

// recentShown is how many releases above the one in use are dated and listed.
const recentShown = 5

// upgradesFor works out what tags offers above inUse. For a tag that is
// not a release number (latest), Newest is the newest plain release of the
// repository, if any (a date only when it has no other), and nothing is
// "above" it.
func upgradesFor(inUse string, tags []string) Upgrades {
	in, isVersion := parseVersion(inUse)
	var same []version
	for _, t := range tags {
		c, ok := parseVersion(t)
		if !ok {
			continue
		}
		if isVersion {
			if in.comparable(c) && compareNums(c.nums, in.nums) > 0 {
				same = append(same, c)
			}
		} else if c.variant == "" {
			same = append(same, c)
		}
	}
	if len(same) == 0 {
		return Upgrades{}
	}
	slices.SortFunc(same, func(a, b version) int {
		if a.dated() != b.dated() { // only for a tag that is no release number
			if a.dated() {
				return 1
			}
			return -1
		}
		return compareNums(b.nums, a.nums)
	})
	if !isVersion {
		return Upgrades{Newest: same[0].tag}
	}
	u := Upgrades{Newest: same[0].tag, Above: len(same)}
	if len(in.nums) >= 2 && same[0].nums[0] != in.nums[0] {
		for _, c := range same {
			if c.nums[0] == in.nums[0] {
				u.InLine = c.tag
				break
			}
		}
	}
	for _, c := range same {
		if len(u.Recent) == recentShown {
			break
		}
		u.Recent = append(u.Recent, c.tag)
	}
	if u.InLine != "" && !slices.Contains(u.Recent, u.InLine) {
		u.Recent = append(u.Recent[:min(len(u.Recent), recentShown-1)], u.InLine)
	}
	return u
}

// IsVersion reports whether tag reads as a release number.
func IsVersion(tag string) bool {
	_, ok := parseVersion(tag)
	return ok
}

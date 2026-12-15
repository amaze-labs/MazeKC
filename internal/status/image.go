// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"time"
)

const (
	day = 24 * time.Hour
	// ImageFresh: a release in use this young is ok (the last month).
	ImageFresh = 30 * day
	// ImageAging: up to this age it is warn (one to two months); older is bad.
	ImageAging = 60 * day
	// ImageAbandoned: a project whose newest release is older than this
	// looks unmaintained.
	ImageAbandoned = 365 * day
)

// ImageAge is the status of an image by when the release in use came out:
// ok within ImageFresh, warn within ImageAging, bad after; unknown ("?")
// when the date is not known. It applies whether or not a newer release
// exists: an old image is old even when it is the newest there is.
func ImageAge(released, now time.Time) Status {
	if released.IsZero() {
		return Status{State: Unknown, Label: "?"}
	}
	d := now.Sub(released)
	st := Bad
	switch {
	case d <= ImageFresh:
		st = OK
	case d <= ImageAging:
		st = Warn
	}
	return Status{State: st, Label: AgeShort(d)}
}

// AgeShort says a release age the way the images screen does: days under
// three months, months under two years, then years ("74 d", "14 mo", "8 yr").
func AgeShort(d time.Duration) string {
	days := max(int(d/day), 0)
	switch {
	case days < 90:
		return fmt.Sprintf("%d d", days)
	case days < 730:
		return fmt.Sprintf("%d mo", days*12/365)
	default:
		return fmt.Sprintf("%d yr", days/365)
	}
}

// Unmaintained reports whether a project whose newest known release came
// out at newest looks unmaintained. An unknown date says nothing.
func Unmaintained(newest, now time.Time) bool {
	return !newest.IsZero() && now.Sub(newest) > ImageAbandoned
}

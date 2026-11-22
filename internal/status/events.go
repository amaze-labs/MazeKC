// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"regexp"

	corev1 "k8s.io/api/core/v1"
)

// graveReason picks the Warning reasons that mean a crash, a kill or an
// eviction rather than a probe or a mount.
var graveReason = regexp.MustCompile(`(?i)backoff|crash|oom|kill|evict|^failed$|^error$`)

// EventTone grades an event by its type and reason, for its tag: a Warning
// with a grave reason is bad, any other Warning is warn, and a Normal event
// (or one of no known type) is unknown, the neutral grey.
func EventTone(eventType, reason string) State {
	if eventType != corev1.EventTypeWarning {
		return Unknown
	}
	if graveReason.MatchString(reason) {
		return Bad
	}
	return Warn
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import "testing"

func TestEventToneGraveWarnings(t *testing.T) {
	for _, r := range []string{"BackOff", "CrashLoopBackOff", "BackoffLimitExceeded", "OOMKilling", "Evicted", "Failed", "failed", "Error", "ERROR", "Killing"} {
		if got := EventTone("Warning", r); got != Bad {
			t.Errorf("Warning %s = %s, want bad", r, got)
		}
	}
}

func TestEventToneOtherWarnings(t *testing.T) {
	for _, r := range []string{"Unhealthy", "FailedMount", "FailedScheduling", "ProbeWarning", "ErrorReconciling", ""} {
		if got := EventTone("Warning", r); got != Warn {
			t.Errorf("Warning %s = %s, want warn", r, got)
		}
	}
}

func TestEventToneNormal(t *testing.T) {
	for _, typ := range []string{"Normal", ""} {
		for _, r := range []string{"Pulled", "Killing", "BackOff"} {
			if got := EventTone(typ, r); got != Unknown {
				t.Errorf("%q %s = %s, want unknown", typ, r, got)
			}
		}
	}
}

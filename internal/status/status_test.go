// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

var testNow = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func ago(d time.Duration) metav1.Time { return metav1.NewTime(testNow.Add(-d)) }

func expect(t *testing.T, got Status, state State, label string) {
	t.Helper()
	if got.State != state || got.Label != label {
		t.Fatalf("got {%s %q reason=%q}, want {%s %q}", got.State, got.Label, got.Reason, state, label)
	}
}

func TestRank(t *testing.T) {
	order := []State{Bad, Warn, Progress, Unknown, OK, Done}
	for i, s := range order {
		if Rank(s) != i {
			t.Errorf("Rank(%s) = %d, want %d", s, Rank(s), i)
		}
	}
	if Rank("nonsense") <= Rank(Done) {
		t.Errorf("unknown states must sort last")
	}
}

func TestUnstructuredPodConverted(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": "photo-ml-0", "namespace": "media"},
		"status":   map[string]any{"phase": "Succeeded"},
	}}
	expect(t, Of(u, testNow), Done, "Completed")
}

func TestUnstructuredUnknownKindIsGeneric(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "example.com/v1", "kind": "Widget",
		"metadata": map[string]any{"name": "w"},
		"status": map[string]any{"conditions": []any{
			map[string]any{"type": "Ready", "status": "True"},
		}},
	}}
	expect(t, Of(u, testNow), OK, "Ready")
}

func TestOfNil(t *testing.T) {
	expect(t, Of(nil, testNow), Unknown, "—")
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func widget(status map[string]any) *unstructured.Unstructured {
	o := map[string]any{"apiVersion": "example.com/v1", "kind": "Widget", "metadata": map[string]any{"name": "w"}}
	if status != nil {
		o["status"] = status
	}
	return &unstructured.Unstructured{Object: o}
}

func cond(typ, st, reason string) map[string]any {
	return map[string]any{"type": typ, "status": st, "reason": reason, "message": "m"}
}

func TestGenericReadyTrue(t *testing.T) {
	expect(t, Of(widget(map[string]any{"conditions": []any{cond("Ready", "True", "")}}), testNow), OK, "Ready")
}

func TestGenericReadyFalse(t *testing.T) {
	s := Of(widget(map[string]any{"conditions": []any{cond("Ready", "False", "Broken")}}), testNow)
	expect(t, s, Bad, "Not ready")
	if s.Reason != "Broken" || s.Message != "m" {
		t.Errorf("reason/message = %q/%q", s.Reason, s.Message)
	}
}

func TestGenericAvailable(t *testing.T) {
	expect(t, Of(widget(map[string]any{"conditions": []any{cond("Available", "True", "")}}), testNow), OK, "Available")
	expect(t, Of(widget(map[string]any{"conditions": []any{cond("Available", "False", "")}}), testNow), Bad, "Unavailable")
}

func TestGenericReadyUnknown(t *testing.T) {
	expect(t, Of(widget(map[string]any{"conditions": []any{cond("Ready", "Unknown", "")}}), testNow), Unknown, "Unknown")
}

func TestGenericPhase(t *testing.T) {
	cases := map[string]State{"Running": OK, "Active": OK, "Succeeded": Done, "Failed": Bad, "Terminating": Progress, "Pending": Warn}
	for ph, st := range cases {
		expect(t, Of(widget(map[string]any{"phase": ph}), testNow), st, ph)
	}
}

func TestGenericNoStatus(t *testing.T) {
	expect(t, Of(widget(nil), testNow), Unknown, "—")
	expect(t, Of(widget(map[string]any{"foo": "bar"}), testNow), Unknown, "—")
}

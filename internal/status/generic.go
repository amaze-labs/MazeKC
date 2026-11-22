// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
)

// content returns the object as an unstructured map, or nil.
func content(obj runtime.Object) map[string]any {
	if u, ok := obj.(interface{ UnstructuredContent() map[string]any }); ok {
		return u.UnstructuredContent()
	}
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil
	}
	return m
}

// genericStatus is the fallback for CRDs and kinds without their own rules:
// the Ready (then Available) condition, then status.phase, else unknown.
func genericStatus(obj runtime.Object) Status {
	m := content(obj)
	st, _ := m["status"].(map[string]any)
	if st == nil {
		return unknownStatus()
	}
	conds := conditionMaps(st)
	for _, want := range []struct{ typ, yes, no string }{
		{"Ready", "Ready", "Not ready"},
		{"Available", "Available", "Unavailable"},
	} {
		for _, c := range conds {
			if str(c["type"]) != want.typ {
				continue
			}
			s := Status{Reason: str(c["reason"]), Message: str(c["message"])}
			switch str(c["status"]) {
			case "True":
				s.State, s.Label = OK, want.yes
			case "False":
				s.State, s.Label = Bad, want.no
			default:
				s.State, s.Label = Unknown, "Unknown"
			}
			return s
		}
	}
	if phase := str(st["phase"]); phase != "" {
		return Status{State: phaseState(phase), Label: phase, Reason: str(st["reason"]), Message: str(st["message"])}
	}
	return unknownStatus()
}

func phaseState(phase string) State {
	switch strings.ToLower(phase) {
	case "running", "active", "bound", "ready", "available", "healthy", "deployed", "synced", "provisioned", "established":
		return OK
	case "succeeded", "completed", "complete":
		return Done
	case "failed", "error", "lost", "unhealthy", "degraded":
		return Bad
	case "terminating", "provisioning", "creating", "progressing", "updating", "deleting":
		return Progress
	case "pending":
		return Warn
	}
	return Unknown
}

func conditionMaps(status map[string]any) []map[string]any {
	list, _ := status["conditions"].([]any)
	var out []map[string]any
	for _, e := range list {
		if c, ok := e.(map[string]any); ok {
			out = append(out, c)
		}
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

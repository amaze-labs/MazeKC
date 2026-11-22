// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// nullable lists the only fields the spec types as `T | null`; every other
// optional field is omitted when empty (omitempty), never sent as null, so
// the PWA's `field?: T` types hold.
var nullable = map[string]bool{
	"usage":   true, // ClusterSummary.usage: no node known
	"used":    true, // Quantity.used: no metrics-server
	"count":   true, // Category / Kind counts: not cached
	"failing": true,
	"pending": true,
	"issues":  true, // Kind.issues (ClusterSummary.issues is a number)
	// PodGrid.unscheduled: no pod without a node
	"unscheduled": true,
}

func findNulls(path string, v any, out *[]string) {
	switch x := v.(type) {
	case nil:
		*out = append(*out, path)
	case map[string]any:
		for k, e := range x {
			if (e == nil && nullable[k]) || (path == "" && k == "object") {
				continue // a detail's object is Kubernetes' own JSON
			}
			findNulls(path+"."+k, e, out)
		}
	case []any:
		for _, e := range x {
			findNulls(path+"[]", e, out)
		}
	}
}

// X3: no response sends null except where the spec says `| null`, and the
// optional fields are left out rather than sent empty.
func TestJSONOptionalFieldsAreOmittedNotNull(t *testing.T) {
	kube := feedSync()
	for _, o := range seedKube() {
		switch o.(type) {
		case *corev1.Node, *corev1.Namespace, *corev1.Event:
			kube = append(kube, o) // the rest of seedKube is in feedSync already
		}
	}
	a, _ := fixture{kube: kube, reveal: true}.start(t)
	for _, path := range []string{
		"/api/clusters",
		"/api/clusters/homelab/overview",
		"/api/clusters/homelab/kinds",
		"/api/clusters/homelab/r/core/v1/pods",
		"/api/clusters/homelab/r/core/v1/nodes",
		"/api/clusters/homelab/r/core/v1/secrets?namespace=photo-ml",
		"/api/clusters/homelab/r/apps/v1/statefulsets",
		"/api/clusters/homelab/r/core/v1/pods/photo-ml/trainer-7d9f-abcde",
		"/api/clusters/homelab/r/core/v1/pods/search/indexer-0",
		"/api/clusters/homelab/r/core/v1/nodes/_/worker-01",
		"/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token",
		"/api/clusters/homelab/r/batch/v1/cronjobs/tools/feed-sync",
		"/api/attention",
		"/api/podgrid",
		"/api/events?type=all",
		"/api/search?q=feed",
	} {
		rec := get(t, a, path, 200, nil)
		var v any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var nulls []string
		findNulls("", v, &nulls)
		if len(nulls) > 0 {
			t.Errorf("%s sends null at %v", path, nulls)
		}
		// A detail's object is Kubernetes' own JSON: check the rest.
		if m, ok := v.(map[string]any); ok {
			delete(m, "object")
		}
		raw, _ := json.Marshal(v)
		body := string(raw)
		for _, empty := range []string{`"hint":""`, `"reason":""`, `"message":""`, `"since":""`, `"namespace":""`,
			`"context":""`, `"error":""`, `"version":""`, `"topIssue":null`, `"latencyMs":null`, `"truncated":false`,
			`"forbidden":false`, `"jobs":0`, `"containers":null`, `"secret":null`, `"encoding":""`} {
			if strings.Contains(body, empty) {
				t.Errorf("%s sends an empty optional field %s", path, empty)
			}
		}
		// Elsewhere "pods" is a required count; on attention items it is optional.
		if path == "/api/attention" && strings.Contains(body, `"pods":0`) {
			t.Errorf("attention sends \"pods\":0")
		}
	}
}

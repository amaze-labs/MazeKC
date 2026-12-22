// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/config"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// The structs below spell the spec's JSON shapes independently of the
// implementation's types.

type jsonRef struct {
	Group     string `json:"group"`
	Version   string `json:"version"`
	Resource  string `json:"resource"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type jsonStatus struct {
	State  string `json:"state"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

type jsonQuantity struct {
	Used        *float64 `json:"used"`
	Allocatable float64  `json:"allocatable"`
	Requested   float64  `json:"requested"`
}

type jsonSummary struct {
	Name         string        `json:"name"`
	Color        string        `json:"color"`
	Reachable    bool          `json:"reachable"`
	Synced       bool          `json:"synced"`
	Error        string        `json:"error"`
	LastSeen     string        `json:"lastSeen"`
	Version      string        `json:"version"`
	Distribution string        `json:"distribution"`
	Status       status.Status `json:"status"`
	Nodes        struct {
		Total  int            `json:"total"`
		Ready  int            `json:"ready"`
		Status *status.Status `json:"status"`
	} `json:"nodes"`
	Pods struct {
		Total     int `json:"total"`
		Running   int `json:"running"`
		Pending   int `json:"pending"`
		Failing   int `json:"failing"`
		Completed int `json:"completed"`
	} `json:"pods"`
	Namespaces int `json:"namespaces"`
	Usage      *struct {
		CPU    jsonQuantity `json:"cpu"`
		Memory jsonQuantity `json:"memory"`
		Pods   struct {
			Used        int `json:"used"`
			Allocatable int `json:"allocatable"`
		} `json:"pods"`
	} `json:"usage"`
	Issues   int `json:"issues"`
	TopIssue *struct {
		Ref    jsonRef    `json:"ref"`
		Status jsonStatus `json:"status"`
	} `json:"topIssue"`
}

type jsonEvent struct {
	Cluster   string  `json:"cluster"`
	Type      string  `json:"type"`
	Reason    string  `json:"reason"`
	Message   string  `json:"message"`
	Count     int     `json:"count"`
	FirstSeen string  `json:"firstSeen"`
	LastSeen  string  `json:"lastSeen"`
	Object    jsonRef `json:"object"`
	Tone      string  `json:"tone"`
}

func TestClustersHandler(t *testing.T) {
	a, _ := fixture{}.start(t)
	var body struct {
		Clusters []jsonSummary `json:"clusters"`
	}
	get(t, a, "/api/clusters", 200, &body)
	if len(body.Clusters) != 1 {
		t.Fatalf("clusters = %d", len(body.Clusters))
	}
	s := body.Clusters[0]
	if s.Name != "homelab" || s.Color != "#4f8cff" || !s.Synced {
		t.Fatalf("summary header = %+v", s)
	}
	if s.Pods.Total != 3 || s.Pods.Running != 1 || s.Pods.Pending != 1 || s.Pods.Failing != 1 {
		t.Fatalf("pods = %+v", s.Pods)
	}
	if s.Nodes.Total != 1 || s.Nodes.Ready != 1 || s.Namespaces != 1 {
		t.Fatalf("nodes = %+v, namespaces = %d", s.Nodes, s.Namespaces)
	}
	// crash-looping pod, pending pod, unavailable deployment, node with DiskPressure
	if s.Issues < 2 {
		t.Fatalf("issues = %d", s.Issues)
	}
	if s.TopIssue == nil || s.TopIssue.Ref.Name != "trainer-7d9f-abcde" || s.TopIssue.Ref.Kind != "Pod" ||
		s.TopIssue.Status.State != "bad" {
		t.Fatalf("topIssue = %+v", s.TopIssue)
	}
	if s.Usage == nil || s.Usage.CPU.Allocatable != 4 || s.Usage.CPU.Requested != 0.75 || s.Usage.CPU.Used != nil {
		t.Fatalf("usage = %+v", s.Usage)
	}
	if s.Usage.Pods.Allocatable != 110 || s.Usage.Pods.Used != 2 {
		t.Fatalf("pod usage = %+v", s.Usage.Pods)
	}
	if s.Distribution != "k3s" || s.Version == "" {
		t.Fatalf("version = %q, distribution = %q", s.Version, s.Distribution)
	}
	if s.Status != (status.Status{State: status.Bad, Label: "1 failing"}) {
		t.Fatalf("status = %+v", s.Status)
	}
	if s.Nodes.Status == nil || *s.Nodes.Status != (status.Status{State: status.OK, Label: "1/1 nodes ready"}) {
		t.Fatalf("nodes status = %+v", s.Nodes.Status)
	}
}

func TestClustersHandlerReportsUnreachable(t *testing.T) {
	down := fixture{prep: func(f fakes) {
		f.disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("dial tcp 10.42.0.1:6443: connect: connection refused")
		})
	}}
	a, m := down.start(t)
	c, _ := m.Get("homelab")
	waitFor(t, 2*time.Second, "probe failure", func() bool { return c.Health().Error != "" })
	var body struct {
		Clusters []jsonSummary `json:"clusters"`
	}
	get(t, a, "/api/clusters", 200, &body)
	s := body.Clusters[0]
	if s.Reachable || s.Error == "" {
		t.Fatalf("reachable = %v, error = %q", s.Reachable, s.Error)
	}
	// Last known counts from the caches.
	if s.Pods.Total != 3 {
		t.Fatalf("pods = %+v", s.Pods)
	}
	// Never a verdict read from counts that are not live.
	if s.Status != (status.Status{State: status.Unknown, Label: "Unreachable"}) || s.Nodes.Status != nil {
		t.Fatalf("status = %+v, nodes status = %+v", s.Status, s.Nodes.Status)
	}
}

func TestFailOnUnreachableClusterIs503(t *testing.T) {
	down := fixture{prep: func(f fakes) {
		f.disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("connection refused")
		})
	}}
	a, m := down.start(t)
	c, _ := m.Get("homelab")
	waitFor(t, 2*time.Second, "probe failure", func() bool { return c.Health().Error != "" })
	rec := httptest.NewRecorder()
	a.fail(rec, c, errors.New("discovery: connection refused"))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "cluster unreachable") {
		t.Fatalf("fail = %d %s", rec.Code, rec.Body.String())
	}
	// An object missing from the (stale) cache is still a 404.
	rec = httptest.NewRecorder()
	a.fail(rec, c, apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, "web-0"))
	if rec.Code != 404 {
		t.Fatalf("not found = %d", rec.Code)
	}
	// Logs need the API server.
	get(t, a, "/api/clusters/homelab/logs/photo-ml/web-0", 503, nil)
}

func TestOverviewCategoriesAndWarnings(t *testing.T) {
	a, _ := fixture{}.start(t)
	var body struct {
		Cluster jsonSummary `json:"cluster"`
		Nodes   []struct {
			Name    string       `json:"name"`
			Roles   []string     `json:"roles"`
			Status  jsonStatus   `json:"status"`
			CPU     jsonQuantity `json:"cpu"`
			Memory  jsonQuantity `json:"memory"`
			Pods    int          `json:"pods"`
			Version string       `json:"version"`
			Info    string       `json:"info"`
		} `json:"nodes"`
		Categories []struct {
			ID      string `json:"id"`
			Count   *int   `json:"count"`
			Failing *int   `json:"failing"`
			Pending *int   `json:"pending"`
		} `json:"categories"`
		Warnings []jsonEvent `json:"warnings"`
	}
	get(t, a, "/api/clusters/homelab/overview", 200, &body)
	if body.Cluster.Name != "homelab" {
		t.Fatalf("cluster = %+v", body.Cluster)
	}
	if len(body.Nodes) != 1 {
		t.Fatalf("nodes = %+v", body.Nodes)
	}
	n := body.Nodes[0]
	if n.Name != "worker-01" || n.Status.State != "warn" || n.Pods != 2 || n.CPU.Requested != 0.75 ||
		n.Info != "nvidia.com/gpu 1" || len(n.Roles) != 1 || n.Roles[0] != "worker" {
		t.Fatalf("node = %+v", n)
	}
	ids := map[string]int{}
	for i, c := range body.Categories {
		ids[c.ID] = i
	}
	for _, id := range []string{"workloads", "network", "config", "storage", "cluster", "custom"} {
		if _, ok := ids[id]; !ok {
			t.Fatalf("category %s missing: %+v", id, body.Categories)
		}
	}
	w := body.Categories[ids["workloads"]]
	// 3 pods + 1 deployment; failing: crash-looping pod + deployment; pending: pending pod
	if w.Count == nil || *w.Count != 4 || *w.Failing != 2 || *w.Pending != 1 {
		t.Fatalf("workloads = %+v", w)
	}
	cl := body.Categories[ids["cluster"]]
	// 1 node + 1 namespace; the node has DiskPressure
	if cl.Count == nil || *cl.Count != 2 || *cl.Failing != 0 || *cl.Pending != 1 {
		t.Fatalf("cluster = %+v", cl)
	}
	// Nothing of config is cached: unknown, not 0.
	cfg := body.Categories[ids["config"]]
	if cfg.Count != nil || cfg.Failing != nil || cfg.Pending != nil {
		t.Fatalf("config = %+v", cfg)
	}
	// Warnings: last hour only, newest first, Warning only.
	if len(body.Warnings) != 2 {
		t.Fatalf("warnings = %+v", body.Warnings)
	}
	if body.Warnings[0].Reason != "BackOff" || body.Warnings[1].Reason != "FailedScheduling" {
		t.Fatalf("warnings order = %+v", body.Warnings)
	}
	// The tag's tone is graded by the server: a back-off is grave.
	if body.Warnings[0].Tone != "bad" || body.Warnings[1].Tone != "warn" {
		t.Fatalf("warnings tone = %+v", body.Warnings)
	}
	ev := body.Warnings[0]
	if ev.Cluster != "homelab" || ev.Type != "Warning" || ev.Count != 3 || ev.Object.Kind != "Pod" ||
		ev.Object.Resource != "pods" || ev.Object.Name != "trainer-7d9f-abcde" || ev.LastSeen == "" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestOverviewWarningsCapped(t *testing.T) {
	var objs []runtime.Object
	for i := range 30 {
		objs = append(objs, event(fmt.Sprintf("ev-%02d", i), "Warning", "BackOff", trainerRef, time.Duration(i+1)*time.Minute))
	}
	a, _ := fixture{kube: objs}.start(t)
	var body struct {
		Warnings []jsonEvent `json:"warnings"`
	}
	get(t, a, "/api/clusters/homelab/overview", 200, &body)
	if len(body.Warnings) != 20 {
		t.Fatalf("warnings = %d, want 20", len(body.Warnings))
	}
}

func TestOverviewCountsRunningInformers(t *testing.T) {
	a, _ := fixture{}.start(t)
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets?namespace=photo-ml", 200, nil) // starts the informer
	var body struct {
		Categories []struct {
			ID      string `json:"id"`
			Count   *int   `json:"count"`
			Failing *int   `json:"failing"`
		} `json:"categories"`
	}
	get(t, a, "/api/clusters/homelab/overview", 200, &body)
	for _, c := range body.Categories {
		if c.ID == "config" && (c.Count == nil || *c.Count != 1 || c.Failing != nil) {
			t.Fatalf("config = count %v failing %v", c.Count, c.Failing)
		}
	}
}

// The counters follow the namespace picked in the PWA: namespaced kinds count
// that namespace only, cluster-scoped kinds and the summary stay cluster-wide.
func TestCountsFollowNamespace(t *testing.T) {
	relay := runningPod()
	relay.Namespace, relay.Name, relay.UID = "edge", "relay-0", "uid-relay"
	a, _ := fixture{kube: append(seedKube(), relay)}.start(t)
	type category struct {
		ID      string `json:"id"`
		Count   *int   `json:"count"`
		Failing *int   `json:"failing"`
		Pending *int   `json:"pending"`
	}
	var ov struct {
		Cluster    jsonSummary `json:"cluster"`
		Nodes      []struct{}  `json:"nodes"`
		Categories []category  `json:"categories"`
	}
	cat := func(id string) category {
		for _, c := range ov.Categories {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("category %s missing: %+v", id, ov.Categories)
		return category{}
	}
	check := func(c category, count, failing, pending int) {
		t.Helper()
		if c.Count == nil || *c.Count != count || c.Failing == nil || *c.Failing != failing || c.Pending == nil || *c.Pending != pending {
			t.Fatalf("%s = count %v failing %v pending %v; want %d %d %d", c.ID, c.Count, c.Failing, c.Pending, count, failing, pending)
		}
	}

	get(t, a, "/api/clusters/homelab/overview", 200, &ov)
	check(cat("workloads"), 5, 2, 1) // 4 pods + 1 deployment

	get(t, a, "/api/clusters/homelab/overview?namespace=photo-ml", 200, &ov)
	check(cat("workloads"), 4, 2, 1)

	ov.Categories = nil
	get(t, a, "/api/clusters/homelab/overview?namespace=edge", 200, &ov)
	check(cat("workloads"), 1, 0, 0)
	// Nodes and namespaces have no namespace: still the whole cluster, the
	// node's DiskPressure included.
	check(cat("cluster"), 2, 0, 1)
	if ov.Cluster.Name != "homelab" || len(ov.Nodes) != 1 {
		t.Fatalf("summary narrowed: %+v, %d nodes", ov.Cluster, len(ov.Nodes))
	}

	var kinds struct {
		Kinds []struct {
			Resource string `json:"resource"`
			Group    string `json:"group"`
			Count    *int   `json:"count"`
			Issues   *int   `json:"issues"`
		} `json:"kinds"`
	}
	get(t, a, "/api/clusters/homelab/kinds?namespace=edge", 200, &kinds)
	for _, k := range kinds.Kinds {
		switch k.Group + "/" + k.Resource {
		case "/pods":
			if k.Count == nil || *k.Count != 1 || k.Issues == nil || *k.Issues != 0 {
				t.Fatalf("pods in edge = %v issues %v", k.Count, k.Issues)
			}
		case "/nodes":
			if k.Count == nil || *k.Count != 1 || k.Issues == nil || *k.Issues != 1 {
				t.Fatalf("nodes = %v issues %v", k.Count, k.Issues)
			}
		}
	}

	get(t, a, "/api/clusters/homelab/overview?namespace=Not_A_NS", 400, nil)
	get(t, a, "/api/clusters/homelab/kinds?namespace=Not_A_NS", 400, nil)
}

func TestKindsHandler(t *testing.T) {
	a, _ := fixture{}.start(t)
	var body struct {
		Kinds []struct {
			Group      string `json:"group"`
			Version    string `json:"version"`
			Resource   string `json:"resource"`
			Kind       string `json:"kind"`
			Namespaced bool   `json:"namespaced"`
			Category   string `json:"category"`
			Count      *int   `json:"count"`
			Issues     *int   `json:"issues"`
		} `json:"kinds"`
	}
	get(t, a, "/api/clusters/homelab/kinds", 200, &body)
	byRes := map[string]int{}
	for i, k := range body.Kinds {
		byRes[k.Group+"/"+k.Resource] = i
	}
	if _, ok := byRes["/events"]; ok {
		t.Fatal("events listed among kinds")
	}
	pods := body.Kinds[byRes["/pods"]]
	if pods.Count == nil || *pods.Count != 3 || pods.Issues == nil || *pods.Issues != 2 || pods.Category != "workloads" {
		t.Fatalf("pods = %+v", pods)
	}
	svc := body.Kinds[byRes["/services"]]
	if svc.Count != nil || svc.Issues != nil {
		t.Fatalf("services count known without a cache: %+v", svc)
	}
	w := body.Kinds[byRes["example.com/widgets"]]
	if w.Category != "custom" || w.Kind != "Widget" {
		t.Fatalf("widgets = %+v", w)
	}
}

type jsonList struct {
	Kind       string `json:"kind"`
	Namespaced bool   `json:"namespaced"`
	Columns    []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	} `json:"columns"`
	Items []struct {
		Name      string            `json:"name"`
		Namespace string            `json:"namespace"`
		Status    jsonStatus        `json:"status"`
		Created   string            `json:"created"`
		Cells     map[string]string `json:"cells"`
		Hint      string            `json:"hint"`
	} `json:"items"`
	Live      bool  `json:"live"`
	Forbidden *bool `json:"forbidden"`
}

func TestListPods(t *testing.T) {
	a, _ := fixture{}.start(t)
	var body jsonList
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?namespace=photo-ml", 200, &body)
	if body.Kind != "Pod" || !body.Namespaced || !body.Live || body.Forbidden != nil {
		t.Fatalf("list header = %+v", body)
	}
	var cols []string
	for _, c := range body.Columns {
		cols = append(cols, c.ID)
	}
	if strings.Join(cols, ",") != "ready,restarts,node,age" {
		t.Fatalf("columns = %v", cols)
	}
	if len(body.Items) != 3 {
		t.Fatalf("items = %d", len(body.Items))
	}
	found := false
	for _, it := range body.Items {
		if it.Name != "trainer-7d9f-abcde" {
			continue
		}
		found = true
		if it.Namespace != "photo-ml" || it.Status.State != "bad" || it.Cells["restarts"] != "14" ||
			it.Cells["node"] != "worker-01" || it.Hint != "14 restarts" || it.Created == "" {
			t.Fatalf("crash-looping item = %+v", it)
		}
	}
	if !found {
		t.Fatal("crash-looping pod not listed")
	}
	// Another namespace is empty; a cluster-scoped kind ignores no namespace.
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?namespace=edge", 200, &body)
	if len(body.Items) != 0 {
		t.Fatalf("edge items = %d", len(body.Items))
	}
	var nodes jsonList
	get(t, a, "/api/clusters/homelab/r/core/v1/nodes", 200, &nodes)
	if nodes.Namespaced || len(nodes.Items) != 1 || nodes.Items[0].Namespace != "" {
		t.Fatalf("nodes = %+v", nodes)
	}
}

func TestListOnDemandSecretsCarryNoValues(t *testing.T) {
	a, _ := fixture{}.start(t)
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/secrets?namespace=photo-ml", 200, nil)
	if strings.Contains(rec.Body.String(), "czNjcjN0") || strings.Contains(rec.Body.String(), testSecretValue) {
		t.Fatalf("secret value in list: %s", rec.Body.String())
	}
	var body jsonList
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets?namespace=photo-ml", 200, &body)
	if len(body.Items) != 1 || body.Items[0].Cells["keys"] != "2" {
		t.Fatalf("secrets = %+v", body)
	}
}

func TestListForbidden(t *testing.T) {
	fx := fixture{prep: func(f fakes) {
		f.dyn.PrependReactor("list", "configmaps", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "configmaps"}, "", errors.New("no"))
		})
	}}
	a, _ := fx.start(t)
	var body jsonList
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/configmaps", 200, &body)
	if body.Forbidden == nil || !*body.Forbidden || body.Items == nil || len(body.Items) != 0 || body.Kind != "ConfigMap" {
		t.Fatalf("forbidden list = %s", rec.Body.String())
	}
}

func TestListErrors(t *testing.T) {
	a, _ := fixture{}.start(t)
	get(t, a, "/api/clusters/nowhere/r/core/v1/pods", 404, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/gadgets", 404, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/pods?namespace=Not_Valid", 400, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/pods/photo-ml/a%2Fb", 400, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/pods/Bad_NS/web-0", 400, nil)
	get(t, a, "/api/clusters/homelab/r/Bad..Group/v1/pods", 400, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/pods/photo-ml/missing", 404, nil)
	get(t, a, "/api/clusters/Bad_Name/overview", 400, nil)
}

type jsonDetail struct {
	Ref     jsonRef        `json:"ref"`
	Status  jsonStatus     `json:"status"`
	Created string         `json:"created"`
	Object  map[string]any `json:"object"`
	Facts   []struct {
		Label string   `json:"label"`
		Value string   `json:"value"`
		Ref   *jsonRef `json:"ref"`
	} `json:"facts"`
	Owners  []jsonRef `json:"owners"`
	Related []struct {
		Rel    string      `json:"rel"`
		Ref    jsonRef     `json:"ref"`
		Status *jsonStatus `json:"status"`
	} `json:"related"`
	Containers []struct {
		Name     string     `json:"name"`
		Init     bool       `json:"init"`
		Image    string     `json:"image"`
		State    jsonStatus `json:"state"`
		Ready    bool       `json:"ready"`
		Restarts int        `json:"restarts"`
	} `json:"containers"`
	Conditions []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
		Good   bool   `json:"good"`
	} `json:"conditions"`
	Events []jsonEvent `json:"events"`
	Secret *struct {
		Keys []struct {
			Name  string `json:"name"`
			Bytes int    `json:"bytes"`
		} `json:"keys"`
		Revealable bool `json:"revealable"`
	} `json:"secret"`
}

func TestDetailPodContainersOwnersRelated(t *testing.T) {
	a, _ := fixture{}.start(t)
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/core/v1/pods/photo-ml/trainer-7d9f-abcde", 200, &d)
	if d.Ref.Kind != "Pod" || d.Ref.Group != "" || d.Ref.Resource != "pods" || d.Ref.Namespace != "photo-ml" ||
		d.Status.State != "bad" || d.Created == "" {
		t.Fatalf("header = %+v %+v", d.Ref, d.Status)
	}
	if len(d.Owners) != 2 || d.Owners[0].Kind != "ReplicaSet" || d.Owners[0].Name != "trainer-7d9f" ||
		d.Owners[0].Resource != "replicasets" || d.Owners[1].Kind != "Deployment" || d.Owners[1].Name != "trainer" {
		t.Fatalf("owners = %+v", d.Owners)
	}
	rel := map[string]string{}
	for _, r := range d.Related {
		rel[r.Ref.Kind+"/"+r.Ref.Name] = r.Rel
	}
	if rel["Node/worker-01"] != "runs-on" || rel["Service/trainer"] != "selected-by" {
		t.Fatalf("related = %+v", d.Related)
	}
	if _, ok := rel["Service/web"]; ok {
		t.Fatal("service not selecting the pod listed as related")
	}
	if rel["PersistentVolumeClaim/datasets"] != "mounts" || rel["Secret/trainer-token"] != "mounts" || rel["ConfigMap/trainer-env"] != "uses" {
		t.Fatalf("related volumes = %+v", d.Related)
	}
	if len(d.Containers) != 1 || d.Containers[0].Restarts != 14 || d.Containers[0].State.Label != "CrashLoopBackOff" {
		t.Fatalf("containers = %+v", d.Containers)
	}
	if len(d.Events) != 3 || d.Events[0].Reason != "Pulled" || d.Events[0].Tone != "unknown" || d.Events[1].Tone != "bad" {
		t.Fatalf("events = %+v", d.Events)
	}
	if d.Conditions == nil || d.Facts == nil {
		t.Fatal("conditions/facts must be arrays")
	}
	if d.Secret != nil {
		t.Fatal("secret block on a pod")
	}
	if _, ok := d.Object["metadata"].(map[string]any)["managedFields"]; ok {
		t.Fatal("managedFields kept")
	}
}

func TestDetailDeploymentAndServiceRelated(t *testing.T) {
	a, _ := fixture{}.start(t)
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/apps/v1/deployments/photo-ml/trainer", 200, &d)
	rel := map[string]string{}
	for _, r := range d.Related {
		rel[r.Ref.Kind+"/"+r.Ref.Name] = r.Rel
	}
	if rel["ReplicaSet/trainer-7d9f"] != "owns" || rel["Pod/trainer-7d9f-abcde"] != "runs" {
		t.Fatalf("deployment related = %+v", d.Related)
	}
	get(t, a, "/api/clusters/homelab/r/core/v1/services/photo-ml/trainer", 200, &d)
	if len(d.Related) != 1 || d.Related[0].Rel != "selects" || d.Related[0].Ref.Name != "trainer-7d9f-abcde" ||
		d.Related[0].Status == nil || d.Related[0].Status.State != "bad" {
		t.Fatalf("service related = %+v", d.Related)
	}
}

func TestDetailServiceReadyEndpoints(t *testing.T) {
	a, _ := fixture{}.start(t)
	var d jsonDetail
	// trainer selects only the crash-looping pod; web selects a ready one.
	get(t, a, "/api/clusters/homelab/r/core/v1/services/photo-ml/trainer", 200, &d)
	if d.Status.State != "warn" || d.Status.Label != "No ready endpoints" || d.Status.Reason != "NoReadyEndpoints" {
		t.Fatalf("trainer status = %+v", d.Status)
	}
	d = jsonDetail{}
	get(t, a, "/api/clusters/homelab/r/core/v1/services/photo-ml/web", 200, &d)
	if d.Status.State != "ok" || d.Status.Label != "Active" {
		t.Fatalf("web status = %+v", d.Status)
	}
	// The rule is detail only: the list does not gather pods.
	var l jsonList
	get(t, a, "/api/clusters/homelab/r/core/v1/services?namespace=photo-ml", 200, &l)
	for _, it := range l.Items {
		if it.Status.State != "ok" {
			t.Fatalf("list item %s = %+v", it.Name, it.Status)
		}
	}
}

func TestDetailSecretRedacted(t *testing.T) {
	a, _ := fixture{}.start(t)
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token", 200, nil)
	body := rec.Body.String()
	if strings.Contains(body, "czNjcjN0") || strings.Contains(body, testSecretValue) {
		t.Fatalf("secret leaked: %s", body)
	}
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token", 200, &d)
	data := d.Object["data"].(map[string]any)
	if data["token"] != "<redacted: 12 bytes>" || data["ca.crt"] != "<redacted: 3 bytes>" {
		t.Fatalf("data = %v", data)
	}
	if d.Secret == nil || d.Secret.Revealable || len(d.Secret.Keys) != 2 ||
		d.Secret.Keys[0].Name != "ca.crt" || d.Secret.Keys[0].Bytes != 3 || d.Secret.Keys[1].Bytes != 12 {
		t.Fatalf("secret block = %+v", d.Secret)
	}
	if ann := d.Object["metadata"].(map[string]any)["annotations"].(map[string]any); ann["team"] != "<redacted: 8 bytes>" {
		t.Fatalf("annotations = %v", ann)
	}
}

func TestRedactSecretData(t *testing.T) {
	obj := map[string]any{
		"apiVersion": "v1", "kind": "Secret",
		"metadata": map[string]any{"name": "trainer-token", "managedFields": []any{map[string]any{"manager": "kubectl"}}},
		"data":     map[string]any{"token": "czNjcjN0LXZhbHVl", "empty": "", "broken": "%%%"},
	}
	redact(obj, "Secret")
	data := obj["data"].(map[string]any)
	if data["token"] != "<redacted: 12 bytes>" || data["empty"] != "<redacted: 0 bytes>" || data["broken"] != "<redacted: 3 bytes>" {
		t.Fatalf("data = %v", data)
	}
	if _, ok := obj["metadata"].(map[string]any)["managedFields"]; ok {
		t.Fatal("managedFields kept")
	}
}

func TestRedactSecretStringDataAndLastApplied(t *testing.T) {
	obj := map[string]any{
		"apiVersion": "v1", "kind": "Secret",
		"metadata": map[string]any{"name": "relay", "annotations": map[string]any{
			"kubectl.kubernetes.io/last-applied-configuration": `{"stringData":{"password":"hunter2-hunter2"}}`,
			"owner": "edge",
		}},
		"stringData": map[string]any{"password": "hunter2-hunter2"},
	}
	redact(obj, "Secret")
	if got := obj["stringData"].(map[string]any)["password"]; got != "<redacted: 15 bytes>" {
		t.Fatalf("stringData = %v", got)
	}
	ann := obj["metadata"].(map[string]any)["annotations"].(map[string]any)
	if ann["kubectl.kubernetes.io/last-applied-configuration"] != "<redacted: 45 bytes>" || ann["owner"] != "<redacted: 4 bytes>" {
		t.Fatalf("annotations = %v", ann)
	}
	// Non-secrets keep their data but lose managedFields.
	cm := map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"managedFields": []any{}}, "data": map[string]any{"k": "v"}}
	redact(cm, "ConfigMap")
	if cm["data"].(map[string]any)["k"] != "v" {
		t.Fatal("configmap data redacted")
	}
	if _, ok := cm["metadata"].(map[string]any)["managedFields"]; ok {
		t.Fatal("configmap managedFields kept")
	}
}

// Any tool can write a Secret's value, or a copy of the whole Secret, in an
// annotation of its own: only the ones known to be harmless keep their value.
func TestRedactSecretAnnotations(t *testing.T) {
	ann := map[string]any{
		"kubectl.kubernetes.io/last-applied-configuration": `{"data":{"password":"aHVudGVyMg=="}}`,
		"objectset.rio.cattle.io/applied":                  "H4sIAAAA", // k3s, Rancher: base64 of gzip
		"tool.example.com/token":                           "hunter2",
		"tool.example.com/odd":                             7,
		"kubernetes.io/service-account.name":               "relay",
		"meta.helm.sh/release-name":                        "relay",
	}
	redact(map[string]any{"kind": "Secret", "metadata": map[string]any{"name": "relay", "annotations": ann}}, "Secret")
	want := map[string]any{
		"kubectl.kubernetes.io/last-applied-configuration": "<redacted: 36 bytes>",
		"objectset.rio.cattle.io/applied":                  "<redacted: 8 bytes>",
		"tool.example.com/token":                           "<redacted: 7 bytes>",
		"tool.example.com/odd":                             "<redacted>",
		"kubernetes.io/service-account.name":               "relay",
		"meta.helm.sh/release-name":                        "relay",
	}
	if !maps.Equal(ann, want) {
		t.Fatalf("annotations = %v\nwant %v", ann, want)
	}
	odd := map[string]any{"kind": "Secret", "metadata": map[string]any{"annotations": "hunter2"}}
	redact(odd, "Secret")
	if got := odd["metadata"].(map[string]any)["annotations"]; got != "<redacted>" {
		t.Errorf("annotations that are no map = %v", got)
	}
	// Any other kind keeps its annotations.
	cm := map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"annotations": map[string]any{"owner": "edge"}}}
	redact(cm, "ConfigMap")
	if got := cm["metadata"].(map[string]any)["annotations"].(map[string]any)["owner"]; got != "edge" {
		t.Errorf("a ConfigMap's annotation = %v", got)
	}
}

func TestRedactSecretWithoutKindField(t *testing.T) {
	obj := map[string]any{
		"metadata": map[string]any{"name": "relay", "annotations": map[string]any{"owner": "edge"}},
		"data":     map[string]any{"token": "czNjcjN0LXZhbHVl"},
	}
	redact(obj, "Secret")
	if got := obj["data"].(map[string]any)["token"]; got != "<redacted: 12 bytes>" {
		t.Fatalf("data = %v", got)
	}
	if got := obj["metadata"].(map[string]any)["annotations"].(map[string]any)["owner"]; got != "<redacted: 4 bytes>" {
		t.Fatalf("annotation = %v", got)
	}
	// The object's own field is enough too.
	own := map[string]any{"kind": "Secret", "data": map[string]any{"k": "dg=="}}
	redact(own, "")
	if own["data"].(map[string]any)["k"] != "<redacted: 1 bytes>" {
		t.Fatalf("own kind = %v", own["data"])
	}
}

func TestRevealDisabledByDefault(t *testing.T) {
	a, _ := fixture{}.start(t)
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token/reveal?key=token", 403, nil)
	if strings.Contains(rec.Body.String(), testSecretValue) {
		t.Fatal("value in 403 body")
	}
}

func TestRevealEnabled(t *testing.T) {
	a, _ := fixture{reveal: true}.start(t)
	var body struct {
		Value string `json:"value"`
	}
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token/reveal?key=token", 200, &body)
	if body.Value != testSecretValue {
		t.Fatalf("value = %q", body.Value)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token/reveal?key=missing", 404, nil)
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token/reveal", 400, nil)
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token", 200, &d)
	if d.Secret == nil || !d.Secret.Revealable {
		t.Fatalf("secret block = %+v", d.Secret)
	}
}

func TestLogsPrevious(t *testing.T) {
	var got *corev1.PodLogOptions
	fx := fixture{prep: func(f fakes) {
		f.kube.PrependReactor("get", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
			ga, ok := action.(k8stesting.GenericAction)
			if !ok || action.GetSubresource() != "log" {
				return false, nil, nil
			}
			got = ga.GetValue().(*corev1.PodLogOptions)
			return true, &runtime.Unknown{Raw: []byte(
				"2026-11-22T10:00:00.123456789Z loading model\n" +
					"2026-11-22T10:00:01.5Z panic: out of memory\n")}, nil
		})
	}}
	a, _ := fx.start(t)
	var body struct {
		Lines []struct {
			TS   string `json:"ts"`
			Text string `json:"text"`
		} `json:"lines"`
		Truncated bool `json:"truncated"`
	}
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?previous=1", 200, &body)
	if got == nil || !got.Previous || got.TailLines == nil || *got.TailLines != 500 || !got.Timestamps ||
		got.Container != "trainer" || got.LimitBytes != nil {
		// LimitBytes with a tail would cut the newest lines: the kubelet
		// reads forward from the start of the tail.
		t.Fatalf("options = %+v", got)
	}
	if len(body.Lines) != 2 || body.Lines[0].TS != "2026-11-22T10:00:00.123456789Z" || body.Lines[0].Text != "loading model" ||
		body.Lines[1].Text != "panic: out of memory" || body.Truncated {
		t.Fatalf("lines = %+v", body)
	}
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?tail=2", 200, &body)
	if *got.TailLines != 2 || got.Previous || body.Truncated || len(body.Lines) != 2 {
		t.Fatalf("tail=2 of 2 lines: options %+v, body %+v", got, body)
	}
	// The fake ignores TailLines: more lines than asked keep the newest.
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?tail=1", 200, &body)
	if !body.Truncated || len(body.Lines) != 1 || body.Lines[0].Text != "panic: out of memory" {
		t.Fatalf("tail=1: %+v", body)
	}
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?tail=99999", 200, &body)
	if *got.TailLines != 5000 {
		t.Fatalf("tail capped at %d", *got.TailLines)
	}
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?container=bad_name", 400, nil)
	get(t, a, "/api/clusters/homelab/logs/photo-ml/trainer-7d9f-abcde?container=sidecar", 404, nil)
	get(t, a, "/api/clusters/homelab/logs/photo-ml/nobody", 404, nil)
}

func TestLogStream(t *testing.T) {
	var got *corev1.PodLogOptions
	fx := fixture{prep: func(f fakes) {
		f.kube.PrependReactor("get", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
			ga, ok := action.(k8stesting.GenericAction)
			if !ok || action.GetSubresource() != "log" {
				return false, nil, nil
			}
			got = ga.GetValue().(*corev1.PodLogOptions)
			return true, &runtime.Unknown{Raw: []byte("2026-11-22T10:00:00Z serving on :8080\r\nno timestamp here\n")}, nil
		})
	}}
	a, _ := fx.start(t)
	srv := httptest.NewServer(a)
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/api/clusters/homelab/logs/photo-ml/web-0/stream?container=web")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	events := readSSE(t, resp.Body)
	var lines []LogLine
	for {
		ev, ok := next(t, events, 2*time.Second)
		if !ok {
			t.Fatal("stream did not end")
		}
		if ev.Event == "end" {
			break
		}
		if ev.Event == "line" {
			var l LogLine
			if err := json.Unmarshal([]byte(ev.Data), &l); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, l)
		}
	}
	if !got.Follow || got.Container != "web" || !got.Timestamps || got.TailLines == nil || *got.TailLines != 0 {
		t.Fatalf("options = %+v", got)
	}
	if len(lines) != 2 || lines[0] != (LogLine{TS: "2026-11-22T10:00:00Z", Text: "serving on :8080"}) ||
		lines[1] != (LogLine{Text: "no timestamp here"}) {
		t.Fatalf("lines = %+v", lines)
	}
}

func TestAttentionWorstFirst(t *testing.T) {
	a, _ := fixture{}.start(t)
	var body struct {
		Items []struct {
			Cluster string     `json:"cluster"`
			Ref     jsonRef    `json:"ref"`
			Status  jsonStatus `json:"status"`
			Since   string     `json:"since"`
		} `json:"items"`
		Unreachable []struct {
			Cluster string `json:"cluster"`
		} `json:"unreachable"`
	}
	get(t, a, "/api/attention", 200, &body)
	var got []string
	for _, it := range body.Items {
		got = append(got, it.Status.State+":"+it.Ref.Kind+"/"+it.Ref.Name)
	}
	want := "bad:Pod/trainer-7d9f-abcde,bad:Deployment/trainer,warn:Pod/indexer-0,warn:Node/worker-01"
	if strings.Join(got, ",") != want {
		t.Fatalf("attention = %v\nwant %s", got, want)
	}
	if body.Items[0].Cluster != "homelab" || body.Items[0].Since == "" || body.Unreachable == nil || len(body.Unreachable) != 0 {
		t.Fatalf("attention = %+v", body)
	}
}

func TestAttentionSkipsFreshPendingPods(t *testing.T) {
	fresh := pendingPod()
	fresh.Name, fresh.CreationTimestamp = "fresh-0", ago(20*time.Second)
	a, _ := fixture{kube: []runtime.Object{fresh}}.start(t)
	var body struct {
		Items []any `json:"items"`
	}
	get(t, a, "/api/attention", 200, &body)
	if len(body.Items) != 0 {
		t.Fatalf("items = %+v", body.Items)
	}
}

func TestEventsCapped(t *testing.T) {
	var objs []runtime.Object
	for i := range 400 {
		typ := "Normal"
		if i%2 == 0 {
			typ = "Warning"
		}
		objs = append(objs, event(fmt.Sprintf("ev-%03d", i), typ, "Reason", trainerRef, time.Duration(i+1)*time.Minute))
	}
	a, _ := fixture{kube: objs}.start(t)
	var body struct {
		Events []jsonEvent `json:"events"`
	}
	get(t, a, "/api/events", 200, &body)
	if len(body.Events) != 300 {
		t.Fatalf("events = %d, want 300", len(body.Events))
	}
	for i := 1; i < len(body.Events); i++ {
		if body.Events[i].LastSeen > body.Events[i-1].LastSeen {
			t.Fatalf("not newest first at %d", i)
		}
	}
	tone := map[string]string{"Normal": "unknown", "Warning": "warn"}
	for _, e := range body.Events {
		if e.Tone != tone[e.Type] {
			t.Fatalf("%s %s tone = %q", e.Type, e.Reason, e.Tone)
		}
	}
	get(t, a, "/api/events?type=Warning&cluster=homelab", 200, &body)
	if len(body.Events) != 200 {
		t.Fatalf("warnings = %d, want 200", len(body.Events))
	}
	for _, e := range body.Events {
		if e.Type != "Warning" {
			t.Fatalf("type = %s", e.Type)
		}
	}
	get(t, a, "/api/events?cluster=nowhere", 404, nil)
	get(t, a, "/api/events?type=bogus", 400, nil)
}

func TestSearch(t *testing.T) {
	var many []runtime.Object
	for i := range 60 {
		p := runningPod()
		p.Name, p.UID = fmt.Sprintf("batch-%02d", i), ""
		many = append(many, p)
	}
	edge := newCluster(t, "edge-pi", append(many, crashPod()), []runtime.Object{}, nil)
	a, _ := fixture{extra: []*cluster.Cluster{edge}}.start(t)
	type results struct {
		Results []struct {
			Cluster string     `json:"cluster"`
			Ref     jsonRef    `json:"ref"`
			Status  jsonStatus `json:"status"`
		} `json:"results"`
	}
	var body results
	get(t, a, "/api/search?q=TRAINER", 200, &body)
	got := map[string]bool{}
	for _, r := range body.Results {
		got[r.Cluster+"/"+r.Ref.Kind+"/"+r.Ref.Name] = true
	}
	for _, want := range []string{"homelab/Pod/trainer-7d9f-abcde", "edge-pi/Pod/trainer-7d9f-abcde", "homelab/Deployment/trainer"} {
		if !got[want] {
			t.Fatalf("missing %s in %v", want, got)
		}
	}
	if len(body.Results) != 3 {
		t.Fatalf("results = %v", got)
	}
	// The exact name match comes first.
	if body.Results[0].Ref.Name != "trainer" {
		t.Fatalf("first result = %+v", body.Results[0])
	}
	body = results{}
	get(t, a, "/api/search?q=batch", 200, &body)
	if len(body.Results) != 50 {
		t.Fatalf("batch results = %d, want 50", len(body.Results))
	}
	body = results{}
	get(t, a, "/api/search?q=photo", 200, &body)
	if len(body.Results) != 1 || body.Results[0].Ref.Kind != "Namespace" || body.Results[0].Ref.Namespace != "" {
		t.Fatalf("namespace search = %+v", body.Results)
	}
	body = results{}
	get(t, a, "/api/search?q=worker", 200, &body)
	if len(body.Results) != 1 || body.Results[0].Ref.Kind != "Node" || body.Results[0].Status.State != "warn" {
		t.Fatalf("node search = %+v", body.Results)
	}
	body = results{}
	get(t, a, "/api/search?q=", 200, &body)
	if body.Results == nil || len(body.Results) != 0 {
		t.Fatalf("empty query = %+v", body.Results)
	}
}

// sseEvent is one parsed server-sent event; comment lines have Event "".
type sseEvent struct{ Event, Data, Comment string }

func readSSE(t *testing.T, r io.Reader) <-chan sseEvent {
	out := make(chan sseEvent, 64)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(r)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev != (sseEvent{}) {
					out <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, ":"):
				ev.Comment = strings.TrimSpace(line[1:])
			case strings.HasPrefix(line, "event: "):
				ev.Event = line[len("event: "):]
			case strings.HasPrefix(line, "data: "):
				ev.Data = line[len("data: "):]
			}
		}
	}()
	return out
}

func next(t *testing.T, ch <-chan sseEvent, d time.Duration) (sseEvent, bool) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		return ev, ok
	case <-time.After(d):
		return sseEvent{}, false
	}
}

func TestStreamSendsInvalidations(t *testing.T) {
	c := newCluster(t, "homelab", nil, nil, nil)
	m := cluster.NewManagerForTest(c) // not started: nothing else publishes
	a := newAPI(m, config.SecretsConfig{}, slog.New(slog.DiscardHandler))
	a.debounce = 150 * time.Millisecond
	a.heartbeat = time.Hour
	srv := httptest.NewServer(a)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/stream", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers = %v", resp.Header)
	}
	events := readSSE(t, resp.Body)
	if ev, ok := next(t, events, 2*time.Second); !ok || ev.Comment == "" {
		t.Fatalf("no opening comment: %+v", ev)
	}

	pods := schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	deploys := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	bus := m.Bus()
	for range 3 {
		bus.Publish(cluster.Change{Cluster: "homelab", GVR: pods, Namespace: "photo-ml"})
		bus.Publish(cluster.Change{Cluster: "homelab", Summary: true})
	}
	bus.Publish(cluster.Change{Cluster: "homelab", GVR: deploys, Namespace: "photo-ml"})
	bus.Publish(cluster.Change{Images: true})
	bus.Publish(cluster.Change{Images: true})

	var clusters, images int
	changed := map[string]int{}
	for {
		ev, ok := next(t, events, 600*time.Millisecond)
		if !ok {
			break
		}
		switch ev.Event {
		case "clusters":
			clusters++
		case "images":
			images++
		case "changed":
			var p struct{ Cluster, Group, Version, Resource, Namespace string }
			if err := json.Unmarshal([]byte(ev.Data), &p); err != nil {
				t.Fatalf("changed data %q: %v", ev.Data, err)
			}
			if p.Cluster != "homelab" || p.Version != "v1" || p.Namespace != "photo-ml" {
				t.Fatalf("changed = %+v", p)
			}
			changed[p.Group+"/"+p.Resource]++
		}
	}
	if clusters != 1 || images != 1 || changed["/pods"] != 1 || changed["apps/deployments"] != 1 || len(changed) != 2 {
		t.Fatalf("clusters = %d, images = %d, changed = %v (want one of each)", clusters, images, changed)
	}

	// A later change opens a new window.
	bus.Publish(cluster.Change{Cluster: "homelab", GVR: pods, Namespace: "edge"})
	ev, ok := next(t, events, 2*time.Second)
	if !ok || ev.Event != "changed" || !strings.Contains(ev.Data, `"namespace":"edge"`) {
		t.Fatalf("second window = %+v", ev)
	}
	// ... carrying only what changed since the first one.
	if ev, ok := next(t, events, 400*time.Millisecond); ok {
		t.Fatalf("unexpected event after the second window: %+v", ev)
	}
}

func TestStreamHeartbeatAndDisconnect(t *testing.T) {
	c := newCluster(t, "homelab", nil, nil, nil)
	m := cluster.NewManagerForTest(c)
	a := newAPI(m, config.SecretsConfig{}, slog.New(slog.DiscardHandler))
	a.heartbeat = 50 * time.Millisecond
	srv := httptest.NewServer(a)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/stream", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events := readSSE(t, resp.Body)
	next(t, events, time.Second) // opening comment
	if ev, ok := next(t, events, time.Second); !ok || ev.Comment != "ping" {
		t.Fatalf("heartbeat = %+v", ev)
	}
	cancel()
	// The handler unsubscribes on disconnect: publishing must not block or
	// leak, and the subscriber count drops back to zero.
	waitFor(t, 2*time.Second, "unsubscribe", func() bool { return a.streams.Load() == 0 })
}

func TestValidRef(t *testing.T) {
	ok := Ref{Group: "apps", Version: "v1", Resource: "replicasets", Kind: "ReplicaSet", Namespace: "media", Name: "web-7d9f"}
	if !validRef(ok) {
		t.Fatalf("validRef(%+v) = false, want true", ok)
	}
	core := Ref{Version: "v1", Resource: "nodes", Name: "edge-pi-01"}
	if !validRef(core) {
		t.Fatalf("validRef(%+v) = false, want true", core)
	}
	for name, mut := range map[string]func(*Ref){
		"group with a slash":    func(r *Ref) { r.Group = "apps/../x" },
		"version with a slash":  func(r *Ref) { r.Version = "v1/x" },
		"empty version":         func(r *Ref) { r.Version = "" },
		"resource with a slash": func(r *Ref) { r.Resource = "pods/exec" },
		"empty resource":        func(r *Ref) { r.Resource = "" },
		"upper-case namespace":  func(r *Ref) { r.Namespace = "Media" },
		"dot-dot name":          func(r *Ref) { r.Name = ".." },
		"name with a slash":     func(r *Ref) { r.Name = "a/b" },
	} {
		r := ok
		mut(&r)
		if validRef(r) {
			t.Errorf("%s: validRef(%+v) = true, want false", name, r)
		}
	}
}

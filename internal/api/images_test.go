// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/registry"
	"github.com/amaze-labs/MazeKC/internal/status"
)

// The images, registries and dates below are invented.

var imgNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func imgDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func sha(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func podTemplate(containers ...corev1.Container) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: containers}}
}

func imagesKube() []runtime.Object {
	web := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "ingress", Name: "gateway"},
		Spec: appsv1.DeploymentSpec{Template: podTemplate(corev1.Container{Name: "traefik", Image: "mirror-hub.example.com/traefik:v3.5.2"})}}
	webPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ingress", Name: "gateway-6c9f7d8b5-x2kqp",
			Labels:          map[string]string{appsv1.DefaultDeploymentUniqueLabelKey: "6c9f7d8b5"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "gateway-6c9f7d8b5", Controller: new(true)}}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "traefik", Image: "mirror-hub.example.com/traefik:v3.5.2"}}},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "traefik",
			ImageID: "mirror-hub.example.com/library/traefik@" + sha("1")}}},
	}
	db := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "postgres-main"},
		Spec: appsv1.StatefulSetSpec{Template: podTemplate(corev1.Container{Name: "postgres", Image: "postgres:16.4"})}}
	backup := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Namespace: "db", Name: "backup"},
		Spec: batchv1.CronJobSpec{JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{Template: podTemplate(
			corev1.Container{Name: "probe", Image: "ghcr.io/example/httpbin@" + sha("2")})}}}}
	debug := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "media", Name: "debug"},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "init", Image: "registry.example.com/team/photo-ml:2.4.1"}},
			Containers:     []corev1.Container{{Name: "main", Image: "registry.example.com/team/photo-ml:2.4.1"}},
		}}
	lan := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "media", Name: "thumbnailer"},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: "registry.example.com/team/thumbnailer:1.2"}}},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "main",
			ImageID: "registry.example.com/team/thumbnailer@" + sha("3")}}}}
	return []runtime.Object{web, webPod, db, backup, debug, lan}
}

func imagesEdgeKube() []runtime.Object {
	return []runtime.Object{&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "apps", Name: "recipes-db"},
		Spec: appsv1.DeploymentSpec{Template: podTemplate(corev1.Container{Name: "db", Image: "docker.io/library/postgres:17.6"})}}}
}

func imagesInfos() []*registry.Info {
	return []*registry.Info{
		{Repo: "docker.io/library/postgres", ReadAt: imgNow.Add(-12 * time.Minute),
			Tags: []string{"16.4", "16.10", "16.11", "17.6", "17.7"},
			ByTag: map[string]registry.Dated{
				"16.4": {Released: imgDay(2025, 10, 2)}, "16.11": {Released: imgDay(2026, 12, 12)},
				"16.10": {Released: imgDay(2026, 11, 11)}, "17.6": {Released: imgDay(2026, 11, 11)}, "17.7": {Released: imgDay(2026, 12, 12)},
			}},
		{Repo: "docker.io/library/traefik", ReadAt: imgNow.Add(-time.Hour), Tags: []string{"v3.5.2", "v3.6.4"},
			ByTag: map[string]registry.Dated{"v3.5.2": {Released: imgDay(2026, 10, 2)}, "v3.6.4": {Released: imgDay(2026, 12, 9)}}},
		{Repo: "ghcr.io/example/httpbin", ReadAt: imgNow.Add(-time.Hour),
			ByTag: map[string]registry.Dated{}, ByDigest: map[string]time.Time{sha("2"): imgDay(2018, 3, 1)}},
		{Repo: "registry.example.com/team/photo-ml", ReadAt: imgNow.Add(-time.Hour), Err: registry.ErrLogin.Error()},
	}
}

func imagesAPI(t *testing.T) *API {
	t.Helper()
	edge := newCluster(t, "edge-pi", imagesEdgeKube(), nil, nil)
	a, _ := fixture{kube: imagesKube(), extra: []*cluster.Cluster{edge}}.start(t)
	a.images = registry.NewForTest(registry.Config{Enabled: true, Mirrors: []registry.Mirror{{Host: "mirror-hub.example.com", Upstream: "docker.io"}}},
		imagesInfos()...)
	a.now = func() time.Time { return imgNow }
	return a
}

func TestImagesList(t *testing.T) {
	a := imagesAPI(t)
	var out Images
	get(t, a, "/api/images", 200, &out)

	var order []string
	for _, r := range out.Images {
		order = append(order, r.Name)
	}
	// Oldest release in use first; no date last.
	if strings.Join(order, ",") != "httpbin,postgres,traefik,photo-ml,thumbnailer" {
		t.Fatalf("order = %v", order)
	}
	if !out.Lookups || out.ReadAt != "2026-12-15T11:00:00Z" {
		t.Errorf("lookups %v readAt %q", out.Lookups, out.ReadAt)
	}
	s := out.Summary
	if s.Total != 5 || s.Bad != 3 || s.Unknown != 2 || s.Newer != 2 || s.Unmaintained != 1 {
		t.Errorf("summary = %+v", s)
	}
	if len(out.Clusters) != 2 || out.Clusters[0].Name != "homelab" || out.Clusters[0].Images != 5 || out.Clusters[1].Images != 1 || !out.Clusters[1].Selected {
		t.Errorf("clusters = %+v", out.Clusters)
	}

	row := func(name string) ImageRow {
		for _, r := range out.Images {
			if r.Name == name {
				return r
			}
		}
		t.Fatalf("no row %s", name)
		return ImageRow{}
	}
	pg := row("postgres")
	if pg.InUse.Tag != "16.4" || pg.InUse.Released != "2025-10-02T00:00:00Z" || pg.OtherTags != 1 {
		t.Errorf("postgres in use = %+v (+%d)", pg.InUse, pg.OtherTags)
	}
	if pg.Status.State != status.Bad || pg.Status.Label != "14 mo" {
		t.Errorf("postgres status = %+v", pg.Status)
	}
	if pg.Newest == nil || pg.Newest.Tag != "17.7" || pg.InLine == nil || pg.InLine.Tag != "16.11" || pg.UpToDate {
		t.Errorf("postgres upgrades = %+v %+v %v", pg.Newest, pg.InLine, pg.UpToDate)
	}
	if strings.Join(pg.Clusters, ",") != "homelab,edge-pi" || pg.Workloads != 2 || pg.Kinds["StatefulSet"] != 1 || pg.Kinds["Deployment"] != 1 {
		t.Errorf("postgres where = %v %d %v", pg.Clusters, pg.Workloads, pg.Kinds)
	}

	tr := row("traefik")
	if tr.Repo != "docker.io/library/traefik" || tr.Via != "mirror-hub.example.com" || tr.Status.Label != "74 d" {
		t.Errorf("traefik = %+v", tr)
	}
	// The Deployment and its pod are one workload.
	if tr.Workloads != 1 || tr.Kinds["Deployment"] != 1 {
		t.Errorf("traefik workloads = %d %v", tr.Workloads, tr.Kinds)
	}

	hb := row("httpbin")
	if hb.InUse.Tag != "@"+strings.Repeat("2", 12) || hb.Status.Label != "8 yr" || !hb.Unmaintained || hb.Newest != nil {
		t.Errorf("httpbin = %+v", hb)
	}
	if hb.Kinds["CronJob"] != 1 {
		t.Errorf("a CronJob's image counts under the CronJob: %v", hb.Kinds)
	}

	pm := row("photo-ml")
	if pm.Status.State != status.Unknown || pm.Error != registry.ErrLogin.Error() || pm.Kinds["Pod"] != 1 || pm.Workloads != 1 {
		t.Errorf("photo-ml = %+v", pm)
	}
}

func TestImagesClusterFilter(t *testing.T) {
	a := imagesAPI(t)
	var out Images
	get(t, a, "/api/images?clusters=edge-pi,gone-cluster", 200, &out)
	if len(out.Images) != 1 || out.Images[0].Name != "postgres" {
		t.Fatalf("images = %+v", out.Images)
	}
	pg := out.Images[0]
	if pg.InUse.Tag != "17.6" || pg.Status.State != status.Warn || pg.Newest == nil || pg.Newest.Tag != "17.7" || pg.InLine != nil {
		t.Errorf("postgres on edge-pi = %+v", pg)
	}
	if out.Clusters[0].Selected || !out.Clusters[1].Selected || out.Clusters[0].Images != 5 {
		t.Errorf("the filter lists every cluster, with its own count: %+v", out.Clusters)
	}
	var none Images
	get(t, a, "/api/images?clusters=", 200, &none)
	if len(none.Images) != 0 || none.Summary.Total != 0 {
		t.Errorf("an empty filter picks nothing: %+v", none.Summary)
	}
	get(t, a, "/api/images?clusters=Bad_Name", 400, nil)
}

func TestImageDetail(t *testing.T) {
	a := imagesAPI(t)
	var d ImageDetail
	get(t, a, "/api/images/detail?repo=docker.io/library/postgres", 200, &d)
	if d.Image.Name != "postgres" || len(d.Uses) != 2 {
		t.Fatalf("detail = %+v", d)
	}
	if u := d.Uses[0]; u.Cluster != "homelab" || u.Ref.Kind != "StatefulSet" || u.Tag != "16.4" || u.Status.Label != "14 mo" {
		t.Errorf("oldest use first: %+v", u)
	}
	var tags []string
	for _, r := range d.Releases {
		tags = append(tags, r.Tag)
	}
	// Newest first; 17.7 and 16.11 share a date and sort by tag.
	if strings.Join(tags, ",") != "17.7,16.11,17.6,16.10,16.4" {
		t.Errorf("releases = %v", tags)
	}
	for _, r := range d.Releases {
		switch r.Tag {
		case "17.7":
			if !r.Newest {
				t.Error("17.7 is the newest")
			}
		case "16.11":
			if !r.InLine {
				t.Error("16.11 is the newest in line")
			}
		case "16.4":
			if strings.Join(r.InUse, ",") != "homelab" {
				t.Errorf("16.4 in use on %v", r.InUse)
			}
		}
	}
	if d.MoreReleases != 0 || d.NextCheck != "2026-12-15T17:48:00Z" {
		t.Errorf("more %d next %q", d.MoreReleases, d.NextCheck)
	}

	get(t, a, "/api/images/detail?repo=docker.io/library/postgres&clusters=edge-pi", 200, &d)
	if len(d.Uses) != 1 || d.Uses[0].Tag != "17.6" {
		t.Errorf("filtered uses = %+v", d.Uses)
	}
	get(t, a, "/api/images/detail?repo=docker.io/library/nothing", 404, nil)
	get(t, a, "/api/images/detail?repo=https://evil.example.com/x", 400, nil)
	get(t, a, "/api/images/detail", 400, nil)
}

func TestImagesWithoutLookups(t *testing.T) {
	a := imagesAPI(t)
	a.images = registry.NewForTest(registry.Config{Enabled: false})
	var out Images
	get(t, a, "/api/images", 200, &out)
	if out.Lookups || out.Summary.Unknown != 5 {
		t.Fatalf("lookups %v summary %+v", out.Lookups, out.Summary)
	}
	for _, r := range out.Images {
		if r.Error != "Registry lookups are off" || r.Status.Label != "?" {
			t.Errorf("row %+v", r)
		}
	}
	// No service at all reads the same.
	a.images = nil
	get(t, a, "/api/images", 200, &out)
	if out.Lookups || len(out.Images) != 5 {
		t.Errorf("nil service: %+v", out)
	}
}

func TestImageWants(t *testing.T) {
	a := imagesAPI(t)
	wants := ImageWants(a.m, a.images)
	byRepo := map[string]registry.Want{}
	for _, w := range wants {
		byRepo[w.Ref.Repo()] = w
	}
	if len(byRepo) != 5 {
		t.Fatalf("wants = %+v", wants)
	}
	if !byRepo["registry.example.com/team/thumbnailer"].Pulled {
		t.Error("a running pod's image pulled from its own host makes the host trusted")
	}
	pg := byRepo["docker.io/library/postgres"]
	if strings.Join(pg.Tags, ",") != "16.4,17.6" && strings.Join(pg.Tags, ",") != "17.6,16.4" {
		t.Errorf("postgres tags %v", pg.Tags)
	}
	// A versioned tag is dated by tag: its digest is not asked.
	if tr := byRepo["docker.io/library/traefik"]; len(tr.Digests) != 0 || tr.Ref.Tag != "" {
		t.Errorf("traefik want %+v", tr)
	}
	if hb := byRepo["ghcr.io/example/httpbin"]; len(hb.Digests) != 1 || hb.Digests[0] != sha("2") || len(hb.Tags) != 0 {
		t.Errorf("httpbin want %+v", hb)
	}
	// Trust needs a pod that holds the image, pulled straight from the host.
	if byRepo["docker.io/library/traefik"].Pulled {
		t.Error("an image pulled through a mirror must not vouch for its upstream")
	}
	if byRepo["registry.example.com/team/photo-ml"].Pulled || byRepo["docker.io/library/postgres"].Pulled {
		t.Error("an image no pod reports (no imageID) is not pulled")
	}
}

func TestImagePinnedByDigestAlone(t *testing.T) {
	for _, c := range []struct {
		name     string
		newest   registry.Dated
		upToDate bool
		newer    bool
	}{
		{"the newest release itself", registry.Dated{Digest: sha("2"), Released: imgDay(2026, 12, 1)}, true, false},
		{"one platform of the newest", registry.Dated{Digest: sha("8"), Released: imgDay(2026, 12, 1).Add(time.Hour)}, false, false},
		{"an older release", registry.Dated{Digest: sha("9"), Released: imgDay(2026, 12, 12)}, false, true},
		{"newest without a date", registry.Dated{Digest: sha("9")}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := imagesAPI(t)
			a.images = registry.NewForTest(registry.Config{Enabled: true}, &registry.Info{Repo: "ghcr.io/example/httpbin", ReadAt: imgNow,
				Tags: []string{"1.0", "2.0"}, ByTag: map[string]registry.Dated{"2.0": c.newest},
				ByDigest: map[string]time.Time{sha("2"): imgDay(2026, 12, 1)}})
			var d ImageDetail
			get(t, a, "/api/images/detail?repo=ghcr.io/example/httpbin", 200, &d)
			if d.Image.UpToDate != c.upToDate || (d.Image.Newest != nil) != c.newer {
				t.Errorf("up to date %v, newest %+v", d.Image.UpToDate, d.Image.Newest)
			}
		})
	}
}

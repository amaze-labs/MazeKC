// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"strings"
	"testing"
)

func TestParseRef(t *testing.T) {
	d := "sha256:" + strings.Repeat("a", 64)
	cases := []struct {
		in   string
		want Ref
	}{
		{"postgres", Ref{Host: "docker.io", Path: "library/postgres", Tag: "latest"}},
		{"postgres:16.4", Ref{Host: "docker.io", Path: "library/postgres", Tag: "16.4"}},
		{"grafana/grafana:12.2.1", Ref{Host: "docker.io", Path: "grafana/grafana", Tag: "12.2.1"}},
		{"docker.io/library/redis:8.4.0-alpine", Ref{Host: "docker.io", Path: "library/redis", Tag: "8.4.0-alpine"}},
		{"index.docker.io/traefik:v3.5.2", Ref{Host: "docker.io", Path: "library/traefik", Tag: "v3.5.2"}},
		{"ghcr.io/amaze-labs/mazekc:0.9.0", Ref{Host: "ghcr.io", Path: "amaze-labs/mazekc", Tag: "0.9.0"}},
		{"registry.example.com:5000/team/photo-ml:2.4.1", Ref{Host: "registry.example.com:5000", Path: "team/photo-ml", Tag: "2.4.1"}},
		{"localhost/dev-image", Ref{Host: "localhost", Path: "dev-image", Tag: "latest"}},
		{"quay.io/prometheus/node-exporter@" + d, Ref{Host: "quay.io", Path: "prometheus/node-exporter", Digest: d}},
		{"nginx:1.29@" + d, Ref{Host: "docker.io", Path: "library/nginx", Tag: "1.29", Digest: d}},
		{"Registry.Example.com/app:1", Ref{Host: "registry.example.com", Path: "app", Tag: "1"}},
	}
	for _, c := range cases {
		got, ok := ParseRef(c.in)
		if !ok || got != c.want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "has space", "UPPER/Case", "nginx:", "nginx@sha256:short", "a//b", "../x", "x:-tag"} {
		if r, ok := ParseRef(bad); ok {
			t.Errorf("ParseRef(%q) = %+v, want rejected", bad, r)
		}
	}
}

func TestRefNameAndRepo(t *testing.T) {
	r, _ := ParseRef("quay.io/prometheus/node-exporter:v1.8.2")
	if r.Repo() != "quay.io/prometheus/node-exporter" || r.Name() != "node-exporter" {
		t.Errorf("Repo %q Name %q", r.Repo(), r.Name())
	}
}

func TestDigestOf(t *testing.T) {
	d := "sha256:" + strings.Repeat("b", 64)
	cases := map[string]string{
		"docker.io/library/redis@" + d: d,
		"docker-pullable://redis@" + d: d,
		d:                              "",
		"":                             "",
		"docker.io/library/redis@sha256:tooshort":      "",
		"ghcr.io/x/y@" + d + "@sha256:" + "not-a-hash": "",
	}
	for in, want := range cases {
		if got := DigestOf(in); got != want {
			t.Errorf("DigestOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	mirrors := []Mirror{
		{Host: "mirror-ghcr.example.com", Upstream: "ghcr.io"},
		{Host: "mirror-hub.example.com", Upstream: "docker.io"},
		{Host: "harbor.example.com", Upstream: "docker.io", Prefix: "dockerhub"},
	}
	cases := []struct {
		in, repo, via string
	}{
		{"mirror-ghcr.example.com/amaze-labs/mazekc:0.9.0", "ghcr.io/amaze-labs/mazekc", "mirror-ghcr.example.com"},
		{"mirror-hub.example.com/library/postgres:16.4", "docker.io/library/postgres", "mirror-hub.example.com"},
		{"mirror-hub.example.com/postgres:16.4", "docker.io/library/postgres", "mirror-hub.example.com"},
		{"harbor.example.com/dockerhub/grafana/grafana:12.3.0", "docker.io/grafana/grafana", "harbor.example.com"},
		{"harbor.example.com/team/app:1.0", "harbor.example.com/team/app", ""},
		{"ghcr.io/amaze-labs/mazekc:0.9.0", "ghcr.io/amaze-labs/mazekc", ""},
	}
	for _, c := range cases {
		r, ok := ParseRef(c.in)
		if !ok {
			t.Fatalf("ParseRef(%q) failed", c.in)
		}
		got, via := Resolve(r, mirrors)
		if got.Repo() != c.repo || via != c.via {
			t.Errorf("Resolve(%q) = %q via %q, want %q via %q", c.in, got.Repo(), via, c.repo, c.via)
		}
		if got.Tag != r.Tag {
			t.Errorf("Resolve(%q) changed the tag to %q", c.in, got.Tag)
		}
	}
}

func TestPulledFrom(t *testing.T) {
	d, e := "sha256:"+strings.Repeat("c", 64), "sha256:"+strings.Repeat("e", 64)
	spec, _ := ParseRef("registry.example.com/team/app:1.2")
	pinned, _ := ParseRef("registry.example.com/team/app@" + d)
	hub, _ := ParseRef("nginx:1.29")
	cases := []struct {
		spec    Ref
		imageID string
		want    bool
	}{
		{spec, "registry.example.com/team/app@" + d, true},
		{spec, "docker-pullable://registry.example.com/team/app@" + d, true},
		{hub, "docker.io/library/nginx@" + d, true},
		{spec, d, false},  // a local image ID: loaded on the node, not pulled
		{spec, "", false}, // not started
		{spec, "registry.example.com/team/other@" + d, false},
		{spec, "elsewhere.example.com/team/app@" + d, false},
		{spec, "registry.example.com:5000/team/app@" + d, false},
		{pinned, "registry.example.com/team/app@" + d, true},
		{pinned, "registry.example.com/team/app@" + e, false},
	}
	for _, c := range cases {
		if got := PulledFrom(c.spec, c.imageID); got != c.want {
			t.Errorf("PulledFrom(%s, %q) = %v, want %v", c.spec.Repo(), c.imageID, got, c.want)
		}
	}
}

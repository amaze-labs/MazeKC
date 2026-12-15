// SPDX-License-Identifier: AGPL-3.0-or-later

// Package registry finds out, for the images running in the clusters, when
// the release in use came out and which newer releases exist. It reads
// public registries anonymously: the OCI distribution API for every
// registry but Docker Hub, whose own API is used instead (an anonymous read
// of a manifest there counts as a pull, and pulls are rate limited). It
// never sends credentials. Results are cached in memory and refreshed in
// the background; requests never wait for a registry.
package registry

import (
	"strings"
)

// DockerHub is the canonical host of Docker Hub images.
const DockerHub = "docker.io"

// Ref is an image reference as a pod spec writes it, normalised.
type Ref struct {
	// Host is the registry host, with its port if any ("docker.io",
	// "ghcr.io", "registry.example.com:5000").
	Host string
	// Path is the repository path ("library/postgres", "prometheus/node-exporter").
	Path string
	// Tag is "" when the reference names a digest only.
	Tag string
	// Digest is the "sha256:…" pinned in the reference, if any.
	Digest string
}

// Repo is the repository key: host and path ("docker.io/library/postgres").
func (r Ref) Repo() string { return r.Host + "/" + r.Path }

// Name is the last path element ("postgres").
func (r Ref) Name() string {
	if i := strings.LastIndexByte(r.Path, '/'); i >= 0 {
		return r.Path[i+1:]
	}
	return r.Path
}

// ParseRef reads an image reference the way the container runtimes do: a
// first element with a dot, a colon or "localhost" is a registry host,
// otherwise the image is on Docker Hub, and a one-element Docker Hub path
// is an official image under "library/". No tag and no digest means
// "latest". ok is false when the reference cannot be an image.
func ParseRef(s string) (Ref, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\n") {
		return Ref{}, false
	}
	var r Ref
	if i := strings.IndexByte(s, '@'); i >= 0 {
		r.Digest = s[i+1:]
		s = s[:i]
		if !strings.HasPrefix(r.Digest, "sha256:") || len(r.Digest) != len("sha256:")+64 {
			return Ref{}, false
		}
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 && !strings.Contains(s[i:], "/") {
		r.Tag = s[i+1:]
		s = s[:i]
		if r.Tag == "" {
			return Ref{}, false
		}
	}
	host, path := DockerHub, s
	if i := strings.IndexByte(s, '/'); i >= 0 {
		first := s[:i]
		if strings.ContainsAny(first, ".:") || first == "localhost" {
			host, path = first, s[i+1:]
		}
	}
	host = strings.ToLower(host)
	r.Host, r.Path = host, path
	r = normalize(r)
	if r.Tag == "" && r.Digest == "" {
		r.Tag = "latest"
	}
	if !validHost(r.Host) || !validPath(r.Path) || (r.Tag != "" && !validTag(r.Tag)) {
		return Ref{}, false
	}
	return r, true
}

// normalize folds Docker Hub's aliases into DockerHub and puts official
// images under "library/".
func normalize(r Ref) Ref {
	switch r.Host {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		r.Host = DockerHub
	}
	if r.Host == DockerHub && !strings.Contains(r.Path, "/") {
		r.Path = "library/" + r.Path
	}
	return r
}

// DigestOf returns the repository digest in a container status imageID
// ("docker.io/library/redis@sha256:…", "docker-pullable://…@sha256:…"),
// or "" when it holds none (a bare "sha256:…" is the local image ID).
func DigestOf(imageID string) string {
	i := strings.LastIndexByte(imageID, '@')
	if i < 0 {
		return ""
	}
	d := imageID[i+1:]
	if !strings.HasPrefix(d, "sha256:") || len(d) != len("sha256:")+64 {
		return ""
	}
	return d
}

// PulledFrom reports whether a container status imageID shows the image
// was pulled from the repository spec names: a repository digest (not a
// bare local image ID), from the same host and path, and the same digest
// when spec pins one. Only then does a running pod vouch for spec's host.
func PulledFrom(spec Ref, imageID string) bool {
	id := strings.TrimPrefix(imageID, "docker-pullable://")
	d := DigestOf(id)
	if d == "" {
		return false
	}
	got, ok := ParseRef(id)
	if !ok || got.Host != spec.Host || got.Path != spec.Path {
		return false
	}
	return spec.Digest == "" || spec.Digest == d
}

// hostPort is host with its port, 443 when the reference names none.
func hostPort(host string) string {
	host = strings.ToLower(host)
	if strings.Contains(host, ":") {
		return host
	}
	return host + ":443"
}

// Mirror says that images pulled from Host are copies of Upstream's, with
// Prefix (if any) put before the upstream path ("dockerhub/library/nginx"
// on a Harbor proxy project "dockerhub").
type Mirror struct {
	Host     string
	Upstream string
	Prefix   string
}

// Resolve maps a reference through the first mirror whose host (and
// prefix) it matches: lookups then go to the upstream registry, which
// lists every tag, and the image counts as the upstream one. via is the
// mirror host, "" when no mirror applied.
func Resolve(r Ref, mirrors []Mirror) (out Ref, via string) {
	for _, m := range mirrors {
		if r.Host != m.Host {
			continue
		}
		path := r.Path
		if m.Prefix != "" {
			rest, ok := strings.CutPrefix(path, m.Prefix+"/")
			if !ok {
				continue
			}
			path = rest
		}
		out = r
		out.Host, out.Path = m.Upstream, path
		return normalize(out), m.Host
	}
	return r, ""
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	name, port, hasPort := strings.Cut(h, ":")
	if hasPort && (port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "") {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return false
		}
	}
	return name != "" && name[0] != '.' && name[0] != '-'
}

// validPath: lower-case path elements of letters, digits and . _ -,
// separated by single slashes (the distribution spec's grammar, loosely).
func validPath(p string) bool {
	if p == "" || len(p) > 255 {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validTag(t string) bool {
	if len(t) > 128 {
		return false
	}
	for i, c := range t {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || (i > 0 && (c == '.' || c == '-'))
		if !ok {
			return false
		}
	}
	return true
}

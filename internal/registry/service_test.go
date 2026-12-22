// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func digestOf(s string) string { return "sha256:" + strings.Repeat(s, 64/len(s)) }

// fakeRegistry serves an OCI registry with anonymous bearer tokens
// (repository team/app), a repository behind Basic auth (team/private) and
// a Docker Hub API under /hub.
type fakeRegistry struct {
	srv      *httptest.Server
	requests atomic.Int64
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	f := &fakeRegistry{}
	mux := http.NewServeMux()
	json200 := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.requests.Add(1)
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="fake",scope="repository:team/app:pull"`, f.srv.URL))
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scope") != "repository:team/app:pull" || r.URL.Query().Get("service") != "fake" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json200(w, map[string]string{"token": "tok"})
	})
	mux.HandleFunc("GET /v2/team/app/tags/list", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("last") == "" {
			w.Header().Set("Link", `</v2/team/app/tags/list?last=1.0&n=1000>; rel="next"`)
			json200(w, map[string]any{"tags": []string{"latest", "1.0"}})
			return
		}
		json200(w, map[string]any{"tags": []string{"1.1", "2.0", "2.1-rc1"}})
	}))
	mux.HandleFunc("GET /v2/team/app/manifests/{ref}", authed(func(w http.ResponseWriter, r *http.Request) {
		switch ref := r.PathValue("ref"); ref {
		case "1.0":
			w.Header().Set("Docker-Content-Digest", digestOf("1"))
			json200(w, map[string]any{"manifests": []any{
				map[string]any{"digest": digestOf("e"), "platform": map[string]string{"os": "unknown", "architecture": "unknown"}},
				map[string]any{"digest": digestOf("a"), "platform": map[string]string{"os": "linux", "architecture": "arm64"}},
				map[string]any{"digest": digestOf("b"), "platform": map[string]string{"os": "linux", "architecture": "amd64"}},
			}})
		case digestOf("b"):
			json200(w, map[string]any{"config": map[string]string{"digest": digestOf("c")}})
		case "1.1", "2.0", digestOf("d"):
			created := map[string]string{"1.1": "2026-11-20T00:00:00Z", "2.0": "2026-12-10T00:00:00Z", digestOf("d"): "1970-01-01T00:00:00Z"}[ref]
			json200(w, map[string]any{"config": map[string]string{"digest": digestOf("f")}, "annotations": map[string]string{createdAnnotation: created}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	mux.HandleFunc("GET /v2/team/app/blobs/{digest}", authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("digest") == digestOf("f") {
			// The config of a reproducible build: no real date anywhere.
			json200(w, map[string]string{"created": "1970-01-01T00:00:00Z"})
			return
		}
		json200(w, map[string]string{"created": "2026-10-02T10:00:00Z"})
	}))
	mux.HandleFunc("GET /v2/team/private/tags/list", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /hub/v2/namespaces/library/repositories/postgres/tags", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		json200(w, map[string]any{"results": []any{
			map[string]any{"name": "17.7", "tag_last_pushed": "2026-12-12T00:00:00Z", "digest": digestOf("7")},
			map[string]any{"name": "16.11", "tag_last_pushed": "2026-12-12T00:00:00Z", "digest": digestOf("6")},
			map[string]any{"name": "latest", "tag_last_pushed": "2026-12-12T00:00:00Z", "digest": digestOf("7"),
				"images": []any{map[string]string{"digest": digestOf("9")}}},
			map[string]any{"name": "17.6", "last_updated": "2026-11-11T00:00:00Z", "digest": digestOf("5")},
		}})
	})
	mux.HandleFunc("GET /hub/v2/namespaces/library/repositories/postgres/tags/{tag}", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if r.PathValue("tag") != "16.4" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json200(w, map[string]any{"name": "16.4", "tag_last_pushed": "2025-10-02T00:00:00Z", "digest": digestOf("4")})
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRegistry) host() string { return strings.TrimPrefix(f.srv.URL, "https://") }

func (f *fakeRegistry) service(t *testing.T, now time.Time) *Service {
	s := New(Config{Enabled: true}, "mazekc-test", slog.New(slog.DiscardHandler))
	// The fake Docker Hub API listens on loopback too: dialled regardless.
	s.client = newClient("mazekc-test", f.host())
	tr := s.client.http.Transport.(*http.Transport)
	tr.TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig
	s.client.hubAPI = f.srv.URL + "/hub"
	s.now = func() time.Time { return now }
	return s
}

func day(n int) time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n) }

func TestRoundReadsAnOCIRepository(t *testing.T) {
	f := newFakeRegistry(t)
	s := f.service(t, day(0))
	app := Ref{Host: f.host(), Path: "team/app"}
	// The fake is on loopback, like a LAN registry: a running pod pulled from it.
	want := Want{Ref: app, Tags: []string{"1.0"}, Digests: []string{digestOf("d")}, Pulled: true}
	var changes atomic.Int64
	s.Round(context.Background(), []Want{want}, func() { changes.Add(1) })

	info := s.Info(app.Repo())
	if info == nil || info.Err != "" {
		t.Fatalf("info = %+v", info)
	}
	if changes.Load() != 1 {
		t.Errorf("changed called %d times, want 1", changes.Load())
	}
	// Two pages of tags, versions only, the rc kept (it is a version, just never "newer").
	if strings.Join(info.Tags, ",") != "1.0,1.1,2.0,2.1-rc1" {
		t.Errorf("Tags = %v", info.Tags)
	}
	// 1.0 is an index: dated by the linux/amd64 config, not the attestation or arm64.
	if got := info.Released("1.0", ""); !got.Equal(time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("1.0 released %v", got)
	}
	if info.ByTag["1.0"].Digest != digestOf("1") {
		t.Errorf("1.0 digest %q", info.ByTag["1.0"].Digest)
	}
	u := info.Upgrades("1.0")
	if u.Newest != "2.0" || u.InLine != "1.1" {
		t.Errorf("upgrades %+v", u)
	}
	if got := info.Released("2.0", ""); !got.Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("2.0 released %v (annotation)", got)
	}
	// A digest built reproducibly (1970) has no believable date.
	if got := info.Released("latest", digestOf("d")); !got.IsZero() {
		t.Errorf("a 1970 date must read as unknown, got %v", got)
	}
	if !info.Newest().Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Newest %v", info.Newest())
	}

	// Nothing is due within the refresh period: no request.
	before := f.requests.Load()
	s.Round(context.Background(), []Want{want}, nil)
	if f.requests.Load() != before {
		t.Errorf("a fresh repository was read again")
	}
	// A new digest in use is dated without reading the tags again.
	s.Round(context.Background(), []Want{{Ref: app, Tags: []string{"1.0"}, Digests: []string{digestOf("d"), digestOf("b")}, Pulled: true}}, nil)
	if f.requests.Load() == before {
		t.Errorf("a new tag in use was not dated")
	}
}

func TestRoundRefreshesAndForgets(t *testing.T) {
	f := newFakeRegistry(t)
	now := day(0)
	s := f.service(t, now)
	s.now = func() time.Time { return now }
	app := Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Tags: []string{"2.0"}, Pulled: true}
	s.Round(context.Background(), []Want{app}, nil)
	first := s.Info(app.Ref.Repo()).ReadAt

	now = now.Add(DefaultRefresh + time.Minute)
	s.Round(context.Background(), []Want{app}, nil)
	if !s.Info(app.Ref.Repo()).ReadAt.After(first) {
		t.Error("a repository past its refresh was not read again")
	}
	now = now.Add(forgetAfter + time.Minute)
	s.Round(context.Background(), nil, nil)
	if s.Info(app.Ref.Repo()) != nil {
		t.Error("a repository unused for a day was not forgotten")
	}
}

// failing answers 503 for the paths that end with one of its suffixes.
type failing struct {
	http.RoundTripper
	suffixes []string
}

func (f *failing) RoundTrip(r *http.Request) (*http.Response, error) {
	for _, s := range f.suffixes {
		if strings.HasSuffix(r.URL.Path, s) {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
	}
	return f.RoundTripper.RoundTrip(r)
}

func TestRoundKeepsTheDatesOfAnEarlierRead(t *testing.T) {
	for _, c := range []struct {
		name, fails string
		want        func(f *fakeRegistry) Want
		tag         string
		digest      string
	}{
		{"oci", "/manifests/1.0", func(f *fakeRegistry) Want {
			return Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Tags: []string{"1.0"}, Digests: []string{digestOf("b")}, Pulled: true}
		}, "1.0", digestOf("b")},
		{"docker hub", "/tags/16.4", func(*fakeRegistry) Want {
			return Want{Ref: Ref{Host: DockerHub, Path: "library/postgres"}, Tags: []string{"16.4"}, Digests: []string{digestOf("9")}}
		}, "16.4", digestOf("9")},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRegistry(t)
			now := day(0)
			s := f.service(t, now)
			s.now = func() time.Time { return now }
			net := &failing{RoundTripper: s.client.http.Transport}
			s.client.http.Transport = net
			w := c.want(f)
			s.Round(context.Background(), []Want{w}, nil)
			before := s.Info(w.Ref.Repo())
			if before.Err != "" || before.Released(c.tag, "").IsZero() || before.Released("latest", c.digest).IsZero() {
				t.Fatalf("first read: %+v", before)
			}

			net.suffixes = []string{c.fails}
			now = now.Add(DefaultRefresh + time.Minute)
			s.Round(context.Background(), []Want{w}, nil)
			after := s.Info(w.Ref.Repo())
			if after.Err == "" {
				t.Error("the failure is not reported")
			}
			if len(after.ByTag) != len(before.ByTag) {
				t.Errorf("dates by tag = %v, want those of the first read %v", after.ByTag, before.ByTag)
			}
			if !after.Released(c.tag, "").Equal(before.Released(c.tag, "")) || !after.Released("latest", c.digest).Equal(before.Released("latest", c.digest)) {
				t.Errorf("dates lost: %+v", after)
			}
		})
	}
}

func TestRoundGoesOnPastAnUnreadableTag(t *testing.T) {
	f := newFakeRegistry(t)
	s := f.service(t, day(0))
	s.client.http.Transport = &failing{s.client.http.Transport, []string{"/manifests/1.0"}}
	w := Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Tags: []string{"1.0"}, Digests: []string{digestOf("b")}, Pulled: true}
	s.Round(context.Background(), []Want{w}, nil)
	info := s.Info(w.Ref.Repo())
	if info.Err != "Registry answered 503" {
		t.Errorf("Err = %q", info.Err)
	}
	if info.Released("2.0", "").IsZero() || info.Released("latest", digestOf("b")).IsZero() {
		t.Errorf("one unreadable tag left the others undated: %+v", info)
	}
	if _, asked := info.ByTag["1.0"]; asked {
		t.Error("a tag that could not be read must stay to be asked again")
	}
}

func TestRoundStopsAtARateLimit(t *testing.T) {
	f := newFakeRegistry(t)
	s := f.service(t, day(0))
	asked := 0
	next := s.client.http.Transport
	s.client.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/manifests/") {
			asked++
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return next.RoundTrip(r)
	})
	w := Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Tags: []string{"1.0"}, Digests: []string{digestOf("b")}, Pulled: true}
	s.Round(context.Background(), []Want{w}, nil)
	if info := s.Info(w.Ref.Repo()); info.Err != ErrRateLimited.Error() || asked != 1 {
		t.Errorf("Err = %q after %d requests, want the rate limit after 1", info.Err, asked)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// An image pinned by digest alone is compared with the newest release, so that one is dated too.
func TestRoundDatesTheNewestForADigestAlone(t *testing.T) {
	f := newFakeRegistry(t)
	s := f.service(t, day(0))
	w := Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Digests: []string{digestOf("b")}, Pulled: true}
	s.Round(context.Background(), []Want{w}, nil)
	if info := s.Info(w.Ref.Repo()); info.Released("2.0", "").IsZero() {
		t.Errorf("the newest release has no date: %+v", info)
	}
}

func TestRoundReportsALogin(t *testing.T) {
	f := newFakeRegistry(t)
	now := day(0)
	s := f.service(t, now)
	s.now = func() time.Time { return now }
	priv := Want{Ref: Ref{Host: f.host(), Path: "team/private"}, Tags: []string{"2.4.1"}, Pulled: true}
	s.Round(context.Background(), []Want{priv}, nil)
	info := s.Info(priv.Ref.Repo())
	if info == nil || info.Err != ErrLogin.Error() {
		t.Fatalf("info = %+v", info)
	}
	// Retried after retryAfterError, not at every tick.
	before := f.requests.Load()
	now = now.Add(time.Minute)
	s.Round(context.Background(), []Want{priv}, nil)
	if f.requests.Load() != before {
		t.Error("a failed repository was retried at once")
	}
}

func TestRoundReadsDockerHub(t *testing.T) {
	f := newFakeRegistry(t)
	s := f.service(t, day(0))
	pg := Want{Ref: Ref{Host: DockerHub, Path: "library/postgres"}, Tags: []string{"16.4", "17.6"}, Digests: []string{digestOf("9")}}
	s.Round(context.Background(), []Want{pg}, nil)
	info := s.Info("docker.io/library/postgres")
	if info == nil || info.Err != "" {
		t.Fatalf("info = %+v", info)
	}
	// 16.4 is older than the pages read: asked for by name.
	if got := info.Released("16.4", ""); !got.Equal(time.Date(2025, 10, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("16.4 released %v", got)
	}
	if got := info.Released("17.6", ""); !got.Equal(time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("17.6 released %v (last_updated fallback)", got)
	}
	u := info.Upgrades("16.4")
	if u.Newest != "17.7" || u.InLine != "16.11" {
		t.Errorf("upgrades %+v", u)
	}
	// latest's per-platform image digest dates the digest running.
	if got := info.Released("latest", digestOf("9")); !got.Equal(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("digest released %v", got)
	}
}

func TestDisabledServiceDoesNothing(t *testing.T) {
	s := New(Config{Enabled: false}, "x", slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(ctx, func() []Want { t.Fatal("a disabled service must not look"); return nil }, nil)
	var nilService *Service
	if nilService.Enabled() || nilService.Info("x") != nil || nilService.Mirrors() != nil {
		t.Error("a nil service must read as off")
	}
}

func TestChallengeAndLinks(t *testing.T) {
	scheme, p := parseChallenge(`Bearer realm="https://auth.example.com/token",service="registry.example.com",scope="repository:a/b:pull"`)
	if scheme != "Bearer" || p["realm"] != "https://auth.example.com/token" || p["service"] != "registry.example.com" || p["scope"] != "repository:a/b:pull" {
		t.Errorf("%s %v", scheme, p)
	}
	if got := nextLink(`</v2/a/tags/list?last=x&n=10>; rel="next"`); got != "/v2/a/tags/list?last=x&n=10" {
		t.Errorf("nextLink = %q", got)
	}
	if nextLink(`</v2/a>; rel="prev"`) != "" {
		t.Error("only rel=next is followed")
	}
}

func TestTokenRealmMustBeHTTPS(t *testing.T) {
	c := newClient("x")
	err := c.token(context.Background(), &session{path: "a/b"}, `Bearer realm="http://auth.example.com/token"`)
	if !errors.Is(err, ErrLogin) {
		t.Errorf("an http realm must be refused, got %v", err)
	}
}

func TestPrivateAddressesAreRefused(t *testing.T) {
	f := newFakeRegistry(t)
	s := New(Config{Enabled: true}, "mazekc-test", slog.New(slog.DiscardHandler))
	tr := s.client.http.Transport.(*http.Transport)
	tr.TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig
	// Named only by a spec (a template, a pod that never pulled): never dialled.
	app := Want{Ref: Ref{Host: f.host(), Path: "team/app"}, Tags: []string{"1.0"}}
	s.Round(context.Background(), []Want{app}, nil)
	info := s.Info(app.Ref.Repo())
	if info == nil || info.Err != ErrPrivateAddress.Error() {
		t.Fatalf("a loopback registry no pod pulled from must be refused: %+v", info)
	}
	if f.requests.Load() != 0 {
		t.Errorf("the refused registry got %d requests", f.requests.Load())
	}
}

func TestTrustIsHostAndPort(t *testing.T) {
	f := newFakeRegistry(t)
	c := newClient("x")
	c.http.Transport.(*http.Transport).TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig
	// Trust in 127.0.0.1 (port 443) is not trust in 127.0.0.1:<another port>.
	ctx := trustHost(context.Background(), "127.0.0.1")
	if _, err := c.get(ctx, nil, f.srv.URL+"/token?scope=repository:team/app:pull&service=fake", ""); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("another port of a trusted host must stay closed, got %v", err)
	}
}

func TestTrustCoversOnlyThePulledHost(t *testing.T) {
	f := newFakeRegistry(t)
	c := newClient("x")
	c.http.Transport.(*http.Transport).TLSClientConfig = f.srv.Client().Transport.(*http.Transport).TLSClientConfig
	// A trusted registry whose token realm points at another private host.
	ctx := trustHost(context.Background(), "registry.example.com")
	_, err := c.get(ctx, nil, f.srv.URL+"/token?scope=repository:team/app:pull&service=fake", "")
	if !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("trust in one host must not open another, got %v", err)
	}
	// Even trusted, loopback stays closed: a node's localhost is not the server's.
	ctx = trustHost(context.Background(), f.host())
	if _, err := c.get(ctx, nil, f.srv.URL+"/token?scope=repository:team/app:pull&service=fake", ""); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("a trusted loopback host must stay closed, got %v", err)
	}
}

func TestDialable(t *testing.T) {
	cases := []struct {
		addr           string
		plain, trusted bool
	}{
		{"140.82.112.33", true, true},
		{"192.168.1.20", false, true},
		{"10.42.0.7", false, true},
		{"fd00::1", false, true},
		{"100.64.1.1", false, true},
		{"127.0.0.1", false, false},
		{"::1", false, false},
		{"169.254.169.254", false, false},
		{"fe80::1", false, false},
		{"0.0.0.0", false, false},
		{"224.0.0.1", false, false},
	}
	for _, c := range cases {
		ip := netip.MustParseAddr(c.addr)
		if got := dialable(ip, false); got != c.plain {
			t.Errorf("dialable(%s, untrusted) = %v, want %v", c.addr, got, c.plain)
		}
		if got := dialable(ip, true); got != c.trusted {
			t.Errorf("dialable(%s, trusted) = %v, want %v", c.addr, got, c.trusted)
		}
	}
}

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"140.82.112.33": true, "2606:4700::6810:84e5": true,
		"127.0.0.1": false, "10.42.0.7": false, "192.168.1.20": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.64.1.1": false, "0.0.0.0": false, "::1": false,
		"fd00::1": false, "fe80::1": false, "::ffff:10.0.0.1": false, "203.0.113.9": false,
		// IPv4 inside IPv6: judged by the IPv4 address.
		"64:ff9b::a00:1": false, "64:ff9b::8c52:7021": true, "2002:a00:1::1": false, "2002:8c52:7021::1": true,
		"2001:0:4136:e378::1": false, // Teredo
	} {
		if got := public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("public(%s) = %v, want %v", addr, got, want)
		}
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/amaze-labs/MazeKC/internal/auth"
	"github.com/amaze-labs/MazeKC/internal/cluster"
	"github.com/amaze-labs/MazeKC/internal/config"
)

// sessionServer serves h behind auth.Require and returns the server, a
// cookie for a fresh session and the function that logs it out.
func sessionServer(t *testing.T, h http.Handler) (*httptest.Server, *http.Cookie, func()) {
	t.Helper()
	sessions, err := auth.NewSessions([]byte("0123456789abcdef0123456789abcdef"), true, "hash")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(sessions.Require(h))
	t.Cleanup(srv.Close)
	tok, _ := sessions.Issue(time.Now())
	logout := func() {
		claims, ok := sessions.Verify(tok, time.Now())
		if !ok {
			t.Fatal("session already invalid")
		}
		sessions.Revoke(claims, time.Now())
	}
	return srv, &http.Cookie{Name: auth.CookieName, Value: tok}, logout
}

// openStream GETs path with the cookie and returns the parsed events.
func openStream(t *testing.T, srv *httptest.Server, path string, cookie *http.Cookie) <-chan sseEvent {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	req.AddCookie(cookie)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", path, resp.StatusCode)
	}
	return readSSE(t, resp.Body)
}

// waitClosed drains events until the server closes the stream, failing on
// an event named end or after d.
func waitClosed(t *testing.T, events <-chan sseEvent, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Event == "end" {
				t.Fatalf("stream reported end: %+v", ev)
			}
		case <-deadline:
			t.Fatalf("stream still open after %s", d)
		}
	}
}

func streamAPI(t *testing.T) *API {
	t.Helper()
	m := cluster.NewManagerForTest(newCluster(t, "homelab", nil, nil, nil))
	a := newAPI(m, config.SecretsConfig{}, slog.New(slog.DiscardHandler))
	a.heartbeat = 30 * time.Millisecond
	return a
}

func TestStreamEndsOnLogout(t *testing.T) {
	a := streamAPI(t)
	srv, cookie, logout := sessionServer(t, a)
	events := openStream(t, srv, "/api/stream", cookie)
	next(t, events, time.Second) // opening comment
	if ev, ok := next(t, events, time.Second); !ok || ev.Comment != "ping" {
		t.Fatalf("a valid session's stream did not stay open: %+v", ev)
	}
	logout()
	waitClosed(t, events, 2*time.Second)
	waitFor(t, 2*time.Second, "unsubscribe", func() bool { return a.streams.Load() == 0 })
}

func TestStreamEndsOnExpiry(t *testing.T) {
	a := streamAPI(t)
	var skew atomic.Int64
	a.now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	srv, cookie, _ := sessionServer(t, a)
	events := openStream(t, srv, "/api/stream", cookie)
	next(t, events, time.Second)
	if ev, ok := next(t, events, time.Second); !ok || ev.Comment != "ping" {
		t.Fatalf("heartbeat = %+v", ev)
	}
	skew.Store(int64(auth.SessionTTL + time.Minute))
	waitClosed(t, events, 2*time.Second)
}

// stalledWriter is a response writer whose first write blocks until
// released: a client that stopped reading.
type stalledWriter struct {
	header  http.Header
	writing chan struct{} // closed at the first write
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	body    strings.Builder
}

func newStalledWriter() *stalledWriter {
	return &stalledWriter{header: http.Header{}, writing: make(chan struct{}), release: make(chan struct{})}
}

func (w *stalledWriter) Header() http.Header { return w.header }
func (w *stalledWriter) WriteHeader(int)     {}
func (w *stalledWriter) Flush()              {}
func (w *stalledWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.writing) })
	<-w.release
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.Write(p)
}

func TestStreamClosesWhenItMissedChanges(t *testing.T) {
	a := streamAPI(t)
	a.heartbeat, a.debounce = time.Hour, time.Hour
	w := newStalledWriter()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.handleStream(w, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
	}()
	<-w.writing // subscribed, and stuck writing the opening comment
	pods := schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	for i := range 300 { // more than the subscriber's buffer, each a different key
		a.m.Bus().Publish(cluster.Change{Cluster: "homelab", GVR: pods, Namespace: fmt.Sprintf("ns-%d", i)})
	}
	close(w.release)
	// Some invalidations were lost: rather than send the rest as if
	// complete, the stream closes, and the PWA's reconnect refetches
	// everything (stream.ts: an error, then onopen with missed set).
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream did not close after missing changes")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if strings.Contains(w.body.String(), "event: changed") {
		t.Fatalf("sent partial invalidations: %q", w.body.String())
	}
	if a.streams.Load() != 0 {
		t.Fatal("stream still counted")
	}
}

func TestLogFollowEndsOnLogout(t *testing.T) {
	a := streamAPI(t)
	pr, pw := io.Pipe() // a log that never ends
	t.Cleanup(func() { pw.Close() })
	srv, cookie, logout := sessionServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.followLog(r.Context(), w, r, pr)
	}))
	events := openStream(t, srv, "/follow", cookie)
	next(t, events, time.Second)
	go func() { _, _ = io.WriteString(pw, "2026-11-22T10:00:00Z serving\n") }()
	if ev, ok := next(t, events, time.Second); !ok || ev.Event != "line" {
		t.Fatalf("line = %+v", ev)
	}
	logout()
	waitClosed(t, events, 2*time.Second)
}

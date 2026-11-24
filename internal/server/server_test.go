// SPDX-License-Identifier: AGPL-3.0-or-later

package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/amaze-labs/MazeKC/internal/auth"
)

func testHandler(t *testing.T) (http.Handler, *auth.Sessions) {
	t.Helper()
	sessions, err := auth.NewSessions([]byte("0123456789abcdef0123456789abcdef"), true, "hash")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPasswordWithCost("hunter2", bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reached":"api"}`))
	})
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("shell:" + r.URL.Path))
	})
	return New(Options{
		Auth:    auth.NewHandler(hash, sessions),
		API:     api,
		Static:  static,
		Version: "test",
	}), sessions
}

func do(h http.Handler, method, path string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = "1.2.3.4:5555"
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func withSession(s *auth.Sessions) func(*http.Request) {
	return func(r *http.Request) {
		tok, _ := s.Issue(time.Now())
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
}

func TestHealthzNoAuth(t *testing.T) {
	h, _ := testHandler(t)
	rec := do(h, "GET", "/healthz", nil)
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok","version":"test"}` {
		t.Errorf("body = %s", got)
	}
}

func TestVersionNoAuth(t *testing.T) {
	h, _ := testHandler(t)
	rec := do(h, "GET", "/api/version", nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"version":"test"}` {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestAPIRequiresSession(t *testing.T) {
	h, _ := testHandler(t)
	rec := do(h, "GET", "/api/clusters", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if rec.Header().Get(auth.RequiredHeader) == "" {
		t.Error("401 lacks the auth-required header")
	}
}

func TestAPIWithSessionReachesHandler(t *testing.T) {
	h, s := testHandler(t)
	rec := do(h, "GET", "/api/clusters", withSession(s))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "api") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestSessionEndpoint(t *testing.T) {
	h, s := testHandler(t)
	if rec := do(h, "GET", "/api/session", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("without cookie: %d, want 401", rec.Code)
	}
	if rec := do(h, "GET", "/api/session", withSession(s)); rec.Code != 200 {
		t.Errorf("with cookie: %d, want 200", rec.Code)
	}
}

func TestLoginRouteMounted(t *testing.T) {
	h, _ := testHandler(t)
	rec := do(h, "POST", "/api/login", func(r *http.Request) {
		r.Body = http.NoBody
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (login reached, empty body)", rec.Code)
	}
}

func TestAPINoStore(t *testing.T) {
	h, s := testHandler(t)
	for _, path := range []string{"/api/version", "/api/clusters", "/api/session"} {
		rec := do(h, "GET", path, withSession(s))
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", path, cc)
		}
	}
	if cc := do(h, "GET", "/api/clusters", nil).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("401: Cache-Control = %q, want no-store", cc)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h, _ := testHandler(t)
	for _, path := range []string{"/", "/api/version", "/healthz"} {
		rec := do(h, "GET", path, nil)
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: CSP = %q, want default-src 'self'", path, csp)
		}
		for _, d := range strings.Split(csp, ";") {
			d = strings.TrimSpace(d)
			if strings.HasPrefix(d, "script-src") && strings.Contains(d, "unsafe-inline") {
				t.Errorf("%s: script-src allows unsafe-inline: %q", path, d)
			}
		}
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "no-referrer",
		} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("%s: %s = %q, want %q", path, k, got, want)
			}
		}
	}
}

func TestHSTSFollowsTheOption(t *testing.T) {
	sessions, _ := auth.NewSessions([]byte("0123456789abcdef0123456789abcdef"), true, "hash")
	for _, on := range []bool{true, false} {
		h := New(Options{Auth: auth.NewHandler("x", sessions), Static: http.NotFoundHandler(), Version: "t", HSTS: on})
		got := do(h, "GET", "/healthz", nil).Header().Get("Strict-Transport-Security")
		if want := map[bool]string{true: hsts, false: ""}[on]; got != want {
			t.Errorf("HSTS %v: Strict-Transport-Security = %q, want %q", on, got, want)
		}
	}
}

func TestStaticServedWithoutSession(t *testing.T) {
	h, _ := testHandler(t)
	rec := do(h, "GET", "/clusters/x", nil)
	if rec.Code != 200 || rec.Body.String() != "shell:/clusters/x" {
		t.Errorf("got %d %q, want the static handler", rec.Code, rec.Body)
	}
}

func TestNilAPIIsNotFoundJSON(t *testing.T) {
	sessions, _ := auth.NewSessions([]byte("0123456789abcdef0123456789abcdef"), true, "hash")
	h := New(Options{Auth: auth.NewHandler("x", sessions), Static: http.NotFoundHandler(), Version: "t"})
	tok, _ := sessions.Issue(time.Now())
	req := httptest.NewRequest("GET", "/api/clusters", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 404 || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("got %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

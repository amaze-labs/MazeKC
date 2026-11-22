// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testSessions(t *testing.T) *Sessions {
	t.Helper()
	s, err := NewSessions([]byte("0123456789abcdef0123456789abcdef"), true, "hash")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewSessionsRejectsShortKey(t *testing.T) {
	if _, err := NewSessions([]byte("too-short"), true, "hash"); err == nil {
		t.Error("expected rejection of a key shorter than 32 bytes")
	}
}

func TestIssueAndVerify(t *testing.T) {
	s := testSessions(t)
	now := time.Now()
	tok, exp := s.Issue(now)
	if !exp.After(now.Add(SessionTTL - time.Minute)) {
		t.Errorf("expiry %v is not ~SessionTTL out", exp)
	}
	claims, ok := s.Verify(tok, now)
	if !ok {
		t.Fatal("freshly issued token rejected")
	}
	if claims.IssuedAt.Unix() != now.Unix() || claims.AuthTime.Unix() != now.Unix() {
		t.Errorf("claims = %+v, want issued and authenticated at %v", claims, now)
	}
}

func TestVerifyRejectsTamperedAndExpired(t *testing.T) {
	s := testSessions(t)
	now := time.Now()
	tok, _ := s.Issue(now)

	if _, ok := s.Verify(tok+"x", now); ok {
		t.Error("tampered signature accepted")
	}
	if _, ok := s.Verify("garbage", now); ok {
		t.Error("malformed token accepted")
	}
	if _, ok := s.Verify(tok, now.Add(SessionTTL+time.Minute)); ok {
		t.Error("expired token accepted")
	}

	other, err := NewSessions([]byte("ffffffffffffffffffffffffffffffff"), true, "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Verify(tok, now); ok {
		t.Error("token signed with a different key accepted")
	}
}

func TestRequireRejectsUnauthenticated(t *testing.T) {
	s := testSessions(t)
	h := s.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler must not run")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestRequireRenewsOnlyOldTokens(t *testing.T) {
	s := testSessions(t)
	h := s.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	fresh, _ := s.Issue(time.Now())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/apps", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: fresh})
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("a fresh session must not be reissued")
	}

	old, _ := s.Issue(time.Now().Add(-RenewAfter - time.Hour))
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/apps", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: old})
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	set := rec.Header().Get("Set-Cookie")
	if !strings.Contains(set, CookieName+"=") || !strings.Contains(set, "HttpOnly") {
		t.Errorf("expected a reissued HttpOnly cookie, got %q", set)
	}
}

func TestCookieAttributes(t *testing.T) {
	for _, secure := range []bool{true, false} {
		s, err := NewSessions([]byte("0123456789abcdef0123456789abcdef"), secure, "hash")
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		s.SetCookie(rec, "tok", time.Now().Add(time.Hour))
		c := rec.Result().Cookies()[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure != secure {
			t.Errorf("secure=%v: cookie = %+v", secure, c)
		}
	}
}

func TestPasswordChangeInvalidatesSessions(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	a, _ := NewSessions(key, true, "hash-one")
	b, _ := NewSessions(key, true, "hash-two")
	same, _ := NewSessions(key, true, "hash-one")
	tok, _ := a.Issue(time.Now())
	if _, ok := same.Verify(tok, time.Now()); !ok {
		t.Error("same key and password hash must accept the token (restart case)")
	}
	if _, ok := b.Verify(tok, time.Now()); ok {
		t.Error("a token survived a password change")
	}
}

func TestRenewalCannotExtendPastMaxLifetime(t *testing.T) {
	s := testSessions(t)
	login := time.Now()
	tok, _ := s.Issue(login)
	claims, _ := s.Verify(tok, login)
	// Renew daily for as long as the session lives; the expiry must never pass the cap.
	now := login
	for i := 0; i < 40; i++ {
		now = now.Add(RenewAfter + time.Minute)
		if _, ok := s.Verify(tok, now); !ok {
			break
		}
		var exp time.Time
		tok, exp = s.renew(claims, now)
		if exp.After(login.Add(MaxLifetime)) {
			t.Fatalf("renewal at %v set expiry %v past the cap %v", now, exp, login.Add(MaxLifetime))
		}
	}
	if _, ok := s.Verify(tok, login.Add(MaxLifetime+time.Minute)); ok {
		t.Error("session still valid after MaxLifetime")
	}
	if now.Sub(login) < MaxLifetime-RenewAfter-time.Hour {
		t.Errorf("session died early, at %v after login", now.Sub(login))
	}
}

func TestRevokedTokenRejected(t *testing.T) {
	s := testSessions(t)
	now := time.Now()
	tok, _ := s.Issue(now)
	claims, _ := s.Verify(tok, now)
	renewed, _ := s.renew(claims, now.Add(time.Hour))
	s.Revoke(claims, now)
	if _, ok := s.Verify(tok, now); ok {
		t.Error("revoked token accepted")
	}
	if _, ok := s.Verify(renewed, now.Add(time.Hour)); ok {
		t.Error("a renewal of a revoked session was accepted")
	}
	other, _ := s.Issue(now)
	if _, ok := s.Verify(other, now); !ok {
		t.Error("revoking one session killed another")
	}
}

// captureSession serves one request with tok through Require and returns the
// session the handler found in its context.
func captureSession(t *testing.T, s *Sessions, tok string) *Session {
	t.Helper()
	var got *Session
	h := s.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := FromContext(r.Context())
		if !ok {
			t.Fatal("no session in the request context")
		}
		got = sess
	}))
	req := httptest.NewRequest("GET", "/api/stream", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: tok})
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got == nil {
		t.Fatal("handler did not run")
	}
	return got
}

func TestSessionInContextEndsWithTheSession(t *testing.T) {
	s := testSessions(t)
	now := time.Now()
	tok, exp := s.Issue(now)
	sess := captureSession(t, s, tok)
	if !sess.Valid(now) {
		t.Fatal("a fresh session is not valid")
	}
	if sess.Valid(exp) || !sess.Valid(exp.Add(-time.Second)) {
		t.Error("idle expiry not honoured")
	}

	// Logout revokes by session ID: a request already open sees it.
	claims, _ := s.Verify(tok, now)
	s.Revoke(claims, now)
	if sess.Valid(now) {
		t.Error("a revoked session is still valid for an open request")
	}

	if _, ok := FromContext(httptest.NewRequest("GET", "/", nil).Context()); ok {
		t.Error("a request that did not pass Require carries a session")
	}
}

func TestSessionInContextHonoursRenewalAndCap(t *testing.T) {
	s := testSessions(t)
	// Logged in long ago, last reissued more than RenewAfter ago: Require
	// renews it, the open request follows the renewed expiry, and the
	// absolute lifetime still bounds it.
	now := time.Now().Truncate(time.Second) // tokens carry whole seconds
	login := now.Add(-MaxLifetime + 2*time.Hour)
	tok, _ := s.Issue(login)
	claims, _ := s.Verify(tok, login)
	old, oldExp := s.renew(claims, now.Add(-RenewAfter-time.Hour))
	sess := captureSession(t, s, old)
	limit := login.Add(MaxLifetime)
	if !oldExp.Equal(limit) {
		t.Fatalf("setup: expiry %v, want the cap %v", oldExp, limit)
	}
	if !sess.Valid(limit.Add(-time.Minute)) || sess.Valid(limit) {
		t.Error("the absolute lifetime does not bound an open request")
	}

	// A young login reissued over a day ago: the renewal moves the expiry.
	login = now.Add(-3 * 24 * time.Hour)
	tok, _ = s.Issue(login)
	claims, _ = s.Verify(tok, login)
	old, oldExp = s.renew(claims, now.Add(-RenewAfter-time.Hour))
	sess = captureSession(t, s, old)
	if !sess.Valid(oldExp.Add(time.Hour)) {
		t.Error("an open request ignores the renewal Require made")
	}
}

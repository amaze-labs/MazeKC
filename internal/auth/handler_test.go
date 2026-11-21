// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testHandler(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	hash, err := HashPassword("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewHandler(hash, testSessions(t)).Mount(mux)
	return mux, hash
}

func post(t *testing.T, mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "1.2.3.4:5555"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestLoginSuccessSetsCookie(t *testing.T) {
	mux, _ := testHandler(t)
	rec := post(t, mux, "/api/login", `{"password":"hunter2"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), CookieName+"=") {
		t.Errorf("no session cookie set: %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestLoginWrongPassword(t *testing.T) {
	mux, _ := testHandler(t)
	rec := post(t, mux, "/api/login", `{"password":"nope"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("a cookie was set on a failed login")
	}
}

func TestLoginRateLimited(t *testing.T) {
	mux, _ := testHandler(t)
	for i := 0; i < 5; i++ {
		post(t, mux, "/api/login", `{"password":"nope"}`)
	}
	rec := post(t, mux, "/api/login", `{"password":"hunter2"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 after five failures", rec.Code)
	}
}

func TestMeRequiresSession(t *testing.T) {
	mux, _ := testHandler(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/session", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestLogoutRevokesToken(t *testing.T) {
	mux, _ := testHandler(t)
	login := post(t, mux, "/api/login", `{"password":"hunter2"}`)
	cookie := login.Result().Cookies()[0]
	call := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("/api/session"); rec.Code != 200 {
		t.Fatalf("session before logout: %d", rec.Code)
	}
	req := httptest.NewRequest("POST", "/api/logout", nil)
	req.AddCookie(cookie)
	mux.ServeHTTP(httptest.NewRecorder(), req)
	if rec := call("/api/session"); rec.Code != http.StatusUnauthorized {
		t.Errorf("stolen token after logout: %d, want 401", rec.Code)
	}
}

func TestSuccessfulLoginsNotCounted(t *testing.T) {
	mux, _ := testHandler(t)
	for i := 0; i < 8; i++ {
		if rec := post(t, mux, "/api/login", `{"password":"hunter2"}`); rec.Code != http.StatusNoContent {
			t.Fatalf("login %d: status %d, want 204", i+1, rec.Code)
		}
	}
}

func TestGlobalLimitAcrossClients(t *testing.T) {
	mux, _ := testHandler(t)
	// 31 failures from 31 different IPv4 clients, none over the per-client limit.
	for i := 0; i < 31; i++ {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"nope"}`))
		req.RemoteAddr = fmt.Sprintf("10.0.0.%d:1", i+1)
		mux.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"hunter2"}`))
	req.RemoteAddr = "10.9.9.9:1"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429 once the account-wide limit is hit", rec.Code)
	}
}

func TestIPv6ClientsGroupedBy64(t *testing.T) {
	mux, _ := testHandler(t)
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"nope"}`))
		req.RemoteAddr = fmt.Sprintf("[2001:db8:1:2::%x]:1", i+1)
		mux.ServeHTTP(httptest.NewRecorder(), req)
	}
	same := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"hunter2"}`))
	same.RemoteAddr = "[2001:db8:1:2:ffff::9]:1"
	if rec := httptest.NewRecorder(); func() int { mux.ServeHTTP(rec, same); return rec.Code }() != http.StatusTooManyRequests {
		t.Error("another address in the same /64 must share the limit")
	}
	other := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"hunter2"}`))
	other.RemoteAddr = "[2001:db8:1:3::1]:1"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, other)
	if rec.Code != http.StatusNoContent {
		t.Errorf("a different /64 was blocked: %d", rec.Code)
	}
}

func TestClientKey(t *testing.T) {
	for addr, want := range map[string]string{
		"1.2.3.4:5":                 "1.2.3.4",
		"[2001:db8:1:2::7]:5":       "2001:db8:1:2::/64",
		"[::ffff:1.2.3.4]:5":        "1.2.3.4",
		"[2001:db8:1:2:aa:bb::1]:5": "2001:db8:1:2::/64",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		if got := clientKey(r); got != want {
			t.Errorf("clientKey(%s) = %s, want %s", addr, got, want)
		}
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	mux, _ := testHandler(t)
	rec := post(t, mux, "/api/logout", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("cookie not cleared: %q", rec.Header().Get("Set-Cookie"))
	}
}

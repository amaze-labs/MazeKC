// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func testHandler(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	hash, err := HashPasswordWithCost("hunter2", bcrypt.MinCost)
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

func TestGlobalFailuresPaceButNeverBlockOwner(t *testing.T) {
	hash, _ := HashPasswordWithCost("hunter2", bcrypt.MinCost)
	h := NewHandler(hash, testSessions(t))
	var slept []time.Duration
	h.sleep = func(_ context.Context, d time.Duration) { slept = append(slept, d) }
	mux := http.NewServeMux()
	h.Mount(mux)
	login := func(addr, pw string) int {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+pw+`"}`))
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	// 100 failures, each from its own /64.
	for i := 0; i < 100; i++ {
		if c := login(fmt.Sprintf("[2001:db8:%x::1]:1", i+1), "nope"); c != http.StatusUnauthorized {
			t.Fatalf("failure %d: status %d, want 401", i, c)
		}
	}
	slept = nil
	if c := login("203.0.113.9:1", "hunter2"); c != http.StatusNoContent {
		t.Fatalf("owner's correct password: status %d, want 204", c)
	}
	if len(slept) != 1 || slept[0] != 5*time.Second {
		t.Errorf("sleeps = %v, want one 5s pacing delay", slept)
	}
}

func TestConcurrentGuessesLimitedPerKey(t *testing.T) {
	h := NewHandler("unused", testSessions(t))
	h.sleep = func(context.Context, time.Duration) {}
	var verifies, inFlight, maxInFlight atomic.Int32
	h.verify = func(string, string) bool {
		n := inFlight.Add(1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		verifies.Add(1)
		time.Sleep(5 * time.Millisecond)
		inFlight.Add(-1)
		return false
	}
	mux := http.NewServeMux()
	h.Mount(mux)
	var wg sync.WaitGroup
	var tooMany atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"nope"}`))
			req.RemoteAddr = "1.2.3.4:1"
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code == http.StatusTooManyRequests {
				tooMany.Add(1)
			}
		}()
	}
	wg.Wait()
	if v := verifies.Load(); v != 5 {
		t.Errorf("%d verifications ran, want exactly 5 (the per-key limit)", v)
	}
	if tooMany.Load() != 15 {
		t.Errorf("%d requests got 429, want 15", tooMany.Load())
	}
	if m := maxInFlight.Load(); m != 1 {
		t.Errorf("max concurrent verifications = %d, want 1", m)
	}
}

func TestIPv6ClientsGroupedBy56(t *testing.T) {
	mux, _ := testHandler(t)
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"nope"}`))
		req.RemoteAddr = fmt.Sprintf("[2001:db8:1:2::%x]:1", i+1)
		mux.ServeHTTP(httptest.NewRecorder(), req)
	}
	same := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"hunter2"}`))
	same.RemoteAddr = "[2001:db8:1:ff:ffff::9]:1"
	if rec := httptest.NewRecorder(); func() int { mux.ServeHTTP(rec, same); return rec.Code }() != http.StatusTooManyRequests {
		t.Error("another address in the same /56 must share the limit")
	}
	other := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"hunter2"}`))
	other.RemoteAddr = "[2001:db8:2:3::1]:1"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, other)
	if rec.Code != http.StatusNoContent {
		t.Errorf("a different /56 was blocked: %d", rec.Code)
	}
}

func TestClientKey(t *testing.T) {
	for addr, want := range map[string]string{
		"1.2.3.4:5":                  "1.2.3.4",
		"[2001:db8:1:2::7]:5":        "2001:db8:1::/56",
		"[::ffff:1.2.3.4]:5":         "1.2.3.4",
		"[2001:db8:1:ff:aa:bb::1]:5": "2001:db8:1::/56",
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

func TestPacedVerificationsAreSerialised(t *testing.T) {
	h := NewHandler("unused", testSessions(t))
	var mu sync.Mutex
	var events []string
	sleeping := make(chan struct{}, 2)
	release := make(chan struct{})
	h.sleep = func(context.Context, time.Duration) {
		mu.Lock()
		events = append(events, "sleep")
		mu.Unlock()
		sleeping <- struct{}{}
		<-release
	}
	h.verify = func(string, string) bool {
		mu.Lock()
		events = append(events, "verify")
		mu.Unlock()
		return false
	}
	mux := http.NewServeMux()
	h.Mount(mux)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`))
			req.RemoteAddr = fmt.Sprintf("10.0.0.%d:1", i+1)
			mux.ServeHTTP(httptest.NewRecorder(), req)
		}()
	}
	<-sleeping // the first request is inside its delay, holding the slot
	select {
	case <-sleeping:
		t.Fatal("the second request began its delay while the first held the slot")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(events, ","); got != "sleep,verify,sleep,verify" {
		t.Errorf("events = %s, want sleep,verify,sleep,verify", got)
	}
}

func TestQueueIsBounded(t *testing.T) {
	h := NewHandler("unused", testSessions(t))
	h.sleep = func(context.Context, time.Duration) {}
	h.verify = func(string, string) bool { return false }
	mux := http.NewServeMux()
	h.Mount(mux)
	h.verifySem <- struct{}{} // the slot is taken
	codes := make(chan int, maxWaiting)
	for i := 0; i < maxWaiting; i++ {
		go func() {
			req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`))
			req.RemoteAddr = fmt.Sprintf("10.0.1.%d:1", i+1)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			codes <- rec.Code
		}()
	}
	for h.waiting.Load() != maxWaiting {
		time.Sleep(time.Millisecond)
	}
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`))
	req.RemoteAddr = "10.0.2.1:1"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("9th waiter got %d, want 429", rec.Code)
	}
	<-h.verifySem // free the slot; the queued eight finish
	for i := 0; i < maxWaiting; i++ {
		if c := <-codes; c != http.StatusUnauthorized {
			t.Errorf("queued request got %d, want 401", c)
		}
	}
}

// M7: login and logout refuse what a browser sends on behalf of another site.
func TestStateChangingPostsAreSameOrigin(t *testing.T) {
	mux, _ := testHandler(t)
	send := func(path string, hdr map[string]string) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"password":"hunter2"}`))
		req.Host = "kubemaze.example.com"
		req.RemoteAddr = "1.2.3.4:5555"
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, path := range []string{"/api/login", "/api/logout"} {
		for _, c := range []struct {
			hdr  map[string]string
			want int
		}{
			{map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusNoContent},
			{map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
			{map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
			{map[string]string{"Sec-Fetch-Site": "none"}, http.StatusForbidden},
			// Sec-Fetch-Site decides when present, whatever Origin says.
			{map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://kubemaze.example.com"}, http.StatusForbidden},
			// Older browsers: Origin against Host.
			{map[string]string{"Origin": "https://kubemaze.example.com"}, http.StatusNoContent},
			{map[string]string{"Origin": "https://evil.example.net"}, http.StatusForbidden},
			{map[string]string{"Origin": "null"}, http.StatusForbidden},
			// Not a browser: neither header.
			{nil, http.StatusNoContent},
		} {
			if got := send(path, c.hdr); got != c.want {
				t.Errorf("POST %s %v = %d, want %d", path, c.hdr, got, c.want)
			}
		}
	}
}

// X2: a client that gives up while queued for the verification slot (or
// while paced) has spent an attempt: its reservation is kept and the pacer
// records a failure.
func TestAbandonedLoginCountsAsFailure(t *testing.T) {
	h := NewHandler("unused", testSessions(t))
	h.sleep = func(context.Context, time.Duration) {}
	h.verify = func(string, string) bool { return false }
	mux := http.NewServeMux()
	h.Mount(mux)
	h.verifySem <- struct{}{} // the slot is taken: every login queues
	t0 := h.now()
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`)).WithContext(ctx)
		req.RemoteAddr = "10.0.3.1:1"
		done := make(chan struct{})
		go func() { mux.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
		for h.waiting.Load() != 1 {
			time.Sleep(time.Millisecond)
		}
		cancel()
		<-done
	}
	<-h.verifySem
	if d := h.pacer.Delay(t0); d < 5*100*time.Millisecond {
		t.Errorf("pacer delay after five abandoned logins = %s, want at least 500ms", d)
	}
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`))
	req.RemoteAddr = "10.0.3.1:1"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("after five abandoned logins: %d, want 429", rec.Code)
	}

	// Abandoned during the pacing delay: the same.
	h2 := NewHandler("unused", testSessions(t))
	h2.verify = func(string, string) bool { t.Error("verified after the client left"); return false }
	ctx, cancel := context.WithCancel(context.Background())
	h2.sleep = func(context.Context, time.Duration) { cancel() }
	mux2 := http.NewServeMux()
	h2.Mount(mux2)
	req = httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"x"}`)).WithContext(ctx)
	req.RemoteAddr = "10.0.4.1:1"
	mux2.ServeHTTP(httptest.NewRecorder(), req)
	if h2.pacer.Delay(h2.now()) == 0 {
		t.Error("pacer recorded no failure for a login abandoned while paced")
	}
	if !h2.limiter.Reserve("10.0.4.1", h2.now()) {
		t.Fatal("limiter full after one attempt")
	}
	if n := len(h2.limiter.hits["10.0.4.1"]); n != 2 {
		t.Errorf("reservations for the address = %d, want 2 (the abandoned one kept)", n)
	}
}

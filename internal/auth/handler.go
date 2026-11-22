// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// maxWaiting bounds the queue for the verification slot; beyond it a login
// gets 429 at once instead of piling up goroutines.
const maxWaiting = 8

// Handler serves the application login endpoints.
type Handler struct {
	passwordHash string
	sessions     *Sessions
	limiter      *Limiter      // failed logins per client
	pacer        *Pacer        // account-wide delay that grows with recent failures
	verifySem    chan struct{} // one paced verification at a time, end to end
	waiting      atomic.Int32  // requests queued for verifySem

	// Seams for tests.
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration)
	verify func(hash, password string) bool
}

// NewHandler builds the auth endpoints for the single application password.
func NewHandler(passwordHash string, sessions *Sessions) *Handler {
	return &Handler{
		passwordHash: passwordHash,
		sessions:     sessions,
		limiter:      NewLimiter(5, 15*time.Minute),
		pacer:        NewPacer(time.Minute, 100*time.Millisecond, 5*time.Second),
		verifySem:    make(chan struct{}, 1),
		now:          time.Now,
		sleep:        sleepCtx,
		verify:       VerifyPassword,
	}
}

// Require wraps next so that only requests with a valid session reach it.
func (h *Handler) Require(next http.Handler) http.Handler { return h.sessions.Require(next) }

// Mount registers the auth routes. The two state-changing ones accept only
// same-origin requests.
func (h *Handler) Mount(mux *http.ServeMux) {
	mux.Handle("POST /api/login", sameOrigin(http.HandlerFunc(h.login)))
	mux.Handle("POST /api/logout", sameOrigin(http.HandlerFunc(h.logout)))
	mux.Handle("GET /api/session", h.sessions.Require(http.HandlerFunc(h.me)))
}

// sameOrigin refuses a request a browser sent on behalf of another site: a
// Sec-Fetch-Site other than same-origin, or, from a browser too old to send
// it, an Origin whose host is not the request's. A request with neither
// header is not a browser's cross-site request (curl, scripts) and passes;
// the session cookie is SameSite=Strict for the rest of the API.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isSameOrigin(r) {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isSameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false // includes "null" (sandboxed frames, some redirects)
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	now := h.now()
	key := clientKey(r)
	// Claim the slot before the slow work: see Limiter.Reserve.
	if !h.limiter.Reserve(key, now) {
		http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}
	success := false
	defer func() {
		if success {
			h.limiter.Release(key, now)
		}
	}()
	var body struct{ Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	// Pacing, never refusal of a correct password: verifications run one at
	// a time, and the failure-driven delay is served while holding the slot,
	// so the global guess rate is at most one per (delay + bcrypt time) no
	// matter how many clients or connections the attacker has. The queue is
	// bounded; an overflowing request is turned away without counting.
	select {
	case h.verifySem <- struct{}{}:
	default:
		if h.waiting.Add(1) > maxWaiting {
			h.waiting.Add(-1)
			h.limiter.Release(key, now)
			http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
			return
		}
		select {
		case h.verifySem <- struct{}{}:
			h.waiting.Add(-1)
		case <-r.Context().Done():
			h.waiting.Add(-1)
			h.abandoned()
			return
		}
	}
	defer func() { <-h.verifySem }()
	h.sleep(r.Context(), h.pacer.Delay(h.now()))
	if r.Context().Err() != nil {
		h.abandoned()
		return
	}
	if !h.verify(h.passwordHash, body.Password) {
		h.pacer.Fail(h.now())
		http.Error(w, "invalid password", http.StatusUnauthorized)
		return
	}
	success = true
	tok, exp := h.sessions.Issue(h.now())
	h.sessions.SetCookie(w, tok, exp)
	w.WriteHeader(http.StatusNoContent)
}

// abandoned handles a client that went away while queued or paced: it
// counts as a failed attempt (the per-key reservation is kept and the pacer
// records a failure), so holding a place in the queue and leaving is never
// free. Otherwise one address could keep refilling the queue at no cost.
func (h *Handler) abandoned() {
	h.pacer.Fail(h.now())
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if claims, ok := h.sessions.Verify(c.Value, time.Now()); ok {
			h.sessions.Revoke(claims, time.Now())
		}
	}
	h.sessions.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"authenticated": true})
}

// clientKey identifies the caller for rate limiting: the address for IPv4,
// the /56 prefix for IPv6 (a subscriber owns at least a /64 and often a /56,
// so finer keys would be free to rotate).
// RemoteAddr only; add X-Forwarded-For parsing if KubeMaze ever runs behind a
// proxy that terminates many clients on one address.
func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap()
	if ip.Is6() {
		if p, err := ip.Prefix(56); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

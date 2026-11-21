// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Handler serves the application login endpoints.
type Handler struct {
	passwordHash string
	sessions     *Sessions
	limiter      *Limiter      // failed logins per client
	pacer        *Pacer        // account-wide delay that grows with recent failures
	verifySem    chan struct{} // one bcrypt verification at a time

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

// Mount registers the auth routes.
func (h *Handler) Mount(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/login", h.login)
	mux.HandleFunc("POST /api/logout", h.logout)
	mux.Handle("GET /api/session", h.sessions.Require(http.HandlerFunc(h.me)))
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
	// Pacing, never refusal: an account-wide failure burst delays every
	// verification, so an attacker can't lock the owner out, only slow
	// themselves. One verification at a time bounds the bcrypt CPU.
	h.sleep(r.Context(), h.pacer.Delay(now))
	select {
	case h.verifySem <- struct{}{}:
		defer func() { <-h.verifySem }()
	case <-r.Context().Done():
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
// the /64 prefix for IPv6 (one subscriber typically owns a whole /64, so
// per-address keys would be free to rotate).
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
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

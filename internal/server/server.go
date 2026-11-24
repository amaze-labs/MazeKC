// SPDX-License-Identifier: AGPL-3.0-or-later

// Package server wires the MazeKC route table, security headers and caching.
package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/amaze-labs/MazeKC/internal/auth"
)

// Options are the dependencies of the HTTP handler.
type Options struct {
	Auth    *auth.Handler
	API     http.Handler // every /api/ route except the ones below; behind the session
	Static  http.Handler // the PWA, everything outside /api/
	Version string
	// HSTS sends Strict-Transport-Security: set it whenever the session
	// cookie is Secure, i.e. MazeKC is served over HTTPS. Browsers ignore
	// the header over plain HTTP.
	HSTS bool
}

// hsts covers this host only: MazeKC cannot speak for its parent domain.
const hsts = "max-age=31536000"

// csp is strict on purpose: nothing but the app's own origin, no inline
// script. React sets style attributes at runtime, hence style-src-attr only.
const csp = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"style-src-attr 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'; " +
	"worker-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// New builds the complete handler: API under /api, PWA everywhere else.
func New(opts Options) http.Handler {
	api := opts.API
	if api == nil {
		api = http.HandlerFunc(notFoundJSON)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]string{"status": "ok", "version": opts.Version})
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"version": opts.Version})
	})
	opts.Auth.Mount(mux)
	mux.Handle("/api/", opts.Auth.Require(api))
	mux.Handle("/", opts.Static)

	return securityHeaders(noStoreAPI(mux), opts.HSTS)
}

// noStoreAPI guarantees no cluster state is ever cached by a browser or proxy.
func noStoreAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler, withHSTS bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if withHSTS {
			h.Set("Strict-Transport-Security", hsts)
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func notFoundJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

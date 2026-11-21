// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// CookieName holds the signed session token.
	CookieName = "kubemaze_session"
	// SessionTTL is how long a session stays valid without being reissued.
	SessionTTL = 7 * 24 * time.Hour
	// MaxLifetime is the absolute limit from the original login. Renewal
	// slides the idle expiry but can never move it past this.
	MaxLifetime = 30 * 24 * time.Hour
	// RenewAfter is the age at which a session is reissued on use, so that an
	// app opened at least once every SessionTTL stays logged in until MaxLifetime.
	RenewAfter = 24 * time.Hour
	// RequiredHeader marks a 401 as KubeMaze's own session check failing, so
	// the client can tell a dead session from any other 401. Only the
	// responses written here carry it.
	RequiredHeader = "X-KubeMaze-Auth"
)

// Claims are the signed contents of a session token.
type Claims struct {
	IssuedAt time.Time // this token's issue time (renewal moves it)
	AuthTime time.Time // the original login; renewal keeps it
	ID       string    // random, shared by a login and its renewals; what logout revokes
}

// Sessions issues and verifies signed session tokens.
type Sessions struct {
	key    []byte
	secure bool
	pwFP   string // fingerprint of the password hash: a new password kills every session

	mu      sync.Mutex
	revoked map[string]time.Time // token ID -> expiry of the entry
}

// NewSessions requires at least 32 bytes of key material. secure sets the
// Secure attribute of the cookie; turn it off only for http://localhost dev.
// Tokens are bound to passwordHash, so changing the password invalidates them.
func NewSessions(key []byte, secure bool, passwordHash string) (*Sessions, error) {
	if len(key) < 32 {
		return nil, errors.New("session key must be at least 32 bytes")
	}
	s := &Sessions{key: key, secure: secure, revoked: map[string]time.Time{}}
	s.pwFP = s.mac("pw|" + passwordHash)[:12]
	return s, nil
}

// Issue returns a token for a fresh login at now.
func (s *Sessions) Issue(now time.Time) (string, time.Time) {
	return s.issue(Claims{AuthTime: now, ID: newID()}, now)
}

// renew reissues a verified token's session with a new idle window, keeping
// its original login time and ID.
func (s *Sessions) renew(c Claims, now time.Time) (string, time.Time) {
	return s.issue(c, now)
}

func (s *Sessions) issue(c Claims, now time.Time) (string, time.Time) {
	exp := now.Add(SessionTTL)
	if limit := c.AuthTime.Add(MaxLifetime); exp.After(limit) {
		exp = limit
	}
	payload := fmt.Sprintf("%d|%d|%d|%s|%s", now.Unix(), exp.Unix(), c.AuthTime.Unix(), c.ID, s.pwFP)
	body := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return body + "." + s.mac(body), exp
}

// Verify checks signature, expiry, absolute lifetime, password binding and
// revocation.
func (s *Sessions) Verify(token string, now time.Time) (Claims, bool) {
	body, mac, found := strings.Cut(token, ".")
	if !found || !hmac.Equal([]byte(mac), []byte(s.mac(body))) {
		return Claims{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Claims{}, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 5 {
		return Claims{}, false
	}
	iat, err1 := strconv.ParseInt(parts[0], 10, 64)
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	auth, err3 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || now.Unix() >= exp {
		return Claims{}, false
	}
	c := Claims{IssuedAt: time.Unix(iat, 0), AuthTime: time.Unix(auth, 0), ID: parts[3]}
	if !hmac.Equal([]byte(parts[4]), []byte(s.pwFP)) || !now.Before(c.AuthTime.Add(MaxLifetime)) {
		return Claims{}, false
	}
	if s.isRevoked(c.ID, now) {
		return Claims{}, false
	}
	return c, true
}

// Revoke makes this process reject every token of the session with id. The
// entry is kept until the session could no longer be valid anyway.
func (s *Sessions) Revoke(c Claims, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, until := range s.revoked {
		if !now.Before(until) {
			delete(s.revoked, id)
		}
	}
	s.revoked[c.ID] = c.AuthTime.Add(MaxLifetime)
}

func (s *Sessions) isRevoked(id string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.revoked[id]
	return ok && now.Before(until)
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Sessions) mac(body string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// SetCookie writes the session cookie: HttpOnly, SameSite=Strict, Secure unless disabled.
func (s *Sessions) SetCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearCookie expires the session cookie.
func (s *Sessions) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// Require rejects unauthenticated requests and slides the session forward when
// the presented token is older than RenewAfter.
func (s *Sessions) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			unauthenticated(w)
			return
		}
		now := time.Now()
		claims, ok := s.Verify(c.Value, now)
		if !ok {
			s.ClearCookie(w)
			unauthenticated(w)
			return
		}
		if now.Sub(claims.IssuedAt) > RenewAfter {
			tok, exp := s.renew(claims, now)
			s.SetCookie(w, tok, exp)
		}
		next.ServeHTTP(w, r)
	})
}

// unauthenticated rejects a request for want of a valid KubeMaze session.
func unauthenticated(w http.ResponseWriter) {
	w.Header().Set(RequiredHeader, "required")
	http.Error(w, "unauthenticated", http.StatusUnauthorized)
}

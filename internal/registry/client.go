// SPDX-License-Identifier: AGPL-3.0-or-later

package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// requestTimeout bounds each registry request.
	requestTimeout = 20 * time.Second
	// maxBody caps what is read of any registry answer.
	maxBody = 8 << 20
	// maxTagPages bounds the pages of a tags list followed for one repository.
	maxTagPages = 20
	// maxTags bounds the release tags kept for one repository, whatever the pages hold.
	maxTags = 5000
	// hubPages: Docker Hub's tags, newest first, are read this many pages
	// of hubPageSize deep; an older tag in use is asked for by name.
	hubPages    = 5
	hubPageSize = 100
	// oldest: a build date before this is a placeholder (reproducible
	// builds write 1970-01-01), not a release date.
	oldestBelievable = 2001
)

// Errors a lookup can end with, said to the user as they are.
var (
	ErrLogin       = errors.New("Registry asks for a login — not read")
	ErrNotFound    = errors.New("Not found on the registry")
	ErrRateLimited = errors.New("Registry rate limit reached — trying later")
	ErrUnreadable  = errors.New("Registry answer not understood")
)

// client talks to registries over HTTPS, anonymously.
type client struct {
	http *http.Client
	// hubAPI is Docker Hub's API base ("https://hub.docker.com").
	hubAPI    string
	userAgent string
}

// ErrPrivateAddress: the host resolves to an address that is not public,
// and no running pod pulled an image from it.
var ErrPrivateAddress = errors.New("Registry on a private address, not pulled by any running pod — not read")

type trustedKey struct{}

// trustHost marks host (as image references write it, port included) as
// one a node pulled a running image from: a real registry, which may be on
// a private address. The dialer reads the mark from the request's context.
func trustHost(ctx context.Context, host string) context.Context {
	return context.WithValue(ctx, trustedKey{}, hostPort(host))
}

// publicOnly is a dialer that connects only to public unicast addresses,
// except to the host the context trusts (trustHost) and to always: image
// references come from whoever can create a pod, and a token realm or a
// redirect is chosen by the registry's answer, so an unchecked host would
// let either point the server at an internal address. The address checked
// is the one dialled, so a name that resolves twice (DNS rebinding) cannot
// get around it.
func publicOnly(always []string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if slices.Contains(always, strings.ToLower(addr)) {
			return d.DialContext(ctx, network, addr)
		}
		// Host and port exactly: trust in registry.example.com:443 is not
		// trust in another service on the same machine.
		trusted, _ := ctx.Value(trustedKey{}).(string)
		isTrusted := trusted != "" && trusted == strings.ToLower(addr)
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		var last error = ErrPrivateAddress
		for _, ip := range ips {
			if !dialable(ip, isTrusted) {
				continue
			}
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
}

// dialable says whether the server may connect to ip: a public address
// always; a private one (RFC 1918, IPv6 unique-local, shared 100.64/10)
// only for a trusted host. Loopback, link-local (cloud metadata),
// multicast and unspecified addresses never: a node's "localhost" is not
// the server's.
func dialable(ip netip.Addr, trusted bool) bool {
	if public(ip) {
		return true
	}
	ip = ip.Unmap()
	return trusted && (ip.IsPrivate() || cgnat.Contains(ip))
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// public reports whether ip is a global unicast address outside the
// private, shared and special ranges. An IPv6 address that carries an IPv4
// one (NAT64, 6to4) is judged by the IPv4 address; Teredo is refused.
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() {
		b := ip.As16()
		switch {
		case nat64.Contains(ip):
			return public(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		case sixToFour.Contains(ip):
			return public(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var (
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour = netip.MustParsePrefix("2002::/16")
	nonPublic = []netip.Prefix{
		cgnat,                                    // carrier-grade NAT
		netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
		netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
		netip.MustParsePrefix("192.0.2.0/24"),    // documentation
		netip.MustParsePrefix("198.51.100.0/24"), // documentation
		netip.MustParsePrefix("203.0.113.0/24"),  // documentation
		netip.MustParsePrefix("2001:db8::/32"),   // documentation
		netip.MustParsePrefix("2001::/32"),       // Teredo: an IPv4 tunnel
		netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	}
)

// newClient returns a client whose dialer checks addresses (publicOnly);
// always lists host:port pairs it may dial anyway (tests).
func newClient(userAgent string, always ...string) *client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // a proxy would dial for us, past the address check
	tr.DialContext = publicOnly(always)
	tr.MaxResponseHeaderBytes = 64 << 10
	return &client{
		http: &http.Client{
			Transport: tr,
			Timeout:   requestTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				if req.URL.Scheme != "https" {
					return errors.New("redirect away from https refused")
				}
				return nil
			},
		},
		hubAPI:    "https://hub.docker.com",
		userAgent: userAgent,
	}
}

// Dated is when a tag (or digest) was built, and the digest the tag points
// at. Released is zero when the registry does not say.
type Dated struct {
	Released time.Time
	Digest   string
}

// session carries the anonymous bearer token of one repository.
type session struct {
	host, path string
	token      string
	tried      bool
}

// get fetches u, answering a Bearer challenge once with an anonymous token.
func (c *client) get(ctx context.Context, s *session, u, accept string) (*http.Response, error) {
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.userAgent)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if s != nil && s.token != "" {
			req.Header.Set("Authorization", "Bearer "+s.token)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			if errors.Is(err, ErrPrivateAddress) {
				return nil, ErrPrivateAddress
			}
			return nil, unreachableErr(err)
		}
		if resp.StatusCode == http.StatusUnauthorized && s != nil && !s.tried {
			challenge := resp.Header.Get("WWW-Authenticate")
			drain(resp)
			s.tried = true
			if err := c.token(ctx, s, challenge); err != nil {
				return nil, err
			}
			continue
		}
		if err := statusErr(resp); err != nil {
			drain(resp)
			return nil, err
		}
		return resp, nil
	}
}

// token asks the realm of a Bearer challenge for an anonymous pull token.
// A Basic challenge, or a realm that refuses, means a login is needed.
func (c *client) token(ctx context.Context, s *session, challenge string) error {
	scheme, params := parseChallenge(challenge)
	if !strings.EqualFold(scheme, "bearer") || params["realm"] == "" {
		return ErrLogin
	}
	realm, err := url.Parse(params["realm"])
	if err != nil || realm.Scheme != "https" || realm.Host == "" {
		return ErrLogin
	}
	q := realm.Query()
	if params["service"] != "" {
		q.Set("service", params["service"])
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + s.path + ":pull"
	}
	q.Set("scope", scope)
	realm.RawQuery = q.Encode()
	resp, err := c.get(ctx, nil, realm.String(), "application/json")
	if err != nil {
		if errors.Is(err, errStatus401) {
			return ErrLogin
		}
		return err
	}
	defer drain(resp)
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		return ErrUnreadable
	}
	s.token = body.Token
	if s.token == "" {
		s.token = body.AccessToken
	}
	if s.token == "" {
		return ErrLogin
	}
	return nil
}

// parseChallenge reads `Bearer realm="…",service="…",scope="…"`.
func parseChallenge(h string) (string, map[string]string) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(h), " ")
	params := map[string]string{}
	for rest != "" {
		rest = strings.TrimLeft(rest, " ,")
		k, v, ok := strings.Cut(rest, "=")
		if !ok {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if strings.HasPrefix(v, `"`) {
			end := strings.IndexByte(v[1:], '"')
			if end < 0 {
				params[k] = v[1:]
				break
			}
			params[k] = v[1 : end+1]
			rest = v[end+2:]
		} else {
			val, after, _ := strings.Cut(v, ",")
			params[k] = strings.TrimSpace(val)
			rest = after
		}
	}
	return scheme, params
}

var errStatus401 = errors.New("401")

func statusErr(resp *http.Response) error {
	switch c := resp.StatusCode; {
	case c >= 200 && c < 300:
		return nil
	case c == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", ErrLogin, errStatus401)
	case c == http.StatusForbidden:
		return ErrLogin
	case c == http.StatusNotFound:
		return ErrNotFound
	case c == http.StatusTooManyRequests:
		return ErrRateLimited
	default:
		return answerError(c)
	}
}

// answerError is a status no other error stands for.
type answerError int

func (e answerError) Error() string { return fmt.Sprintf("Registry answered %d", int(e)) }

// aboutOneRef reports whether err may concern only the tag or digest asked
// for, so the others are still worth asking. A login, a rate limit or a
// registry that does not answer concerns them all.
func aboutOneRef(err error) bool {
	var answer answerError
	return errors.As(err, &answer) || errors.Is(err, ErrUnreadable)
}

// unreachableErr keeps a transport error short: which part failed, not the URL.
func unreachableErr(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
		return errors.New("Registry did not answer in time")
	}
	return errors.New("Registry not reachable")
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	_ = resp.Body.Close()
}

func decode(resp *http.Response, v any) error {
	defer drain(resp)
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return ErrUnreadable
	}
	return nil
}

// --- OCI distribution API ---

func (c *client) base(r Ref) string { return "https://" + r.Host + "/v2/" + r.Path }

// ociTags lists the release tags of r's repository (versionsOnly), at most
// maxTags of them over at most maxTagPages pages.
func (c *client) ociTags(ctx context.Context, s *session, r Ref) ([]string, error) {
	next := c.base(r) + "/tags/list?n=1000"
	var all []string
	for range maxTagPages {
		if len(all) >= maxTags {
			break
		}
		resp, err := c.get(ctx, s, next, "application/json")
		if err != nil {
			return nil, err
		}
		link := resp.Header.Get("Link")
		var body struct {
			Tags []string `json:"tags"`
		}
		if err := decode(resp, &body); err != nil {
			return nil, err
		}
		all = append(all, versionsOnly(body.Tags)...)
		all = all[:min(len(all), maxTags)]
		n := nextLink(link)
		if n == "" {
			break
		}
		u, err := url.Parse(next)
		if err != nil {
			break
		}
		ref, err := u.Parse(n)
		if err != nil || ref.Scheme != "https" || ref.Host != u.Host {
			break
		}
		next = ref.String()
	}
	return all, nil
}

// nextLink reads `</v2/…/tags/list?last=x&n=1000>; rel="next"`.
func nextLink(h string) string {
	for _, part := range strings.Split(h, ",") {
		target, params, ok := strings.Cut(part, ";")
		if !ok || !strings.Contains(params, `rel="next"`) {
			continue
		}
		target = strings.TrimSpace(target)
		if strings.HasPrefix(target, "<") && strings.HasSuffix(target, ">") {
			return target[1 : len(target)-1]
		}
	}
	return ""
}

const manifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

type ociManifest struct {
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform *struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Annotations map[string]string `json:"annotations"`
}

const createdAnnotation = "org.opencontainers.image.created"

// ociDate dates reference (a tag or a digest) of r: the image's creation
// time, from the index or manifest annotation when there is one, else from
// the config of the linux/amd64 image (or the first real platform).
func (c *client) ociDate(ctx context.Context, s *session, r Ref, reference string) (Dated, error) {
	resp, err := c.get(ctx, s, c.base(r)+"/manifests/"+url.PathEscape(reference), manifestAccept)
	if err != nil {
		return Dated{}, err
	}
	out := Dated{Digest: resp.Header.Get("Docker-Content-Digest")}
	var m ociManifest
	if err := decode(resp, &m); err != nil {
		return out, err
	}
	if t := believable(m.Annotations[createdAnnotation]); !t.IsZero() {
		out.Released = t
		return out, nil
	}
	if len(m.Manifests) > 0 {
		pick := m.Manifests[0].Digest
		for _, e := range m.Manifests {
			if e.Platform != nil && e.Platform.OS == "linux" && e.Platform.Architecture == "amd64" {
				pick = e.Digest
				break
			}
		}
		if pick == m.Manifests[0].Digest {
			for _, e := range m.Manifests {
				if e.Platform != nil && e.Platform.OS != "unknown" {
					pick = e.Digest
					break
				}
			}
		}
		resp, err := c.get(ctx, s, c.base(r)+"/manifests/"+url.PathEscape(pick), manifestAccept)
		if err != nil {
			return out, err
		}
		m = ociManifest{}
		if err := decode(resp, &m); err != nil {
			return out, err
		}
		if t := believable(m.Annotations[createdAnnotation]); !t.IsZero() {
			out.Released = t
			return out, nil
		}
	}
	if m.Config.Digest == "" {
		return out, nil
	}
	resp, err = c.get(ctx, s, c.base(r)+"/blobs/"+url.PathEscape(m.Config.Digest), "")
	if err != nil {
		return out, err
	}
	var cfg struct {
		Created string `json:"created"`
	}
	if err := decode(resp, &cfg); err != nil {
		return out, err
	}
	out.Released = believable(cfg.Created)
	return out, nil
}

// believable parses an RFC 3339 time, dropping placeholder dates.
func believable(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() < oldestBelievable {
		return time.Time{}
	}
	return t.UTC()
}

// --- Docker Hub ---

type hubTag struct {
	Name          string `json:"name"`
	LastUpdated   string `json:"last_updated"`
	TagLastPushed string `json:"tag_last_pushed"`
	Digest        string `json:"digest"`
	Images        []struct {
		Digest string `json:"digest"`
	} `json:"images"`
}

func (t hubTag) dated() Dated {
	d := Dated{Digest: t.Digest, Released: believable(t.TagLastPushed)}
	if d.Released.IsZero() {
		d.Released = believable(t.LastUpdated)
	}
	return d
}

// hubRepo splits a Docker Hub path into namespace and name.
func hubRepo(r Ref) (string, string, error) {
	ns, name, ok := strings.Cut(r.Path, "/")
	if !ok || strings.Contains(name, "/") {
		return "", "", ErrNotFound
	}
	return ns, name, nil
}

// hubTags reads the most recently pushed tags of a Docker Hub repository.
func (c *client) hubTags(ctx context.Context, r Ref) ([]hubTag, error) {
	ns, name, err := hubRepo(r)
	if err != nil {
		return nil, err
	}
	next := fmt.Sprintf("%s/v2/namespaces/%s/repositories/%s/tags?page_size=%d&ordering=last_updated",
		c.hubAPI, url.PathEscape(ns), url.PathEscape(name), hubPageSize)
	var all []hubTag
	for range hubPages {
		resp, err := c.get(ctx, nil, next, "application/json")
		if err != nil {
			return nil, err
		}
		var page struct {
			Next    string   `json:"next"`
			Results []hubTag `json:"results"`
		}
		if err := decode(resp, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Results...)
		if page.Next == "" || !strings.HasPrefix(page.Next, c.hubAPI+"/") {
			break
		}
		next = page.Next
	}
	return all, nil
}

// hubTag reads one tag of a Docker Hub repository.
func (c *client) hubTag(ctx context.Context, r Ref, tag string) (hubTag, error) {
	ns, name, err := hubRepo(r)
	if err != nil {
		return hubTag{}, err
	}
	u := fmt.Sprintf("%s/v2/namespaces/%s/repositories/%s/tags/%s", c.hubAPI, url.PathEscape(ns), url.PathEscape(name), url.PathEscape(tag))
	resp, err := c.get(ctx, nil, u, "application/json")
	if err != nil {
		return hubTag{}, err
	}
	var t hubTag
	return t, decode(resp, &t)
}

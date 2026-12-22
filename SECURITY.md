# Security policy

## Reporting a vulnerability

Please **don't open a public issue**. Report it privately through GitHub:
the repository's *Security* tab → *Report a vulnerability*
([direct link](https://github.com/amaze-labs/MazeKC/security/advisories/new)).

Include what you can of:

- the version (*Settings* in the app, or `GET /api/version`);
- how to reproduce it, and what an attacker gains;
- the configuration that matters (`secrets.revealValues`, the role bound to
  the cluster credentials, the reverse proxy in front).

MazeKC is maintained in spare time: reports are read and answered as soon as
possible, without a fixed deadline. A fix ships as a new release; the advisory
is published once the release is out, crediting you unless you prefer not.

## Supported versions

Only the **latest release**. Every change to `main` is released, so a fix is
never backported: upgrade to get it.

## Scope

The server and PWA (`ghcr.io/amaze-labs/mazekc`) and the example manifests in
`deploy/k8s/`.

## What MazeKC promises

- **Read-only**: it calls only `list` and `watch` on resources and `get` on
  `pods/log`. A finding that makes it send anything else to an API server is
  a vulnerability.
- **Secrets stay on the server**: every response replaces Secret values, and
  the values of a Secret's annotations except a few known to be harmless, with
  their size, and a value can leave only through the `reveal` endpoint, one at
  a time, only when `secrets.revealValues` is `true`.
- **Credentials stay on the server**: kubeconfigs, tokens and client
  certificates are never in a response, a log line or an error message.

## Deliberate trade-offs, not vulnerabilities

These are documented choices:

- **One shared password, no second factor.** `mazekc hash` refuses
  passwords shorter than 12 characters; beyond that the strength is yours to
  choose. There are no users, roles or per-person audit.
- **Login pacing can turn the owner away during an attack.** Failed logins are
  limited to five per client address per 15 minutes, and password checks are
  serialised account-wide with a delay that grows with recent failures (up to
  five seconds). At most eight logins wait for their turn; when that queue is
  full a further login gets `429` immediately. So while someone is actively
  guessing the password, the owner may also get `429` and has to retry later.
  A login that gives up while it waits (queued or paced) counts as a failed
  attempt, so holding a place in the queue is never free.
  A correct password is never *refused* by the pacing, only delayed or
  turned away at the queue, and the limiter is what bounds the guess rate at
  roughly one a few seconds however many addresses the attacker has. To expose
  MazeKC to the internet, put it behind a VPN or an authenticating proxy; do
  not rely on this limiter alone.
- **Login and logout accept only same-origin requests.** A browser request
  whose `Sec-Fetch-Site` is not `same-origin` (or, from an older browser,
  whose `Origin` does not match the host) is refused with `403`. Requests
  with neither header — curl, scripts — are not a browser acting for another
  site and pass; the rest of the API relies on the SameSite=Strict cookie.
- **The limiter keys on the connecting address**, not on `X-Forwarded-For`.
  Behind a proxy that hides client addresses every client shares one bucket.
- **Session and limiter state live in memory.** Logging out, or changing the
  password, ends sessions (see below), but the list of revoked sessions and the
  limiter's counters are lost when the process restarts. A logged-out cookie
  is therefore valid again after a restart until it expires — at most seven
  days after its last use and 30 days after login — unless the password or
  `MAZEKC_SESSION_KEY` also changed.
- **An open stream ends within a heartbeat of its session.** The live change
  stream and a followed pod log check their session every 25 seconds and
  close once it has expired, passed its 30-day limit or been logged out; the
  client's reconnect then needs a valid session. Until that check, a stream
  already open keeps running.
- **Changing the password revokes every session**, because each session is
  bound to a fingerprint of the password hash. Rotating
  `MAZEKC_SESSION_KEY` does too. There is no "sign out other devices" short
  of one of these.
- **Secret values are redacted, not removed from memory.** While anyone is
  looking at Secrets, the server's on-demand informer for that kind (dropped
  after five idle minutes) holds them as the API returns them, since it needs
  them to know their keys and sizes; redaction happens before any response. Anyone who can read
  the process's memory, or the cluster credential the role grants, can read
  them. Give MazeKC a role without `secrets` if that matters
  ([Kubernetes access](docs/kubernetes-access.md#secrets)).
- **The reader ClusterRole is broad by design, but only lists.** Its wildcard
  covers every kind, so MazeKC can show custom resources it has never heard
  of. It grants `list` and `watch` only (plus `get` on `pods/log`), so it does
  not reach `nodes/proxy`, `pods/proxy` or `pods/exec`, which the API server
  checks as `get`/`create`. It does let the credential list Secrets, values
  included: a kubeconfig made from it is only as read-only, and as discreet,
  as the role. The explicit alternative without Secrets is in
  [Kubernetes access](docs/kubernetes-access.md#secrets).
- **`secrets.revealValues: true` is a decision.** With it on, a signed-in
  session can read one Secret value at a time, and each reveal is logged by
  cluster, namespace, Secret and key (never the value). Leave it off unless you
  need it.
- **Plain HTTP when `MAZEKC_SECURE_COOKIE=false`.** That switch exists for
  `http://localhost`; with it, the session cookie can cross the network in
  clear text, and MazeKC stops sending `Strict-Transport-Security` (otherwise
  sent with a one-year `max-age`, for this host only). Never set it behind a
  real hostname.
- **Pod logs can contain anything** an application wrote, secrets included.
  MazeKC shows them to a signed-in session as it receives them.

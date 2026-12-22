# MazeKC — design

Date: 2026-11-22. Status: approved direction (A, hybrid cache); details marked *(call)* were settled by Claude and can be revisited.

## Intent

A self-hosted, **mobile-first PWA to watch several Kubernetes clusters from one screen**: every cluster's state, its nodes and capacity, every resource and its status, with logs and YAML. **Read-only.** Inspired by Nautik (iOS); the closest sibling in the Maze Labs family is MazeCD (several ArgoCD instances, triage with one hand). The project will become public, like the rest of Maze Labs.

### Goals
- One aggregated view of all clusters, worst first: what is failing, where, why.
- Drill down cluster → category → kind → object, for *every* resource type the API server offers (built-ins and CRDs).
- Object detail: status in words, facts, containers, conditions, owners and related objects, events, YAML, pod logs (current and previous run).
- Live: changes arrive without pulling to refresh.
- One small image, one binary, one config file, a login done once.

### Non-goals (for now)
- Any write: no scale, restart, delete, exec, port-forward, edit. The code has no mutating call.
- Metrics history and charts: only the instantaneous value from metrics-server.
- Multiple users, roles, OIDC.
- Helm releases, ArgoCD integration, cost, alerting.

### Anti-goals
- Leaking secrets: a stolen session or a lost phone must not hand over every Secret of every cluster.
- A heavy server: caching every object of every cluster in RAM.
- Kubeconfigs or tokens ever reaching the browser.

## Approaches considered

- **A. Hybrid cache (chosen).** Per cluster, typed informers always keep the triage set in memory (nodes, namespaces, pods, events, Deployments, StatefulSets, DaemonSets, Jobs, CronJobs); every other kind is listed on demand and followed by a dynamic informer while someone looks at it, reaped when idle. Clusters and Attention are instant and live, memory stays bounded.
- B. Pure proxy: simplest, but the aggregated screens would list every pod of every cluster on each open, slow over remote links, and the Attention badge could not update itself.
- C. Cache everything: uniform and instant, but RAM grows with ConfigMaps, Secrets and CRDs of every cluster and keeps every Secret in memory.

## Decided by the maintainer
- Public project eventually; private repo `amaze-labs/MazeKC` for now, commits straight to `main`, no push until told.
- Central backend holding the kubeconfigs, written in Go, small image.
- Secrets: keys and sizes only; values can be revealed one at a time **only** when the config enables it (`secrets.revealValues`, off by default).
- Metrics: instantaneous (metrics-server), no history.
- Approach A.

## Architecture

One Go binary (`mazekc`) in one distroless container: serves the JSON API, an SSE stream and the embedded PWA (`internal/web/dist`). Same shape as MazeCD.

```
phone/desktop PWA ──HTTPS──► mazekc ──client-go──► cluster A API server
   (React, SSE)               │  per cluster:          cluster B API server
                              │   typed informers (triage set, always on)
                              │   dynamic informers (on demand, idle-reaped)
                              │   health probe /version every 15 s
                              │   metrics-server poll every 30 s
```

### Stack *(call: same as MazeCD)*
- Go (version as MazeCD), `k8s.io/client-go` + `k8s.io/apimachinery` (Apache-2.0, AGPL-compatible) — `clientcmd` handles every kubeconfig auth form (certs, tokens, exec plugins). `golang.org/x/crypto` (bcrypt), `golang.org/x/term`, `gopkg.in/yaml.v3`. `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`, `gcr.io/distroless/static:nonroot`.
- PWA: React 19, Vite, TypeScript, Tailwind 4 (CSS-first tokens), TanStack Query, react-router, `vite-plugin-pwa`, `yaml`, `lucide-react`, fonts bundled with fontsource (Archivo variable, IBM Plex Mono) — nothing fetched from a CDN. Vitest + oxlint.
- License AGPL-3.0-or-later, SPDX header on every first-party source file. Image `ghcr.io/amaze-labs/mazekc`.

### Configuration *(call)*
`config.yaml` (path from `MAZEKC_CONFIG`, default `/etc/mazekc/config.yaml`), `${VAR}` expanded from the environment, unset variable = startup error, unknown keys = startup error.

```yaml
listen: ":8080"
clusters:
  - name: homelab            # [a-z0-9-]+, unique, used in URLs
    kubeconfig: /etc/mazekc/kubeconfigs/homelab.yaml
    context: homelab-admin   # optional, default = current-context
    color: "#7b61ff"         # optional
  - name: here
    inCluster: true          # the cluster MazeKC runs in, via its ServiceAccount
secrets:
  revealValues: false
```
Environment: `MAZEKC_CONFIG`, `MAZEKC_PASSWORD_HASH` (bcrypt, from `mazekc hash`), `MAZEKC_SESSION_KEY` (≥32 bytes, base64), `MAZEKC_SECURE_COOKIE` (default true; false only for localhost dev). Subcommands: `serve` (default), `hash`, `check` (validate config and exit), `version`.

### Auth *(call: port MazeCD's `internal/auth`)*
One password (bcrypt hash in env, checked to be a well-formed bcrypt hash at startup), HttpOnly signed session cookie with the session key, login rate limit, same-origin checks (`POST /api/login` and `/api/logout` refuse a `Sec-Fetch-Site` other than `same-origin`, else an `Origin` whose host is not the request's; SameSite=Strict covers the read API). `/healthz` and `/api/version` unauthenticated; everything else requires the session.

### Cluster access and the read-only guarantee
- The code only uses `list`, `watch` and `pods/log`. A single object (detail, owner walk, reveal, pod usage from metrics-server) is read with a list restricted to its name (`fieldSelector=metadata.name=<name>`, in its namespace), never a GET. Docs ship a `mazekc-reader` ClusterRole (`list/watch` on `*.*`, `get` on `pods/log`) and a ServiceAccount + token recipe for remote clusters. No wildcard `get`: on `*` it would also grant `nodes/proxy` and `pods/exec`. `list` on Secrets stays granted (values redacted by MazeKC; an explicit role without Secrets is documented).
- Missing permissions are not fatal: a kind the user cannot list shows as "no access" (403), the rest keeps working.

### Backend packages
- `cmd/mazekc` — flags, subcommands, signals. Thin.
- `internal/config` — schema, defaults, `${VAR}`, validation (all errors joined).
- `internal/auth` — from MazeCD.
- `internal/cluster` — `Manager` (all clusters) and `Cluster` (one connection): rest.Config from kubeconfig/in-cluster, discovery (refreshed every 10 min and on demand), typed `SharedInformerFactory` for the triage set with a transform that drops `managedFields`, health probe (`/version`, 5 s timeout, every 15 s → reachable, latency, version, last error, last seen), metrics poll (`metrics.k8s.io/v1beta1` nodes every 30 s; absent = usage null), on-demand dynamic informers keyed by GVR with a lease (each list/detail request renews it; idle 5 min → stopped). Secrets are the exception for a single object: a Secret's detail or reveal never starts or renews the Secrets informer (it would keep every Secret of the cluster in memory); it reads that Secret with a list restricted to its name, or from the informer the Secrets list keeps synced. Every informer change is reported to a change bus.
- `internal/status` — pure functions: object → `Status` for every built-in kind that has a meaningful state, plus a generic fallback (conditions `Ready`/`Available`, `status.phase`) for CRDs. Also the per-kind list columns and detail facts. Heavily unit-tested.
- `internal/api` — HTTP handlers (below), SSE stream, secret redaction, logs.
- `internal/server` — route table, security headers (strict CSP like MazeCD), no-store on `/api`.
- `internal/web` — embedded PWA, SPA fallback, cache headers.

### Status model
```ts
type State = 'ok' | 'progress' | 'warn' | 'bad' | 'done' | 'unknown'
interface Status { state: State; label: string; reason?: string; message?: string }
```
- Pod: `bad` for CrashLoopBackOff, ImagePullBackOff/ErrImagePull, CreateContainerConfigError, OOMKilled-last-and-waiting, Failed/Error, Running-but-not-ready for > 2 min; `warn` for Pending (reason from conditions/events, e.g. Unschedulable, FailedMount), Unknown node; `progress` for ContainerCreating/PodInitializing/Terminating; `done` for Succeeded; `ok` Running and ready. Label = the most specific reason (`CrashLoopBackOff`, `Not ready`, `Pending`, `Running`, `Completed`).
- Deployment/StatefulSet/DaemonSet: `bad` when available < desired and not progressing (or ProgressDeadlineExceeded), `progress` while rolling out, `ok` Available, `done`/`unknown` for scaled to 0 (`label: Scaled to 0`, state `unknown`). A StatefulSet whose scale-up is blocked (fewer replicas than desired, no rollout, a replica not ready for over the pods' 2-minute grace, judged from its cached pods) is `bad` "Unavailable" (reason `ScaleUpBlocked`), not "Rolling out". An update the controller holds back on purpose — a paused Deployment, `OnDelete` (StatefulSet, DaemonSet), the ordinals below a StatefulSet's `partition` — is not a rollout: a replica not ready/available is `bad` "Unavailable", and when all are ready with old replicas left the state is `warn` "Update pending" (message e.g. `Partition 2: 1 of 3 replicas updated`). With a partition, the ordinals at or above it roll out as usual (`progress` while updated < replicas − partition).
- Job: `progress` running, `done` complete, `bad` failed. CronJob: `ok` scheduled, `unknown` suspended, `bad` when its last job failed — judged from its newest owned Job in the cache (failed → `bad` "Last run failed", complete → "Scheduled"); without owned Jobs, from `lastScheduleTime` vs `lastSuccessfulTime` with a 2-minute grace.
- Rules that need owned objects (the two above) live in `internal/status` like every other rule (`OfOwned`); the api layer only feeds them from the triage caches.
- Node: `bad` NotReady, `warn` any pressure or cordoned (`SchedulingDisabled`), `ok` Ready.
- PVC: `ok` Bound, `warn` Pending, `bad` Lost. PV similar. Service: `ok`, `warn` "Pending" for a LoadBalancer without an external address, `warn` "No ready endpoints" when a selector matches no ready pod (on detail only, judged from the cached pods by `status.OfService`; it outranks the pending load balancer). Namespace: `progress` Terminating. Generic: Ready/Available condition True → ok, False → bad; phase mapping; else `unknown` with label `—`.

### API (JSON, all under `/api`, session required unless noted)
Resource refs in URLs: `group` is `core` for the core group; cluster-scoped objects use namespace `_`. In the JSON, an optional field (`field?: T`) is omitted when empty, never `null`; only fields typed `T | null` (summary `usage`, `Quantity.used`, category and kind counts) can be `null`.

```ts
interface ResourceRef { group: string; version: string; resource: string; kind: string; namespace?: string; name: string }
interface Event { cluster: string; type: 'Normal'|'Warning'; reason: string; message: string; count: number; firstSeen: string; lastSeen: string; object: ResourceRef; tone: 'bad'|'warn'|'unknown' }
// tone = the reason tag's colour, graded by status.EventTone: Warning with a grave reason
// (/backoff|crash|oom|kill|evict|^failed$|^error$/i) → bad, other Warning → warn, Normal → unknown.
interface Quantity { used: number|null; allocatable: number; requested: number }   // cpu in cores, memory in bytes
interface ClusterSummary {
  name: string; color: string; context?: string; reachable: boolean; synced: boolean
  error?: string; lastSeen?: string; latencyMs?: number; version?: string; distribution?: string  // "k3s", "k8s", "eks"…
  status: Status  // status.Cluster: Unreachable (unknown); "N failing" / "N nodes not ready" (bad); "N issues" (warn); Syncing (progress); Healthy (ok)
  nodes: { total: number; ready: number; status?: Status }  // status: "ready/total nodes ready", ok or bad; absent while unreachable or without nodes
  pods: { total: number; running: number; pending: number; failing: number; completed: number }
  namespaces: number
  usage: { cpu: Quantity; memory: Quantity; pods: { used: number; allocatable: number } } | null
  issues: number; topIssue?: { ref: ResourceRef; status: Status }
}
```
- `GET /healthz` (no auth) → `{status:"ok", version}`. `GET /api/version` (no auth) → `{version}`. `POST /api/login {password}`, `POST /api/logout`, `GET /api/session` — as MazeCD.
- `GET /api/clusters` → `{clusters: ClusterSummary[]}` (config order; the PWA sorts worst first by `status`).
- `GET /api/clusters/{c}/overview[?namespace=]` → `{cluster: ClusterSummary, nodes: Node[], categories: Category[], warnings: Event[]}` where `Node = {name, roles[], status, cpu: Quantity, memory: Quantity, pods, version, info}` (`info` = short line such as `nvidia.com/gpu 1`), `Category = {id: 'workloads'|'network'|'config'|'storage'|'cluster'|'custom', count: number|null, failing: number|null, pending: number|null}` (null = no kind of the category is cached yet; never 0 for unknown), warnings = Warning events of the last hour, newest first, max 20. `namespace` narrows the categories only (namespaced kinds count that namespace; cluster-scoped kinds and every other field stay cluster-wide).
- `GET /api/clusters/{c}/kinds[?namespace=]` → `{kinds: Kind[]}`, `Kind = {group, version, resource, kind, namespaced, category, count: number|null, issues: number|null}` — every listable+watchable resource from discovery, preferred version only, subresources excluded, `events` excluded (own screen). Counts known for cached kinds; with `namespace`, a namespaced kind's count and issues are that namespace's.
- `GET /api/clusters/{c}/r/{g}/{v}/{res}?namespace=&q=&node=` → `{kind, namespaced, columns: {id,label}[], items: Item[], total: number, truncated?: boolean, live: boolean, forbidden?: boolean}`. Items come worst first (state rank, then namespace, name) and are capped at 1000 after that sort; bad/warn items are never cut (the cap grows to hold them all). `total` is how many objects matched; `truncated: true` when `items` holds fewer, and the PWA says "showing 1000 of N — pick a namespace or filter". `q` (≤253 chars) keeps objects whose name or namespace contains it, case-insensitive, before the cap; the PWA sends its filter as `q` only when the unfiltered list came back truncated. `node` (pods only, else 400) keeps the pods on that node, `node=_` the pods on none: the grid's node rows open it. Cells and hints are computed only for the items sent. `Item = {name, namespace?, status, created, cells: Record<string,string>, hint?}` (`hint` = the one-line why, e.g. `14 restarts`, `FailedMount`). Per-kind columns *(call)*: Pod ready/restarts/node/age; Deployment ready/image/age; StatefulSet & DaemonSet ready/age; Job completions/duration; CronJob schedule/last run; Service type/cluster IP/ports; Ingress hosts/class; PVC capacity/class/volume; PV capacity/claim; Node roles/version; Namespace age; ConfigMap/Secret keys count; generic: age.
- `GET /api/clusters/{c}/r/{g}/{v}/{res}/{ns}/{name}` → `{ref, status, created, object, facts: {label, value, ref?}[], owners: ResourceRef[], related: {rel, ref, status?}[], containers?: Container[], conditions: {type, status, reason?, message?, good: boolean}[], events: Event[], secret?: {keys: {name, bytes}[], revealable: boolean}, usage?: {container: string, cpu: number, memory: number}[]}`. `object` has `managedFields` removed; for Secrets `data`/`stringData` values are replaced by `"<redacted: N bytes>"` and so are the values of its annotations, except a few known to be harmless (tools keep copies of the data there). `Container = {name, init, image, state: Status, ready, restarts, lastTermination?: {reason, exitCode, startedAt, finishedAt}, requests: {cpu?, memory?}, limits: {cpu?, memory?}}`. Owners: walked up `ownerReferences` (Pod → ReplicaSet → Deployment). Related *(call)*: Pod → Services selecting it, PVCs, ConfigMaps/Secrets it mounts, its Node; Deployment → ReplicaSets, Pods; Service → selected Pods; PVC → PV and Pods using it.
- `GET /api/clusters/{c}/r/core/v1/secrets/{ns}/{name}/reveal?key=` → `{value, encoding?: "base64"}` only when `secrets.revealValues`; otherwise 403. A value that is not valid UTF-8 (a keystore, a DER certificate) is sent base64-encoded with `encoding: "base64"`, and the PWA labels it so. Never cached, `no-store`. The PWA drops a revealed value when the page is hidden.
- `GET /api/clusters/{c}/logs/{ns}/{pod}?container=&previous=1&tail=500` → `{lines: {ts, text}[], truncated}`. `GET …/logs/{ns}/{pod}/stream?container=` → SSE `line` events (follow), `end` when the log ends; a broken read closes the stream without `end`, and the PWA says it broke off. At most 8 follow streams are open at once, process-wide; beyond that `429`. Logs are the only pod subresource used.
- `GET /api/attention` → `{items: {cluster, ref, status, since?, pods?, jobs?}[], unreachable: {cluster, error, lastSeen}[]}` — one item per cause, worst first: every triage object in `bad`/`warn` (pods pending under 1 min excluded), except that an object whose owner is itself listed is folded into the topmost listed owner (pods into their Job, Deployment — through the ReplicaSet, matched by `pod-template-hash` —, StatefulSet or DaemonSet; Jobs and their pods into their CronJob). `pods`/`jobs` count what was folded (omitted when 0). `ClusterSummary.issues` counts these causes; the per-kind and per-category counts still count every object.
- `GET /api/podgrid` → `{clusters: {cluster, reachable, synced, lastSeen?, error?, counts: CellCounts, nodes: {name, status, counts}[], unscheduled: CellCounts | null, namespaces: {name, counts}[]}[]}` with `CellCounts = {bad, warn, progress, ok, done, unknown}` — pod counts per display state for the Clusters grid view, from the triage cache, never a pod. Nodes include those without pods (a pod on a node missing from the cache gets a row of status `unknown`); namespaces only those with pods; both worst first (a node by the worse of its own state and its pods'), then by name. See `2026-11-22-pod-grid-design.md`.
- `GET /api/events?cluster=&type=Warning|all` → `{events: Event[]}` newest first, max 300, from the cached events.
- `GET /api/search?q=` → `{results: {cluster, ref, status}[]}` (max 50) over the cached kinds of every cluster plus namespaces and nodes.
- `GET /api/stream` → SSE. `event: clusters` and `event: changed` with `{cluster, group, version, resource, namespace}` (JSON `group` is `""` for core), coalesced over a 1 s window (each key at most once per window). The PWA turns them into TanStack Query invalidations; payloads are never diffs. Heartbeat comment every 25 s; at a heartbeat after the session has ended (expired, past its cap, logged out) the stream is closed instead, as is a log follow stream, and the reconnect meets the 401. A client that falls more than 256 changes behind has some dropped; the server then closes its stream rather than send an incomplete set, and the PWA's reconnect invalidates everything, as after any break. The PWA closes the stream while hidden.

### PWA
Screens as rendered on the Doop canvas *MazeKC*: 01 Clusters, 02 Cluster, 03 Workloads › Pods (kind chips), 04 Object detail (Overview · YAML · Events · Logs for pods), 05 Logs, 06 Desktop three-pane (≥1024 px: clusters + categories rail, list, detail). Tabs: Clusters · Attention · Search · Events · Settings. Settings: theme auto/light/dark, the configured clusters (read-only), version, sign out. Light and dark themes with the family tokens (see `CLAUDE.md`), brand violet `#9b87ff` only on logo and current-tab marker. Logo A ("Hub"). Namespace picker per cluster (remembered per cluster in localStorage). Offline: app shell cached; data shows "offline" instead of stale numbers presented as live.

### Dev and tests
- Go unit tests with client-go fakes for status, summaries, redaction, attention, config, auth.
- `dev/` harness *(call)*: a disposable k3s in Docker (`dev/k3s/compose.yaml`, two clusters on different ports) seeded with **invented** workloads (`dev/k3s/seed/`) including a crash-looping pod, a pending pod, a failing job, a degraded deployment and a CRD; a script writes their kubeconfigs and a `dev/config.yaml`. Screenshots for the README come from there, never from a real cluster.
- PWA: Vitest for the pure helpers (formatting, sorting, status mapping), Playwright walk-through of every screen at phone and desktop size.

## Images (added 2026-12-15)

The maintainer wanted to see **what needs updating**: every image running, the version in use, and how old it is. Mock-ups: Doop canvas *MazeKC*, frames 10–13.

**Decided by the maintainer.** The server reads registries (a first: until now it talked only to API servers), anonymously, no credentials for now. The colour is the age of the **release in use**, on every image, newer release or not: ok within 30 days, warn within 60, bad after (`status.ImageAge`). Also flag projects that look unmaintained. Images is a sixth tab; the list filters by cluster on the phone too. Approach A: the registries are the only source of dates (no GitHub releases).

**Calls by Claude.**
- `internal/registry`: image references parsed and normalised like the runtimes do; `images.mirrors` maps a pull-through cache (host, optional path prefix) to its upstream, which lists every tag. OCI distribution API with an anonymous Bearer token for every registry but Docker Hub, read through `hub.docker.com`'s API (an anonymous manifest read on Docker Hub counts as a pull). HTTPS only, the token realm too; answers capped at 8 MiB, at most 5000 release tags kept per repository, one 2-minute deadline per repository read. Only public addresses are dialled (checked on the IP dialled, no HTTP proxy): image references are written by whoever can create a pod, and token realms and redirects by the registry, so an unchecked host would be an SSRF. The exception, the maintainer's idea: a host a node pulled a running pod's image from is a real registry and may be on a private address. "Pulled" = the container status imageID holds a repository digest of the very repository the spec names (same host and path, the same digest when the spec pins one; a bare local image ID does not count), and no mirror applied. The trust covers that host and port only (443 by default), not a realm or redirect elsewhere, nor another port of the same machine, and opens private ranges only (RFC 1918, ULA, 100.64/10): never loopback or link-local, since a node's localhost is not the server's. NAT64 and 6to4 addresses are judged by the IPv4 they carry; Teredo is refused.
- Release date = the image's build time: the `org.opencontainers.image.created` annotation, else the linux/amd64 config's `created`; dates before 2001 (reproducible builds) are unknown. Docker Hub: the tag's last push. A tag that is not a release number (`latest`) is dated by the digest running.
- Newer releases compare within a series: same `v` habit, same number of components, same suffix (`8.4.0-alpine` only with `-alpine`), so a floating `17` or a `17.8-rc1` is never "newer" than `16.4`. "Same line" = the newest with the same major when the newest is in another. Unmaintained = no known release for over a year (`status.Unmaintained`).
- In memory only: each repository read when it first runs, then every `images.refresh` (6 h); a failure retried after 30 min; forgotten a day after it stops running; at most 4 read at once. Requests never wait for a registry: `/api/images` and `/api/images/detail` read the triage caches and this memory only; an `images` stream event says when the registry data changed.
- What runs: every container (init too) of every cached pod, counted under its topmost cached owner, plus the templates of workloads without pods (scaled to zero, CronJobs between runs). The digest comes from the pod's container status.
- Desktop: the cluster filter sits in the screen, as on the phone, not in the rail.

## Left to the builder
Exact visual details within the canvas; per-kind columns beyond the list above; how much of `related` each kind gets in v1; CI workflows (copied from MazeCD, not exercised until the first push).

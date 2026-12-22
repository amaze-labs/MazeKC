# CLAUDE.md

Project context for Claude Code working on **MazeKC** — a self-hosted, mobile-first PWA to watch several Kubernetes clusters from one screen: every resource and its state, **read-only**.

This file holds what applies everywhere. The design and the decisions behind it are in `docs/superpowers/specs/2026-11-22-mazekc-design.md` (read it before changing anything structural); internal plans live next to it in `docs/superpowers/plans/`. User documentation is in `docs/`. The visual reference is the design canvas **MazeKC** (Doop, reachable only from the maintainers' network).

## Stack

- **Backend**: Go (version in `go.mod`), `net/http` `ServeMux` with Go 1.22+ patterns — no router, no framework. Kubernetes through `k8s.io/client-go` / `k8s.io/apimachinery` (`clientcmd` for kubeconfigs, typed informers for the triage set, dynamic informers for everything else). Other modules: `golang.org/x/crypto` (bcrypt), `golang.org/x/term`, `gopkg.in/yaml.v3`. A new dependency needs a good reason and an AGPLv3-compatible licence, recorded in `THIRD-PARTY-NOTICES.md`.
- **Frontend**: React 19 + Vite + TypeScript + Tailwind 4 (CSS-first — tokens in `web/src/index.css`, no `tailwind.config.js`). Server state: TanStack Query, invalidated by the SSE stream. Routing: react-router. PWA via `vite-plugin-pwa`. Fonts bundled with fontsource (Archivo variable, IBM Plex Mono): nothing is fetched from a CDN. Tests: Vitest; lint: oxlint.
- **Deployment**: one static binary (`CGO_ENABLED=0`) serving the API, the SSE stream and the embedded PWA (`internal/web/dist`, written by `npm run build`), in `gcr.io/distroless/static:nonroot`. No shell in the image, so no `HEALTHCHECK`: probes hit `/healthz` from outside. One YAML config file, secrets via `${VAR}` from the environment.

## Repository layout

- `cmd/mazekc/` — subcommands `serve` (default), `hash`, `check`, `version`; flags, logger, signals. Thin; keep it that way.
- `internal/config/` — schema, defaults, `${VAR}` expansion (unset = startup error), unknown keys rejected, validation collecting every error.
- `internal/auth/` — password (bcrypt), signed session cookie, login rate limit. Ported from MazeCD: keep the two in step when one is fixed.
- `internal/cluster/` — `Manager` and one `Cluster` per configured cluster: connection, discovery, health probe, metrics poll, typed informers (triage set), on-demand dynamic informers with leases, the change bus.
- `internal/status/` — pure functions: object → `Status`, list columns, detail facts. Every rule has a test.
- `internal/api/` — the JSON handlers, the SSE stream, secret redaction, logs.
- `internal/registry/` — release dates and newer tags for the Images screen: reads the registries of the running images over HTTPS, anonymously, dialling only public addresses (the one exception is in `docs/configuration.md`, "Registry lookups"), and keeps the answers in memory.
- `internal/server/` — route table, security headers / CSP, `no-store` on `/api`.
- `internal/web/` — the embedded PWA and its SPA fallback.
- `web/` — the PWA source: `src/screens/`, `src/components/`, `src/lib/` (helpers and hooks; the ones with logic have a `.test.ts` beside them), `scripts/` (the Playwright walk-through `npm run shoot` and the README screenshots `npm run readme-shots`).
- `dev/` — the k3s-in-Docker harness and its INVENTED seed workloads (`dev/k3s/`), and `dev/run.sh`, which builds the PWA and the binary and serves them against it.
- `deploy/k8s/` — example manifests: MazeKC in a cluster with the read-only ClusterRole.
- `docs/` — `installation.md`, `configuration.md` (every key and env var — a new one goes there in the same commit), `kubernetes-access.md` (RBAC, ServiceAccount tokens for remote clusters), `development.md`. `docs/images/` are the README screenshots, taken from the dev harness. `docs/superpowers/` holds internal specs and plans, not user docs.
- `docker/` — `Dockerfile` (3 stages: web, go, distroless) and a compose file that builds from source.
- `LICENSE` (AGPL-3.0-or-later, like the other Amaze Labs projects), `THIRD-PARTY-NOTICES.md`.

## Working on this repository

1. **Commits straight to `main`; push only when the maintainer asks.** No feature branches. Every push to `main` is a release: the pipeline turns the commit types since the last tag into the version. Dependabot PRs are not merged on GitHub: their commits are brought into `main` locally (regenerating `web/package-lock.json` with npm 11 when they conflict, so its `libc` fields stay) and go out with the next push; then close the PRs (Dependabot also closes them once it sees `main` up to date).
2. **Commit messages**: conventional commits, lower-case imperative subject, scope where it helps (`cluster`, `status`, `api`, `auth`, `config`, `web`, `dev`, `docs`), with this co-author trailer:
       Co-authored-by: Claude <noreply@anthropic.com>
   The TYPE must describe THIS change, not echo the commits around it: the release pipeline turns it into the version (`feat:` = minor, `type!:` = major, anything else = patch). `feat:` only for something a user can now do or see that they couldn't before; a tweak, a correction, a reworded label is `fix:`; `docs:` / `chore:` / `refactor:` / `test:` / `ci:` / `build:` for what changes no behaviour. Decide the type from the diff before writing the subject.
3. **Nothing personal, anywhere**: the repo is public. Commits, tests, fixtures, config examples, seed workloads and screenshots carry nothing from a real installation — no real cluster names, hostnames, domains, IPs, namespaces, image names, usernames or tokens. When an example helps, invent a neutral one (`homelab`, `edge-pi`, `cloud-arm`, `photo-ml`, `registry.example.com`, `10.42.0.0/16`). Never point the dev tools or a screenshot at a real cluster.
4. **SPDX header on every new first-party source file**: `// SPDX-License-Identifier: AGPL-3.0-or-later` (Go/TS) or the comment form of the language, on the first line.
5. **Screenshots come from the dev harness**: `docs/images/` are taken from the k3s seed (`dev/k3s/seed/`) with `npm run readme-shots`: phone size (390×844, DPR 2) in light and dark, desktop (1440×900) in light. Renaming or dropping a seeded object means retaking the screenshots that show it.

## Local dev quick reference

- Backend: `go run ./cmd/mazekc` with `MAZEKC_CONFIG`, `MAZEKC_PASSWORD_HASH` (`go run ./cmd/mazekc hash`), `MAZEKC_SESSION_KEY` (`openssl rand -base64 32`), `MAZEKC_SECURE_COOKIE=false` for http://localhost.
- Frontend: `cd web && npm ci && npm run dev` (Vite on :5173, proxying `/api` to :8080).
- Clusters to look at: `dev/k3s/up.sh` starts two disposable k3s clusters in Docker, seeds them and writes `dev/config.yaml`; `dev/k3s/down.sh` removes them.
- The gate before every commit that touches code: `go vet ./... && go test -race ./...`; `cd web && npm run lint && npm test && npm run build`.
- `go run ./cmd/mazekc check` validates a config and exits — use it after any config-schema change.

## Configuration single source of truth

- A config key exists in exactly three places: the struct in `internal/config`, its default/validation there, and its row in `docs/configuration.md`. Unknown keys fail at startup, so keep the doc in step in the same commit.
- `${VAR}` expansion happens on the raw text; an unset variable is a startup error — never soften it into an empty string.
- Don't duplicate defaults in the compose file or the Dockerfile: compose only passes variables through (`:?` to fail fast).

## Security contract (immutable)

- **Read-only, by construction.** The code calls only `list`, `watch` and the `pods/log` subresource; a single object is read with a list restricted to its name (`fieldSelector=metadata.name=`), never a GET, so the shipped `mazekc-reader` ClusterRole grants no `get` (on `*` it would reach `nodes/proxy` and `pods/exec`). Never add a get/create/update/patch/delete/exec/port-forward call, not even behind a flag, without a design change agreed with the maintainer. Docs ship the matching `mazekc-reader` ClusterRole.
- **The browser never talks to an API server.** Kubeconfigs, tokens and client certificates live only in the server process and never appear in a response, a log line or an error message (strip URLs' userinfo, never log a rest.Config).
- **Secret values never leave the server by default.** Every response that carries a Secret replaces `data` / `stringData` values with `<redacted: N bytes>` and does the same to the value of every annotation outside `harmlessAnnotations` (tools keep copies of the object, or a value, there). One value at a time can be revealed only through the dedicated `reveal` endpoint, only when `secrets.revealValues: true`, never cached. Lists never carry values. This also covers any object that embeds a Secret (e.g. a CRD) only as far as the server can know: keep redaction in one function, `redact` in `internal/api`, and test it.
- **Strict CSP** and the other security headers set in `internal/server`; no inline script, no external origins. Never add `'unsafe-inline'` for scripts.
- One password, one session cookie (HttpOnly, Secure unless `MAZEKC_SECURE_COOKIE=false`, SameSite=Strict), login rate limit. Besides the static PWA, only `/healthz`, `/api/version`, `POST /api/login` and `POST /api/logout` work without a session.

## Architecture invariants

- **Approach A, hybrid cache**: the triage set (nodes, namespaces, pods, events, Deployments, StatefulSets, DaemonSets, Jobs, CronJobs) is always cached by typed informers per cluster; every other kind is served by an on-demand dynamic informer with a lease renewed by each request and stopped after 5 idle minutes. Don't turn the on-demand path into "cache everything", and don't make the aggregated screens (Clusters, Attention, Search) query an API server per request.
- **Informers drop `managedFields`** (transform) — memory is the budget that matters.
- **Status is computed in one place** (`internal/status`) and sent with every object; the PWA never recomputes a state from raw fields. A new rule comes with its test.
- **The stream carries invalidations, not data**: `clusters` and `changed {cluster, group, version, resource, namespace}`, debounced. The PWA refetches through TanStack Query. Don't start sending diffs.
- **An unreachable cluster never breaks the others**: every per-cluster call has a timeout, every handler reports a cluster's error inside its own entry, and the last known state is shown with its age, never as live.
- **The look is the Maze family's** (MazeCD v2 is the model): Archivo for language (names, titles, verdicts), IBM Plex Mono for machine facts (namespaces, versions, counts, ages, labels); white cards (radius 14) on a cool grey ground, small uppercase mono labels over values, states as badges (filled only for the grave one), the selected segment and the primary button in solid ink. Light theme leads; dark is the twin. Colours are tokens with one name and a light and a dark value in `web/src/index.css`; components use only the names. MazeKC's own colour is violet — the logo (`--color-logo`, `#9b87ff` in both themes) and the current-tab marker (`--color-brand`, `#7b61ff` light, `#9b87ff` dark) — **never on a status**. Check every UI change at phone width and at desktop width, light AND dark.

## When in doubt

- For a change that touches multiple areas, prefer ONE commit per logical concern. Easy to revert.
- If the user asks for a generic "audit", deliver a punch list grouped by severity (BLOCKER / HIGH / MEDIUM / LOW) with `file:line` references, not vague critiques.
- If a feature design implies a UX choice the user hasn't explicitly made, ASK first with a short clarifying question, then build it.

# Third-party notices

MazeKC is licensed under the GNU Affero General Public License v3.0 or later
(see [LICENSE](LICENSE)). It includes, and links against, the components below.
Every one is under a licence compatible with the AGPL-3.0-or-later (permissive
licences, and the Apache License 2.0, which is compatible with version 3 of the
GPL family). Each project's licence text is in its source; when you distribute
the binary or image, those texts and copyright notices travel with the
components as their licences require.

Versions are those in `go.mod` / `web/package-lock.json` when this file was
last updated; `go list -m all` and `npm ls --omit=dev --all` give the current
ones.

## Go modules (compiled into the binary)

Direct dependencies:

| Module | Licence |
| --- | --- |
| `k8s.io/client-go`, `k8s.io/api`, `k8s.io/apimachinery` | Apache-2.0 |
| `k8s.io/klog/v2`, `k8s.io/utils` | Apache-2.0 |
| `golang.org/x/crypto` (bcrypt), `golang.org/x/term` | BSD-3-Clause |
| `gopkg.in/yaml.v3` | MIT and Apache-2.0 (the libyaml port keeps its MIT notice) |

Indirect dependencies, pulled in by client-go:

| Module | Licence |
| --- | --- |
| `github.com/emicklei/go-restful/v3`, `github.com/fxamacker/cbor/v2`, `github.com/josharian/intern`, `github.com/json-iterator/go`, `github.com/mailru/easyjson`, `github.com/x448/float16`, `sigs.k8s.io/yaml`, `go.yaml.in/yaml/v3` | MIT |
| `github.com/go-logr/logr`, `github.com/go-openapi/jsonpointer`, `github.com/go-openapi/jsonreference`, `github.com/go-openapi/swag`, `github.com/google/gnostic-models`, `github.com/modern-go/concurrent`, `github.com/modern-go/reflect2`, `go.yaml.in/yaml/v2`, `k8s.io/kube-openapi`, `sigs.k8s.io/json`, `sigs.k8s.io/randfill`, `sigs.k8s.io/structured-merge-diff/v6` | Apache-2.0 |
| `github.com/google/uuid`, `github.com/munnerz/goautoneg`, `github.com/spf13/pflag`, `golang.org/x/net`, `golang.org/x/oauth2`, `golang.org/x/sys`, `golang.org/x/text`, `golang.org/x/time`, `google.golang.org/protobuf`, `gopkg.in/evanphx/json-patch.v4`, `gopkg.in/inf.v0` | BSD-3-Clause |
| `github.com/davecgh/go-spew` | ISC |
| `github.com/pmezard/go-difflib` | BSD-3-Clause |

The Go standard library and runtime are BSD-3-Clause.

## npm packages (bundled into the PWA)

| Package | Licence |
| --- | --- |
| `react`, `react-dom`, `scheduler` | MIT |
| `react-router`, `react-router-dom`, `cookie`, `set-cookie-parser` | MIT |
| `@tanstack/react-query`, `@tanstack/query-core` | MIT |
| `lucide-react` (icons) | ISC; the icons derived from Feather are MIT |
| `workbox-*` (the service worker `vite-plugin-pwa` generates, with Workbox's `core`, `precaching`, `routing`, `strategies` and `window` modules inlined or imported) | MIT |

Build tools (Vite, TypeScript, Tailwind CSS, Vitest, oxlint, Playwright, sharp,
`vite-plugin-pwa` itself) run at build time only and are not distributed.

## Fonts (bundled, served from the app itself)

| Font | Package | Licence |
| --- | --- | --- |
| Archivo (variable) | `@fontsource-variable/archivo` | SIL Open Font License 1.1 |
| IBM Plex Mono | `@fontsource/ibm-plex-mono` | SIL Open Font License 1.1 |

The OFL permits bundling and redistributing the fonts with software, provided
they are not sold on their own and keep their licence; the fontsource packages
carry the licence files and copyright notices.

## Container base image

The runtime image is `gcr.io/distroless/static:nonroot`: the distroless build
files are Apache-2.0, and the image contains only a few Debian-derived files
(CA certificates under MPL-2.0 and others, timezone data, `/etc/passwd`
entries) — no shell and no package manager. The build stages use
`node:26-alpine` and `golang:1.27-alpine`; nothing from them except the compiled
output reaches the final image.

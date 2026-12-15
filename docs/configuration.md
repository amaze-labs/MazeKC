# Configuration

MazeKC has two inputs: a YAML file listing the clusters, and a few
environment variables for the secrets. Both are read **once, at start-up**.
This page is the complete reference: a key or variable that is not here does
not exist, and an **unknown key in the file stops start-up**.

- [The config file](#the-config-file)
- [Environment variables](#environment-variables)
- [Command line](#command-line)
- [Changing the configuration](#changing-the-configuration)
- [Changing the password](#changing-the-password)

## The config file

Mounted read-only at `/etc/mazekc/config.yaml` (or wherever `MAZEKC_CONFIG`
or `-config` points). `config.example.yaml` in the repository is a complete
example.

```yaml
listen: ":8080"

clusters:
  - name: homelab
    kubeconfig: /etc/mazekc/kubeconfigs/homelab.yaml
    context: homelab-reader
    color: "#7b61ff"
  - name: edge-pi
    kubeconfig: /etc/mazekc/kubeconfigs/edge-pi.yaml
  - name: here
    inCluster: true

secrets:
  revealValues: false

images:
  enabled: true
  refresh: 6h
  mirrors:
    - host: mirror-ghcr.registry.example.com
      upstream: ghcr.io
    - host: harbor.example.com
      upstream: docker.io
      prefix: dockerhub
```

`${VAR}` anywhere in the file (comments included — the replacement runs on the
raw text) is replaced by that environment variable, so a path or a name can
come from the environment. A reference to a variable that is **unset or empty**
stops start-up and names every such variable; it is never read as an empty
string. The value is pasted in as it is, so a value holding a line break
also stops start-up (it could add keys to the file), naming the variable but
never the value; quote the reference (`"${VAR}"`) when a value may contain
` #` or `: `, which YAML would otherwise read as a comment or a key.
Validation reports every problem at once, not only the first. The
file holds a single YAML document: a second one (after a `---` line) stops
start-up rather than being ignored.

| Key | Required | Default | Purpose |
| --- | --- | --- | --- |
| `listen` | no | `:8080` | address the server listens on |
| `clusters` | yes | — | the clusters to watch; at least one |
| `clusters[].name` | yes | — | short name shown in the app and used in URLs; `[a-z0-9-]+`, unique |
| `clusters[].kubeconfig` | one of `kubeconfig` / `inCluster` | — | path to a kubeconfig file; see [Kubernetes access](kubernetes-access.md) |
| `clusters[].context` | no | the kubeconfig's `current-context` | which context of that kubeconfig to use; only with `kubeconfig` |
| `clusters[].inCluster` | one of `kubeconfig` / `inCluster` | `false` | use the ServiceAccount of the pod MazeKC runs in; cannot be combined with `kubeconfig` or `context` |
| `clusters[].color` | no | `#8b93a7` | the colour of the cluster's label in the app; exactly `#rrggbb` |
| `secrets.revealValues` | no | `false` | `true` lets the `reveal` endpoint return **one** Secret value at a time; off, no value ever leaves the server |
| `images.enabled` | no | `true` | read the registries of the images running, for the Images screen; `false` keeps the screen (the images and where they run) without release dates or newer releases, and MazeKC then contacts nothing but the clusters |
| `images.refresh` | no | `6h` | how often a repository's tags are read again; between `1h` and `168h` |
| `images.mirrors` | no | none | pull-through caches whose images are copies of another registry's: lookups go to the upstream, which lists every tag, and the image counts as the upstream one |
| `images.mirrors[].host` | yes | — | the mirror's host as image references write it, port included if any (`mirror.example.com`, `harbor.example.com:8443`); no scheme, no path |
| `images.mirrors[].upstream` | yes | — | the registry it copies: `docker.io`, `ghcr.io`, `quay.io`… |
| `images.mirrors[].prefix` | no | none | a path the mirror puts before the upstream path (a Harbor proxy project: `harbor.example.com/dockerhub/library/nginx` with prefix `dockerhub`) |

### Registry lookups

The Images screen says when the release each image runs came out and what is
newer. To know it, the server reads the **public** registries of the images
running, over HTTPS and **anonymously**: it never sends credentials, so an
image on a registry that asks for a login shows without a date. Docker Hub is
read through its own API (`hub.docker.com`), which does not count against its
pull limits; every other registry through the standard registry API. Each
repository is read when it first appears and then every `images.refresh`; a
failed read is retried after 30 minutes. Nothing is stored on disk.
Since anyone who can create a pod chooses an image's registry, the server
dials only **public** addresses (no loopback, private, link-local or shared
ranges, nor an IPv4 one wrapped in IPv6, checked on the address actually
dialled, and without going through an HTTP proxy), with one exception: a registry a node actually pulled a
running pod's image from is a real registry, and is read even on a private
address (a registry on your own network), though never on a loopback or
link-local one: a node's `localhost` is not the server's. A host that only a spec names (a
workload scaled to zero, a pod that never pulled) and every token or redirect
target on another host must be public. Mirrors listed in `images.mirrors` are
not contacted at all, their upstream is. The pod
running MazeKC therefore needs outbound HTTPS to those registries (and to
`hub.docker.com`); with a NetworkPolicy that blocks egress, allow it or set
`images.enabled: false`.

Kubeconfigs that need an external command (an exec credential plugin) are not
supported: the image has no such binary. Certificates, tokens and basic
credentials inside the kubeconfig work, and so does a proxy URL.

## Environment variables

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `MAZEKC_CONFIG` | no | `/etc/mazekc/config.yaml` | path of the config file (the `-config` flag overrides it) |
| `MAZEKC_PASSWORD_HASH` | yes | — | bcrypt hash of the sign-in password, from `mazekc hash`; the server refuses to start when it is not a well-formed bcrypt hash (usually a `.env` value without single quotes, whose `$` signs were expanded) |
| `MAZEKC_SESSION_KEY` | yes | — | base64 of at least 32 bytes: signs the session cookies (`openssl rand -base64 32`) |
| `MAZEKC_SECURE_COOKIE` | no | secure | the exact value `false` drops the cookie's `Secure` attribute, and turns off the `Strict-Transport-Security` header, for `http://localhost` trials; any other value, or none, keeps both |

There is one password and one user: MazeKC is a personal instrument, not a
multi-user service. `mazekc hash` refuses passwords shorter than 12
characters. A session lasts seven days without use, renews itself while in use
and ends at most 30 days after the login; logging out revokes it. Open live
streams (changes, a followed log) close within 25 seconds of their session
ending.

Any other variable is yours: reference it from the file as `${VAR}`.

## Command line

```
mazekc [serve|hash|check|version] [-config path]
```

| Command | What it does |
| --- | --- |
| `serve` (default) | runs the server |
| `hash` | reads a password from the terminal (or standard input) and prints its bcrypt hash |
| `check` | loads and validates the config file, prints `config ok: N cluster(s)` and exits — use it after every edit |
| `version` | prints the version |

## Changing the configuration

Adding a cluster, changing a colour, turning `revealValues` on or adding a mirror means editing
the file and **restarting the process**. In Kubernetes, edit the ConfigMap and
`kubectl rollout restart` the Deployment. Run `mazekc check -config <file>`
first to catch a typo; the same container image has it:

```bash
docker run --rm -v "$PWD/config.yaml:/c.yaml:ro" ghcr.io/amaze-labs/mazekc:latest check -config /c.yaml
```

(`check` does not open the kubeconfigs: one that cannot be read, or a `context` it does not contain, stops `serve`. A cluster that is merely unreachable does not stop anything: it is shown as unreachable and retried.)

## Changing the password

Generate a new hash, replace `MAZEKC_PASSWORD_HASH`, restart. Every session
is bound to the hash of the password that issued it, so **a new password signs
every device out**. Rotating `MAZEKC_SESSION_KEY` does the same.

# MazeKC — pod grid

Date: 2026-11-22. Status: proposed. Size: a small feature (one endpoint, one list filter, one view). Builds on `2026-11-22-mazekc-design.md`; nothing here changes its invariants. Mock-ups: Doop canvas *MazeKC*, frames 07 (by namespace), 08 (by node), 09 (by cluster).

## Intent
The maintainer wants a summary screen to read at a glance: one small square per pod, coloured by its state, so the overall health of every cluster shows without reading anything. The detail screens are fine as they are; this is about the overview.

## Goals
- A grid view on the Clusters screen: one square per pod, worst first, for every configured cluster.
- Three groupings, all available: **by node** (the default), by namespace, by cluster.
- Tapping a group leads to the pods behind it.

## Non-goals
- A pod's name on each square (hover/tap a single square). Squares are anonymous; the group is the unit you tap. Can come later if wanted.
- History or trends: the grid is the current state, like the rest of MazeKC.
- A new tab: the grid is another way to look at the Clusters screen.

## Anti-goals
- Asking an API server per request: the grid comes from the triage cache, like every aggregated screen.
- A payload that grows with the number of pods: the server sends counts, not pods.
- Showing an unreachable cluster's last known pods as if they were live.

## Approaches
1. **Counts per group from the server (chosen).** A new endpoint returns, per cluster, the pod counts per state grouped by node, by namespace and in total, in one response. Small and constant-ish payload (grows with nodes and namespaces, not pods); switching grouping is instant; squares are anonymous.
2. A compact list of every pod (name, namespace, node, state), grouped by the PWA. Gives each square a name, but the payload grows with pods and is refetched on every pod change (up to once a second during a rollout).
3. The existing per-cluster pod list: N requests, capped at 1000, carries columns the grid doesn't need. Rejected.

The maintainer picked 1.

## Decided by the maintainer
- All three groupings; **by node** is the default.
- Approach 1.

## Calls by Claude *(to check)*
- The look of frames 07–09: the legend card with counts replaces the pod summary card while the grid is shown; squares 10 px, radius 2.5, gap 2; failing is the only strong fill; groups sorted worst first, the group label coloured when it holds failing (red) or pending (amber) pods; an unreachable cluster shows outlined squares with "last seen" and its error.
- The Clusters screen still opens in List; the grid and its grouping are remembered per viewer.
- What a tap on a group opens (below), including the new `node=` filter on the pod list.

## Design

### API
`GET /api/podgrid` → `{clusters: PodGrid[]}`, in config order, session required.

```ts
interface PodCounts { bad: number; warn: number; progress: number; ok: number; done: number; unknown: number }
interface PodGrid {
  cluster: string
  reachable: boolean; synced: boolean; lastSeen?: string; error?: string
  counts: PodCounts                                         // the whole cluster
  nodes: { name: string; status: Status; counts: PodCounts }[]  // incl. nodes with 0 pods
  unscheduled: PodCounts | null                             // pods with no spec.nodeName; null when none
  namespaces: { name: string; counts: PodCounts }[]         // only namespaces with pods
}
```
- Built from the triage cache only (pods, nodes); each pod's state is `internal/status`'s, never recomputed. A pod whose node is not in the cache is counted under its `spec.nodeName` anyway, with status `unknown`.
- An unreachable cluster still sends its cached counts with `reachable: false`; a cluster never synced sends zero counts and `synced: false`.
- Per-cluster work is guarded like the other aggregated handlers (`perCluster`), so one broken cluster reports its error inside its own entry.
- The PWA invalidates it on `clusters` and on `changed` for core `pods` and `nodes`.

### List filter by node
`GET /api/clusters/{c}/r/core/v1/pods?node=<name>` keeps the pods with that `spec.nodeName`; `node=` with an empty value is not a filter, so "unscheduled" uses `node=_` (no node). Only valid on pods (400 elsewhere); validated as a DNS subdomain name. Filtered in the handler from the cache, same as `q`.

### PWA
- The Clusters screen gets two segmented controls under the subtitle: `List | Grid`, and (grid only) `node | namespace | cluster`. Both remembered in localStorage (per viewer, try/catch); with nothing stored: List, and node.
- Grid view: the legend card (counts per state across reachable clusters; "last seen" counts the unreachable ones apart), then one card per cluster (same order as the list: worst first) with its name, verdict badge, a mono meta line, and the squares:
  - **node**: one row per node — status dot, name, a one-line note (pod count, or the node's condition such as `DiskPressure` in warn), squares — plus a "no node · unscheduled" row when there are any.
  - **namespace**: one row per namespace with pods — name, squares.
  - **cluster**: one block of squares for the whole cluster, plus the top-issue line the list view already shows.
- Within a row: failing, pending, starting, unknown, running, completed. Rows sorted by their worst square, then by name.
- Taps: a node row → the pod list filtered to that node (a removable `node: <name>` chip at the top of the list); a namespace row → sets that cluster's namespace (the same remembered choice the picker uses) and opens the pod list; a cluster card → the cluster screen.
- Colours: new tokens in `web/src/index.css`, one name each with a light and a dark value (`cell-ok`, `cell-progress`, `cell-warn`, `cell-bad`, `cell-done`, `cell-unknown`, `cell-stale`). Light values from the frames: `#86c9ae`, `#7fb6dc`, `#dc9a2c`, `#b4232f`, `#d3d8de`, stale outline `#c3c9d0`. Violet never appears.
- Accessibility: each row is one link whose accessible name says it in words (`worker-03: 51 pods, 1 failing, 1 pending`); the squares are decorative.

### Tests and docs
- Go: the podgrid handler on the fixture clusters (grouping, unscheduled, unknown node, unreachable cluster, never-synced cluster), the `node=` filter (match, `_`, invalid, non-pod resource → 400).
- Vitest: the pure helpers for row sorting, legend totals and the accessible label.
- Screenshots: add the grid (by node) at phone size, light and dark, to `docs/images/` from the dev harness, and show it in the README.
- Update the API section of `2026-11-22-mazekc-design.md` with the new endpoint and the `node=` filter.

## Left to the builder
- Dark values of the cell tokens (checked for contrast against the dark card).
- Whether rows are sorted by the server or by a PWA helper (one place, tested).
- The desktop layout of the grid (wider rows; same cards).
- How a very large group wraps (rows simply grow; no cap).

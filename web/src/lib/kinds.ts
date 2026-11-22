// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * How kinds are named and ordered on screen: plurals, the short names
 * people say (PVCs, CRDs), the kubectl-style `resource.group` that names a
 * kind in a URL, and the order of the kind chips.
 */
import type { Kind, ResourceRef } from './api'

/** `Pod` → `Pods`, `Ingress` → `Ingresses`, `NetworkPolicy` → `NetworkPolicies`. */
export function kindPlural(kind: string): string {
  if (kind === 'Endpoints') return kind
  if (/[^aeiou]y$/i.test(kind)) return `${kind.slice(0, -1)}ies`
  if (/(s|x|z|ch|sh)$/i.test(kind)) return `${kind}es`
  return `${kind}s`
}

const SHORT: Record<string, string> = {
  PersistentVolumeClaim: 'PVCs',
  PersistentVolume: 'PVs',
  CustomResourceDefinition: 'CRDs',
  HorizontalPodAutoscaler: 'HPAs',
  PodDisruptionBudget: 'PDBs',
}

/** The plural as a chip says it: the short name for the long kinds. */
export const kindShort = (kind: string) => SHORT[kind] ?? kindPlural(kind)

/** The triage set, in the order a person looks at it. */
const TRIAGE = ['/pods', 'apps/deployments', 'apps/statefulsets', 'apps/daemonsets', 'batch/jobs', 'batch/cronjobs', '/nodes', '/namespaces']
const triageIndex = (k: Pick<Kind, 'group' | 'resource'>) => {
  const i = TRIAGE.indexOf(`${k.group}/${k.resource}`)
  return i < 0 ? TRIAGE.length : i
}

/** Kind chips: triage kinds first, then the most objects, then by name; unknown counts last. */
export function sortKinds(kinds: readonly Kind[]): Kind[] {
  return [...kinds].sort(
    (a, b) =>
      triageIndex(a) - triageIndex(b) ||
      (b.count ?? -1) - (a.count ?? -1) ||
      a.kind.localeCompare(b.kind) ||
      a.group.localeCompare(b.group),
  )
}

/** `pods`, `deployments.apps`, `widgets.example.com`: a kind's name in a URL. */
export const kindParam = (k: Pick<Kind, 'group' | 'resource'>) => (k.group ? `${k.resource}.${k.group}` : k.resource)

export function findKind(kinds: readonly Kind[] | undefined, param: string | null): Kind | undefined {
  if (!kinds || !param) return undefined
  return kinds.find((k) => kindParam(k) === param)
}

const ALIAS: Record<string, string> = {
  ReplicaSet: 'rs',
  Deployment: 'deploy',
  StatefulSet: 'sts',
  DaemonSet: 'ds',
  Job: 'job',
  CronJob: 'cronjob',
  Pod: 'pod',
  Node: 'node',
  Service: 'svc',
  PersistentVolumeClaim: 'pvc',
  PersistentVolume: 'pv',
}

/** `rs/photo-ml-6c9f`, `deploy/photo-ml`; other kinds by their lower-case name. */
export const refShort = (r: Pick<ResourceRef, 'kind' | 'name'>) => `${ALIAS[r.kind] ?? r.kind.toLowerCase()}/${r.name}`

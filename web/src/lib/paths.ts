// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Client routes. URLs always say `core` for the core group and `_` for a
 * cluster-scoped object, the same convention as the API.
 */
import { matchRoutes } from 'react-router-dom'
import type { CategoryId, ResourceRef } from './api'

const enc = encodeURIComponent
const seg = (group: string) => (group === '' ? 'core' : group)

export const clusterPath = (cluster: string) => `/c/${enc(cluster)}`

export const categoryPath = (cluster: string, category: CategoryId | string) => `${clusterPath(cluster)}/k/${enc(category)}`

/** `/c/:cluster/r/:group/:version/:resource`; group may be "" or "core". */
export const listPath = (cluster: string, group: string, version: string, resource: string) =>
  `${clusterPath(cluster)}/r/${enc(seg(group))}/${enc(version)}/${enc(resource)}`

/** The pods one node runs; node `_` = the pods no node runs. */
export const podsOnNodePath = (cluster: string, node: string) => `${listPath(cluster, '', 'v1', 'pods')}?node=${enc(node)}`

/** `/c/:cluster/r/:group/:version/:resource/:ns/:name`. */
export const refPath = (cluster: string, ref: Pick<ResourceRef, 'group' | 'version' | 'resource' | 'namespace' | 'name'>) =>
  `${listPath(cluster, ref.group, ref.version, ref.resource)}/${enc(ref.namespace || '_')}/${enc(ref.name)}`

/** The route of one object, as a react-router pattern. */
export const DETAIL_ROUTE = '/c/:cluster/r/:group/:version/:resource/:ns/:name'
/** Screens that list objects: on the desktop they keep a detail pane beside them. */
export const LIST_ROUTES = ['/c/:cluster/k/:category', '/c/:cluster/r/:group/:version/:resource', '/attention', '/search', '/events']

/**
 * The params of `pathname` under a route pattern, decoded as useParams gives
 * them, or null when it does not match. (matchPath leaves them encoded: a
 * ClusterRole's `system:node` would come back as `system%3Anode`.)
 */
export const routeParams = (pattern: string, pathname: string) => matchRoutes([{ path: pattern }], pathname)?.[0].params ?? null

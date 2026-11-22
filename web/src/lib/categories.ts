// SPDX-License-Identifier: AGPL-3.0-or-later
/** The six categories the server sorts every kind into, as screens name them. */
import type { CategoryId } from './api'

export const CATEGORY_ORDER: CategoryId[] = ['workloads', 'network', 'config', 'storage', 'cluster', 'custom']

export const CATEGORY_TITLE: Record<CategoryId, string> = {
  workloads: 'Workloads',
  network: 'Network',
  config: 'Config',
  storage: 'Storage',
  cluster: 'Cluster',
  custom: 'Custom resources',
}

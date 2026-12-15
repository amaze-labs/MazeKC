// SPDX-License-Identifier: AGPL-3.0-or-later
import { Navigate, Route, Routes, type Location } from 'react-router-dom'
import { DETAIL_ROUTE } from './lib/paths'
import { Attention } from './screens/Attention'
import { Cluster } from './screens/Cluster'
import { Clusters } from './screens/Clusters'
import { Events } from './screens/Events'
import { ImageDetailRoute, Images } from './screens/Images'
import { Kinds } from './screens/Kinds'
import { ResourceDetailRoute } from './screens/ResourceDetail'
import { ResourceList } from './screens/ResourceList'
import { Search } from './screens/Search'
import { Settings } from './screens/Settings'

/**
 * Every signed-in screen. A phone renders them at the current location; the
 * desktop layout renders them in its middle pane, at the list's location
 * while an object is open on the right.
 */
export function ScreenRoutes({ location }: { location?: Location }) {
  return (
    <Routes location={location}>
      <Route path="/" element={<Clusters />} />
      <Route path="/c/:cluster" element={<Cluster />} />
      <Route path="/c/:cluster/k/:category" element={<Kinds />} />
      <Route path="/c/:cluster/r/:group/:version/:resource" element={<ResourceList />} />
      <Route path={DETAIL_ROUTE} element={<ResourceDetailRoute />} />
      <Route path="/attention" element={<Attention />} />
      <Route path="/images" element={<Images />} />
      <Route path="/images/detail" element={<ImageDetailRoute />} />
      <Route path="/search" element={<Search />} />
      <Route path="/events" element={<Events />} />
      <Route path="/settings" element={<Settings />} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

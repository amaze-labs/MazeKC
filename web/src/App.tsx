// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react'
import { Navigate, Route, Routes, useLocation, useParams } from 'react-router-dom'
import { useAuth } from './lib/auth'
import { clusterPath } from './lib/paths'
import { Shell } from './components/Shell'
import { Login } from './screens/Login'
import { Clusters } from './screens/Clusters'
import { Cluster } from './screens/Cluster'
import { Placeholder } from './screens/Placeholder'

/** Signed-in routes; without a session, /login and back here afterwards. */
function RequireAuth({ children }: { children: ReactNode }) {
  const { authenticated } = useAuth()
  const location = useLocation()
  if (authenticated === undefined) return null
  if (!authenticated) {
    return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />
  }
  return children
}

/** Task 7 replaces these with the list, detail and kind screens. */
function ClusterChild({ title }: { title: string }) {
  const { cluster = '' } = useParams()
  return <Placeholder title={title} back={{ to: clusterPath(cluster), label: cluster }} />
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route
        element={
          <RequireAuth>
            <Shell />
          </RequireAuth>
        }
      >
        <Route index element={<Clusters />} />
        <Route path="/c/:cluster" element={<Cluster />} />
        <Route path="/c/:cluster/k/:category" element={<ClusterChild title="Resources" />} />
        <Route path="/c/:cluster/r/:group/:version/:resource" element={<ClusterChild title="List" />} />
        <Route path="/c/:cluster/r/:group/:version/:resource/:ns/:name" element={<ClusterChild title="Object" />} />
        <Route path="/attention" element={<Placeholder title="Attention" />} />
        <Route path="/search" element={<Placeholder title="Search" />} />
        <Route path="/events" element={<Placeholder title="Events" />} />
        <Route path="/settings" element={<Placeholder title="Settings" />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}

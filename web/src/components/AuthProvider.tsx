// SPDX-License-Identifier: AGPL-3.0-or-later
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { login as apiLogin, logout as apiLogout, session, setUnauthenticatedHandler } from '../lib/api'
import { AuthContext } from '../lib/auth'

export function AuthProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const [authenticated, setAuthenticated] = useState<boolean | undefined>(undefined)

  // However the session ends, nothing loaded under it outlives it.
  const signedOut = useCallback(() => {
    qc.clear()
    setAuthenticated(false)
  }, [qc])

  useEffect(() => {
    // Any API call answered with the server's own 401 lands here.
    setUnauthenticatedHandler(signedOut)
    session()
      .then(setAuthenticated)
      // The server is unreachable: let the shell come up from cache and say
      // offline, rather than locking the user out of what is already cached.
      .catch(() => setAuthenticated(true))
  }, [signedOut])

  const login = useCallback(async (password: string) => {
    await apiLogin(password)
    setAuthenticated(true)
  }, [])

  // Only the server can end the session: its cookie is HttpOnly. If the
  // request fails the session goes on, so the app stays signed in and the
  // error reaches the caller instead of a login screen that would lie.
  const logout = useCallback(async () => {
    await apiLogout()
    signedOut()
  }, [signedOut])

  return <AuthContext.Provider value={{ authenticated, login, logout }}>{children}</AuthContext.Provider>
}

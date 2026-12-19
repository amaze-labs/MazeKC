// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * The session as the screens see it. AuthProvider (components/) holds the
 * state; screens read it through useAuth.
 */
import { createContext, useContext } from 'react'

export type AuthState = {
  /** undefined while the first check is in flight. */
  authenticated: boolean | undefined
  login: (password: string) => Promise<void>
  logout: () => Promise<void>
}

export const AuthContext = createContext<AuthState | null>(null)

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth outside AuthProvider')
  return ctx
}

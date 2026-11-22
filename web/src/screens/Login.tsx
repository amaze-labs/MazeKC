// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type FormEvent } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { ApiError } from '../lib/api'
import { useAuth } from '../lib/auth'
import { Logo } from '../components/Logo'

export function Login() {
  const { authenticated, login } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const from = (location.state as { from?: string } | null)?.from ?? '/'
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  if (authenticated) return <Navigate to={from} replace />

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!password || busy) return
    setBusy(true)
    setError('')
    try {
      await login(password)
      navigate(from, { replace: true })
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.status === 401
            ? 'Wrong password.'
            : err.status === 429
              ? 'Too many attempts. Try again later.'
              : err.message
          : 'The server cannot be reached.',
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="pt-safe flex min-h-dvh flex-col items-center justify-center px-4 pb-16">
      <form onSubmit={submit} className="card w-full max-w-[360px] p-6">
        <Logo size={44} />
        <h1 className="t-title mt-5">KubeMaze</h1>
        <p className="t-sub mt-1">Every cluster, read-only, on one screen.</p>
        <label className="mt-7 block">
          <span className="t-label">Password</span>
          <input
            type="password"
            autoComplete="current-password"
            autoFocus
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className="t-mono mt-1.5 block h-11 w-full rounded-control border border-edge bg-card px-3 text-[16px] text-text outline-none focus:border-text"
          />
        </label>
        {error && (
          <p role="alert" className="t-mono mt-3 text-[12px] text-bad">
            {error}
          </p>
        )}
        <button
          type="submit"
          disabled={busy || !password}
          className="mt-5 h-11 w-full rounded-control border border-ink bg-ink text-[14px] font-semibold text-on-ink disabled:opacity-50"
        >
          {busy ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
    </main>
  )
}

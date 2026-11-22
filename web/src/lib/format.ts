// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * How machine facts are written. Every function answers DASH for a value the
 * server does not know (null, missing, unparseable), so an unknown is never
 * dressed up as a zero.
 */

export const DASH = '—'

const trim1 = (n: number) => {
  const s = n.toFixed(1)
  return s.endsWith('.0') ? s.slice(0, -2) : s
}

/** CPU in cores: `73m` below one core, `4`, `15.2` above. */
export function cores(v: number | null | undefined): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return DASH
  if (v === 0) return '0'
  if (v < 1) return `${Math.max(1, Math.round(v * 1000))}m`
  return trim1(v)
}

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] as const
export type ByteUnit = (typeof UNITS)[number]

/**
 * Bytes in binary units, one decimal under 100 and none above:
 * `692 MiB`, `7.8 GiB`, `160 GiB`. `unit` forces one (`0.7 GiB`), so two
 * numbers side by side can share it.
 */
export function bytes(v: number | null | undefined, unit?: ByteUnit): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return DASH
  let i = unit ? UNITS.indexOf(unit) : 0
  if (!unit) {
    while (i < UNITS.length - 1 && Math.abs(v) >= 1024 ** (i + 1)) i++
  }
  const n = v / 1024 ** i
  if (i === 0) return `${Math.round(n)} B`
  return `${n >= 100 ? Math.round(n) : trim1(n)} ${UNITS[i]}`
}

/** The unit `bytes` would choose for v, so a pair can be written in it. */
export function byteUnit(v: number): ByteUnit {
  let i = 0
  while (i < UNITS.length - 1 && Math.abs(v) >= 1024 ** (i + 1)) i++
  return UNITS[i]
}

/** Elapsed time since an RFC3339 instant, kubectl style: `41s`, `41m`, `5h`, `3d`, `2y`. */
export function age(iso: string | undefined | null, now: Date = new Date()): string {
  if (!iso) return DASH
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return DASH
  const s = Math.max(0, Math.floor((now.getTime() - t) / 1000))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h`
  const d = Math.floor(h / 24)
  if (d < 365) return `${d}d`
  return `${Math.floor(d / 365)}y`
}

/** `14m ago`, or DASH. */
export function ago(iso: string | undefined | null, now: Date = new Date()): string {
  const a = age(iso, now)
  return a === DASH ? DASH : `${a} ago`
}

/** A whole percent of max; a non-zero share under 1% says so instead of 0%. */
export function percent(v: number | null | undefined, max: number): string {
  if (v === null || v === undefined || !Number.isFinite(v) || !max) return DASH
  const p = (v / max) * 100
  if (p > 0 && p < 0.5) return '<1%'
  return `${Math.round(p)}%`
}

/** A count, or DASH when the server does not know it. */
export function count(v: number | null | undefined): string {
  return v === null || v === undefined ? DASH : String(v)
}

/** `v1.36.6+k3s1` → `1.36.6`. */
export function shortVersion(v: string | undefined): string {
  if (!v) return ''
  return v.replace(/^v/, '').replace(/[+-].*$/, '')
}

const QTY = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)([a-zA-Z]*)$/

const CPU_SUFFIX: Record<string, number> = { '': 1, m: 1e-3, u: 1e-6, n: 1e-9 }

/** A Kubernetes cpu quantity (`500m`, `2`) in cores; null when there is none or it cannot be read. */
export function parseCpu(v: string | undefined): number | null {
  const m = v ? QTY.exec(v.trim()) : null
  if (!m || !(m[2] in CPU_SUFFIX)) return null
  return Number(m[1]) * CPU_SUFFIX[m[2]]
}

const BYTE_SUFFIX: Record<string, number> = {
  '': 1,
  k: 1e3,
  K: 1e3,
  M: 1e6,
  G: 1e9,
  T: 1e12,
  P: 1e15,
  Ki: 1024,
  Mi: 1024 ** 2,
  Gi: 1024 ** 3,
  Ti: 1024 ** 4,
  Pi: 1024 ** 5,
}

/** A Kubernetes memory quantity (`16Mi`, `1G`, `1000`) in bytes; null when there is none or it cannot be read. */
export function parseBytes(v: string | undefined): number | null {
  const m = v ? QTY.exec(v.trim()) : null
  if (!m || !(m[2] in BYTE_SUFFIX)) return null
  return Number(m[1]) * BYTE_SUFFIX[m[2]]
}

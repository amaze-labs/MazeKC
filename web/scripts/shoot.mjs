// SPDX-License-Identifier: AGPL-3.0-or-later
// Screenshots the built PWA as served by a running MazeKC (default
// http://127.0.0.1:8080, the dev harness: dev/run.sh) at phone size
// (390×844, DPR 2) and desktop (1440×900), light and dark, into dev/shots/.
// It signs in through the real login screen and fails on any console error,
// which is how a CSP violation shows up.
//
//   MAZEKC_URL=http://127.0.0.1:8080 MAZEKC_PASSWORD=mazekc-dev-pw npm run shoot
//
// SHOOT=<regex> takes only the screens whose name matches; SIZES=phone or
// SIZES=desktop and SCHEMES=light or SCHEMES=dark narrow it further.
import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const base = process.env.MAZEKC_URL ?? 'http://127.0.0.1:8080'
// The dev harness only: a real installation must never end up in a picture.
if (!['127.0.0.1', 'localhost', '[::1]'].includes(new URL(base).hostname)) {
  console.error(`MAZEKC_URL must point at the dev harness on loopback, not ${base}`)
  process.exit(1)
}
const password = process.env.MAZEKC_PASSWORD ?? 'mazekc-dev-pw'
const out = path.resolve(fileURLToPath(new URL('../../dev/shots', import.meta.url)))
mkdirSync(out, { recursive: true })

const sizes = {
  phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true },
  desktop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 },
}
// `path` may be a function of the objects looked up after signing in (pod
// names carry a hash); `then` acts on the page before the capture.
const screens = [
  { name: '01-clusters', path: '/', ready: 'text=Your clusters', full: true },
  { name: '02-cluster-homelab', path: '/c/homelab', ready: 'text=Warnings', full: true },
  { name: '02b-cluster-edge-pi', path: '/c/edge-pi', ready: 'text=Warnings', full: true },
  { name: '02c-cluster-staging', path: '/c/staging', ready: 'text=Not reachable', full: false },
  { name: '03-workloads-pods', path: '/c/homelab/k/workloads', ready: 'text=search-indexer-0', full: true },
  { name: '03b-workloads-deployments', path: '/c/homelab/k/workloads?kind=deployments.apps', ready: 'text=photo-ml', full: false },
  { name: '03c-custom-widgets', path: '/c/homelab/k/custom?kind=widgets.example.com', ready: 'text=sprocket', full: false },
  { name: '03d-nodes', path: '/c/homelab/r/core/v1/nodes', ready: 'text=homelab-01', full: false },
  { name: '03e-config-secrets', path: '/c/homelab/k/config?kind=secrets', ready: 'text=photo-ml-db', full: false },
  { name: '03f-edge-pi-pods', path: '/c/edge-pi/k/workloads', ready: '[aria-label="Kinds"]', full: false },
  { name: '04-pod', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}`, ready: 'text=Containers', full: true },
  { name: '04b-pod-yaml', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}?tab=yaml`, ready: 'text=apiVersion', full: false },
  { name: '04c-pod-events', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}?tab=events`, ready: 'text=BackOff', full: false },
  { name: '04d-deployment', path: '/c/homelab/r/apps/v1/deployments/media/photo-ml', ready: 'text=Conditions', full: true },
  { name: '04e-secret', path: '/c/homelab/r/core/v1/secrets/media/photo-ml-db', ready: 'text=Keys', full: true },
  { name: '04f-widget', path: '/c/homelab/r/example.com/v1/widgets/apps/cog', ready: 'text=MissingTeeth', full: false },
  { name: '04g-node', path: '/c/homelab/r/core/v1/nodes/_/homelab-01', ready: 'text=Conditions', full: true },
  { name: '04i-pod-usage', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoServer}`, ready: 'text=memory now', full: false },
  { name: '04h-indexer', path: '/c/homelab/r/core/v1/pods/search/search-indexer-0', ready: 'text=Containers', full: false },
  { name: '05-logs-current', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}?tab=logs`, ready: 'text=last 500 lines', full: false },
  {
    name: '05b-logs-previous',
    path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}?tab=logs`,
    ready: 'text=last 500 lines',
    then: async (page) => {
      await page.getByRole('radio', { name: 'Previous run' }).click()
      await page.locator('text=Run ended').first().waitFor()
    },
    full: false,
  },
  {
    name: '05c-logs-follow',
    path: '/c/homelab/r/core/v1/pods/search/search-indexer-0?tab=logs',
    ready: 'text=last 500 lines',
    then: async (page) => {
      await page.getByRole('switch').click()
      await page.locator('text=following live').first().waitFor()
      await page.waitForTimeout(6000)
    },
    full: false,
  },
  { name: '06-attention', path: '/attention', ready: 'text=Unreachable', full: true },
  { name: '07-search-empty', path: '/search', ready: 'text=Find anything by name', full: false },
  { name: '07b-search', path: '/search?q=photo', ready: 'text=results', full: false },
  { name: '07c-search-none', path: '/search?q=zzzz', ready: 'text=Nothing named like', full: false },
  { name: '08-events', path: '/events', ready: 'text=warnings', full: false },
  { name: '11-images', path: '/images', ready: 'text=mirrored-coredns-coredns', full: true },
  { name: '11b-image', path: '/images/detail?repo=docker.io%2Francher%2Fmirrored-coredns-coredns', ready: 'text=Where it runs', full: true },
  { name: '08b-events-all-homelab', path: '/events?type=all&cluster=homelab', ready: 'text=events', full: false },
  { name: '09-settings', path: '/settings', ready: 'text=Sign out', full: true },
  {
    name: '10-desktop-select',
    path: '/c/homelab/k/workloads?kind=deployments.apps',
    ready: 'text=photo-ml',
    then: async (page) => {
      await page.locator('[role=row]', { hasText: 'photo-ml' }).first().click()
      await page.locator('text=Conditions').first().waitFor()
    },
    full: false,
    only: 'desktop',
  },
]

const only = process.env.SHOOT ? new RegExp(process.env.SHOOT) : null
const sizeList = (process.env.SIZES ?? 'phone,desktop').split(',')
const schemeList = (process.env.SCHEMES ?? 'light,dark').split(',')

const errors = []
const browser = await chromium.launch()
try {
  for (const [size, opts] of Object.entries(sizes)) {
    if (!sizeList.includes(size)) continue
    for (const scheme of schemeList) {
      const ctx = await browser.newContext({ ...opts, colorScheme: scheme, serviceWorkers: 'block' })
      const page = await ctx.newPage()
      // An HTTP error status is logged as "Failed to load resource" and is
      // expected here (the 401 of the first session check, the 503 of the
      // unreachable cluster); anything else, a CSP refusal above all, is not.
      page.on('console', (m) => {
        if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) errors.push(`${size}/${scheme} ${page.url()}: ${m.text()}`)
      })
      page.on('pageerror', (e) => errors.push(`${size}/${scheme} ${page.url()}: ${e.message}`))

      await page.goto(`${base}/`)
      await page.getByLabel('Password').waitFor()
      await page.screenshot({ path: path.join(out, `00-login-${size}-${scheme}.png`) })
      await page.getByLabel('Password').fill(password)
      await page.getByRole('button', { name: 'Sign in' }).click()
      await page.waitForURL((u) => !u.pathname.startsWith('/login'))

      const pods = await (await page.request.get(`${base}/api/clusters/homelab/r/core/v1/pods`)).json()
      const named = (prefix) => pods.items.find((p) => p.name.startsWith(prefix))?.name ?? prefix
      const objects = { photoMl: named('photo-ml-'), photoServer: named('photo-server-') }

      for (const s of screens) {
        if (only && !only.test(s.name)) continue
        if (s.only && s.only !== size) continue
        await page.goto(`${base}${typeof s.path === 'function' ? s.path(objects) : s.path}`)
        try {
          await page.locator(s.ready).first().waitFor({ timeout: 20_000 })
          if (s.then) await s.then(page)
        } catch (err) {
          await page.screenshot({ path: path.join(out, `fail-${s.name}-${size}-${scheme}.png`) })
          throw err
        }
        await page.waitForTimeout(1200) // the stream opens and says "live"
        const file = path.join(out, `${s.name}-${size}-${scheme}.png`)
        await page.screenshot({ path: file })
        console.log(file)
        if (s.full) {
          // The whole scroll too; the fixed tab bar lands mid-page in it.
          await page.screenshot({ path: file.replace(/\.png$/, '-full.png'), fullPage: true })
        }
      }
      await ctx.close()
    }
  }
} finally {
  await browser.close()
}
if (errors.length) {
  console.error(`\n${errors.length} console error(s):\n${errors.join('\n')}`)
  process.exit(1)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Screenshots the built PWA as served by a running KubeMaze (default
// http://127.0.0.1:8080, the dev harness: dev/run.sh) at phone size
// (390×844, DPR 2) and desktop (1440×900), light and dark, into dev/shots/.
// It signs in through the real login screen and fails on any console error,
// which is how a CSP violation shows up.
//
//   KUBEMAZE_URL=http://127.0.0.1:8080 KUBEMAZE_PASSWORD=kubemaze-dev npm run shoot
import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const base = process.env.KUBEMAZE_URL ?? 'http://127.0.0.1:8080'
const password = process.env.KUBEMAZE_PASSWORD ?? 'kubemaze-dev'
const out = path.resolve(fileURLToPath(new URL('../../dev/shots', import.meta.url)))
mkdirSync(out, { recursive: true })

const sizes = {
  phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true },
  desktop: { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 },
}
const screens = [
  { name: '01-clusters', path: '/', ready: 'text=Your clusters', full: true },
  { name: '02-cluster-homelab', path: '/c/homelab', ready: 'text=Warnings', full: true },
  { name: '02b-cluster-edge-pi', path: '/c/edge-pi', ready: 'text=Warnings', full: true },
  { name: '02c-cluster-staging', path: '/c/staging', ready: 'text=Not reachable', full: false },
]

const errors = []
const browser = await chromium.launch()
try {
  for (const [size, opts] of Object.entries(sizes)) {
    for (const scheme of ['light', 'dark']) {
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

      for (const s of screens) {
        await page.goto(`${base}${s.path}`)
        try {
          await page.locator(s.ready).first().waitFor({ timeout: 20_000 })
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

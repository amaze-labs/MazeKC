// SPDX-License-Identifier: AGPL-3.0-or-later
// The README's pictures, into docs/images/: taken from the dev harness only
// (backend on http://127.0.0.1:8080 with the invented seed workloads of
// dev/k3s/seed, password mazekc-dev-pw), never from a real installation.
//
//   dev/k3s/up.sh && dev/run.sh      # in another terminal
//   MAZEKC_URL=http://127.0.0.1:8080 npm run readme-shots
//
// Phone: 390×844 at DPR 2, light and dark: Clusters (list and pod grid),
// Cluster, Pods, a Pod, its Logs and Images. Desktop: 1440×900, light: the three-pane pod view. overview.png is
// three of the phone shots side by side.
import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'
import sharp from 'sharp'

const base = process.env.MAZEKC_URL ?? 'http://127.0.0.1:8080'
// The dev harness only: a real installation must never end up in a picture.
if (!['127.0.0.1', 'localhost', '[::1]'].includes(new URL(base).hostname)) {
  console.error(`MAZEKC_URL must point at the dev harness on loopback, not ${base}`)
  process.exit(1)
}
const password = process.env.MAZEKC_PASSWORD ?? 'mazekc-dev-pw'
const out = path.resolve(fileURLToPath(new URL('../../docs/images', import.meta.url)))
mkdirSync(out, { recursive: true })

const phone = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true }
const desktop = { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }

const screens = [
  { name: 'clusters', path: '/', ready: 'text=Your clusters' },
  { name: 'grid', path: '/', ready: 'text=homelab-01', storage: { 'mazekc.clusters.view': 'grid', 'mazekc.clusters.group': 'node' } },
  { name: 'cluster', path: '/c/homelab', ready: 'text=Warnings' },
  { name: 'pods', path: '/c/homelab/k/workloads', ready: 'text=search-indexer-0' },
  { name: 'pod', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}`, ready: 'text=Containers' },
  { name: 'logs', path: (o) => `/c/homelab/r/core/v1/pods/media/${o.photoMl}?tab=logs`, ready: 'text=last 500 lines' },
  // The release dates come from the registries, read by the server in the
  // background after the first request: the session asks once up front.
  { name: 'images', path: '/images', ready: 'text=mirrored-coredns-coredns', settle: 4000 },
]

const errors = []
const browser = await chromium.launch()
async function session(opts, scheme) {
  const ctx = await browser.newContext({ ...opts, colorScheme: scheme, serviceWorkers: 'block' })
  const page = await ctx.newPage()
  page.on('console', (m) => {
    if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) errors.push(`${page.url()}: ${m.text()}`)
  })
  page.on('pageerror', (e) => errors.push(`${page.url()}: ${e.message}`))
  await page.goto(`${base}/`)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.waitForURL((u) => !u.pathname.startsWith('/login'))
  const pods = await (await page.request.get(`${base}/api/clusters/homelab/r/core/v1/pods`)).json()
  const objects = { photoMl: pods.items.find((p) => p.name.startsWith('photo-ml-'))?.name ?? 'photo-ml' }
  await page.request.get(`${base}/api/images`)
  return { ctx, page, objects }
}
async function go(page, s, objects) {
  // The view a screen needs (the pod grid), set before it loads, cleared before the next.
  await page.evaluate((kv) => {
    localStorage.clear()
    for (const [k, v] of Object.entries(kv)) localStorage.setItem(k, v)
  }, s.storage ?? {})
  await page.goto(`${base}${typeof s.path === 'function' ? s.path(objects) : s.path}`)
  await page.locator(s.ready).first().waitFor({ timeout: 20_000 })
  await page.waitForTimeout(s.settle ?? 1500) // the stream opens and says "live"
}

try {
  for (const scheme of ['light', 'dark']) {
    const { ctx, page, objects } = await session(phone, scheme)
    for (const s of screens) {
      await go(page, s, objects)
      const file = path.join(out, `${s.name}-${scheme}.png`)
      await page.screenshot({ path: file })
      console.log(file)
    }
    await ctx.close()
  }

  const { ctx, page, objects } = await session(desktop, 'light')
  await go(page, { path: '/c/homelab/k/workloads', ready: 'text=search-indexer-0' }, objects)
  await page.locator('[role=row]', { hasText: objects.photoMl }).first().click()
  await page.locator('text=Containers').first().waitFor()
  await page.waitForTimeout(1500)
  const desk = path.join(out, 'desktop-light.png')
  await page.screenshot({ path: desk })
  console.log(desk)
  await ctx.close()
} finally {
  await browser.close()
}

// overview.png: Clusters, Cluster and Pod (light) on a soft ground.
const parts = ['clusters', 'cluster', 'pod'].map((n) => path.join(out, `${n}-light.png`))
const w = 780, h = 1688, gap = 80, pad = 80, r = 56
const mask = Buffer.from(`<svg width="${w}" height="${h}"><rect width="${w}" height="${h}" rx="${r}" ry="${r}"/></svg>`)
const tiles = await Promise.all(parts.map((f) => sharp(f).resize(w, h).composite([{ input: mask, blend: 'dest-in' }]).png().toBuffer()))
const sheet = await sharp({ create: { width: pad * 2 + w * 3 + gap * 2, height: pad * 2 + h, channels: 4, background: '#e9ebf2' } })
  .composite(tiles.map((input, i) => ({ input, left: pad + i * (w + gap), top: pad })))
  .png()
  .toBuffer()
await sharp(sheet).resize({ width: 1800 }).png({ compressionLevel: 9 }).toFile(path.join(out, 'overview.png'))
console.log(path.join(out, 'overview.png'))

if (errors.length) {
  console.error(`\n${errors.length} console error(s):\n${errors.join('\n')}`)
  process.exit(1)
}

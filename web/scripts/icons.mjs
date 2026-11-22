// SPDX-License-Identifier: AGPL-3.0-or-later
// Renders every icon the manifest and index.html declare from the one SVG in
// public/favicon.svg (logo A, "Hub"). Run with `npm run icons` after
// changing the mark. Ported from MazeCD.
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'

const pub = path.resolve(fileURLToPath(new URL('../public', import.meta.url)))
const src = path.join(pub, 'favicon.svg')
// The tile's own colour, so a flattened corner is indistinguishable from it.
const TILE = '#0c1118'

// The SVG has a 32-unit viewBox and no size; rasterise it large (72 dpi × 16
// = 512 px) before resizing down, or sharp upscales a 32 px render.
const render = (size) => sharp(src, { density: 72 * 16 }).resize(size, size)
const write = (img, name) => img.png().toFile(path.join(pub, name))

// The tab fallback keeps its transparent rounded corners.
await write(render(96), 'favicon-96.png')

// iOS pastes transparency onto black, so whatever can land on a home screen
// is flattened onto the tile colour.
for (const [size, name] of [
  [180, 'apple-touch-icon.png'],
  [192, 'icon-192.png'],
  [512, 'icon-512.png'],
]) {
  await write(render(size).flatten({ background: TILE }), name)
}

// Android crops a maskable icon to the central ~80% circle (radius 204.8 px
// at 512). The mark sits within ~190 px of the centre, so it survives the
// crop at full size; flattening makes the square full-bleed.
await write(render(512).flatten({ background: TILE }), 'icon-512-maskable.png')

console.log('icons written to public/')

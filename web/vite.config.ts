// SPDX-License-Identifier: AGPL-3.0-or-later
import { defineConfig } from 'vite'
import { writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

const outDir = '../internal/web/dist'

// emptyOutDir wipes the committed .gitkeep that keeps `//go:embed all:dist`
// compiling on a fresh clone; put it back after every build.
const keepGitkeep = {
  name: 'keep-gitkeep',
  closeBundle() {
    writeFileSync(resolve(import.meta.dirname, outDir, '.gitkeep'), '')
  },
}

// Placeholder: Task 6 replaces this project with the real PWA. The build
// output goes where internal/web embeds it.
export default defineConfig({
  plugins: [keepGitkeep],
  build: { outDir, emptyOutDir: true },
  server: { proxy: { '/api': 'http://localhost:8080' } },
})

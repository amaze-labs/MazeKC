// SPDX-License-Identifier: AGPL-3.0-or-later
import { defineConfig } from 'vite'

// Placeholder: Task 6 replaces this project with the real PWA. The build
// output goes where internal/web embeds it.
export default defineConfig({
  build: { outDir: '../internal/web/dist', emptyOutDir: true },
  server: { proxy: { '/api': 'http://localhost:8080' } },
})

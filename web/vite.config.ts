// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { VitePWA } from 'vite-plugin-pwa'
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

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    VitePWA({
      // A new build activates as soon as it is installed and the page reloads
      // onto it (see MazeCD for why 'prompt' was dropped in the family).
      registerType: 'autoUpdate',
      // No inline registration script: the server's CSP is `script-src
      // 'self'`. main.tsx imports `virtual:pwa-register` instead, so the
      // registration ships inside the hashed bundle.
      injectRegister: false,
      filename: 'sw.js',
      manifest: {
        name: 'KubeMaze',
        short_name: 'KubeMaze',
        description: 'Every Kubernetes cluster, read-only, on one screen',
        // The light ground, which the family leads with.
        theme_color: '#eef0f3',
        background_color: '#eef0f3',
        display: 'standalone',
        start_url: '/',
        icons: [
          { src: 'icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: 'icon-512.png', sizes: '512x512', type: 'image/png' },
          { src: 'icon-512-maskable.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
      workbox: {
        skipWaiting: true,
        clientsClaim: true,
        globPatterns: ['**/*.{js,css,html,svg,png,woff2}'],
        navigateFallback: '/index.html',
        navigateFallbackDenylist: [/^\/api\//, /^\/healthz$/],
        // Cluster state is never cached: /api/ has no route at all, so the
        // worker never answers it and never holds the SSE stream open.
        cleanupOutdatedCaches: true,
        inlineWorkboxRuntime: true,
      },
    }),
    keepGitkeep,
  ],
  define: {
    __BUILD_VERSION__: JSON.stringify(process.env.KUBEMAZE_VERSION ?? 'dev'),
  },
  build: { outDir, emptyOutDir: true },
  server: {
    proxy: {
      // SSE passes through http-proxy as long as nothing buffers it; the
      // backend sets no Content-Length and flushes each event.
      '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false },
    },
  },
  test: { environment: 'node' },
})

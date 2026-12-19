// SPDX-License-Identifier: AGPL-3.0-or-later
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter } from 'react-router-dom'
import { registerSW } from 'virtual:pwa-register'
import { makeQueryClient } from './lib/queries'
import { AuthProvider } from './components/AuthProvider'
import { initTheme } from './lib/theme'
import { App } from './App'
import '@fontsource-variable/archivo/wdth.css'
import '@fontsource/ibm-plex-mono/latin-400.css'
import '@fontsource/ibm-plex-mono/latin-500.css'
import '@fontsource/ibm-plex-mono/latin-600.css'
import './index.css'

// Before the first paint, so no frame renders in the wrong theme.
initTheme()

// The service worker is registered from the bundle, never from an inline
// script: the server's CSP allows scripts from 'self' only.
registerSW({ immediate: true })

// iOS ignores user-scalable=no and touch-action for pinches: its own gesture
// events are the only way to keep the app at 1:1.
for (const type of ['gesturestart', 'gesturechange']) document.addEventListener(type, (e) => e.preventDefault(), { passive: false })

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={makeQueryClient()}>
      <BrowserRouter>
        <AuthProvider>
          <App />
        </AuthProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)

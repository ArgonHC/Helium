/// <reference types="vitest/config" />
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin, type ProxyOptions } from 'vite'
import { VitePWA } from 'vite-plugin-pwa'

// The version is injected by deploy/caddy/Dockerfile (HELIUM_VERSION,
// HELIUM_COMMIT); local builds fall back to the repository's VERSION file.
function readVersion(): string {
  const fromEnv = process.env.HELIUM_VERSION?.trim()
  if (fromEnv) return fromEnv
  try {
    return readFileSync(fileURLToPath(new URL('../VERSION', import.meta.url)), 'utf8').trim()
  } catch {
    return '0.0.0-dev'
  }
}

const version = readVersion()
const commit = (process.env.HELIUM_COMMIT ?? 'unknown').trim() || 'unknown'

// Emits /version.json so that open tabs and operators can see which web
// build is deployed (Caddy serves it with Cache-Control: no-cache).
function versionFile(): Plugin {
  return {
    name: 'helium-version-file',
    apply: 'build',
    generateBundle() {
      this.emitFile({
        type: 'asset',
        fileName: 'version.json',
        source: JSON.stringify({ version, commit }) + '\n',
      })
    },
  }
}

// Development proxy: the Go server listens on :8080 without TLS.
const backend = process.env.HELIUM_DEV_BACKEND ?? 'http://127.0.0.1:8080'
const proxy: Record<string, ProxyOptions> = {
  '/api': { target: backend, changeOrigin: false, xfwd: false },
  '/ws': { target: backend, ws: true, changeOrigin: false, xfwd: false },
}

// Optional TLS for `vite dev` / `vite preview` (WebAuthn, Secure cookies and
// getUserMedia on other hosts than localhost need a secure context).
function devHttps() {
  const cert = process.env.HELIUM_DEV_TLS_CERT
  const key = process.env.HELIUM_DEV_TLS_KEY
  if (!cert || !key) return undefined
  return { cert: readFileSync(cert), key: readFileSync(key) }
}

// `vite preview` over TLS sends the production security headers from the
// Caddyfile, so that the end-to-end tests run under the real Content
// Security Policy. {host} is the host (and port) the preview is reached at.
function productionHeaders(host: string): Record<string, string> | undefined {
  let caddyfile: string
  try {
    caddyfile = readFileSync(fileURLToPath(new URL('../Caddyfile', import.meta.url)), 'utf8')
  } catch {
    return undefined
  }
  const headers: Record<string, string> = {}
  for (const name of ['Content-Security-Policy', 'Permissions-Policy']) {
    const match = caddyfile.match(new RegExp(`^\\s*${name} "([^"]+)"`, 'm'))
    if (match) headers[name] = match[1].replaceAll('{host}', host)
  }
  return headers
}

const https = devHttps()
const previewHost = process.env.HELIUM_PREVIEW_HOST ?? 'localhost:4173'

export default defineConfig({
  define: {
    __HELIUM_VERSION__: JSON.stringify(version),
    __HELIUM_COMMIT__: JSON.stringify(commit),
  },
  plugins: [
    react(),
    tailwindcss(),
    versionFile(),
    VitePWA({
      strategies: 'injectManifest',
      srcDir: 'src/pwa',
      filename: 'sw.ts',
      registerType: 'prompt',
      injectRegister: false,
      manifestFilename: 'manifest.webmanifest',
      includeAssets: ['favicon.ico', 'icons/favicon.svg', 'icons/icon.svg'],
      manifest: {
        id: '/',
        name: 'Helium',
        short_name: 'Helium',
        description: 'Self-hosted voice, video and chat',
        lang: 'en',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        display_override: ['window-controls-overlay', 'standalone'],
        orientation: 'any',
        background_color: '#0b0d12',
        theme_color: '#0b0d12',
        categories: ['social', 'communication'],
        icons: [
          { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
          { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
          { src: '/icons/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
          { src: '/icons/icon.svg', sizes: 'any', type: 'image/svg+xml', purpose: 'any' },
        ],
      },
      injectManifest: {
        globPatterns: ['**/*.{js,css,html,svg,png,webmanifest,wasm}'],
        globIgnores: ['version.json'],
        maximumFileSizeToCacheInBytes: 8 * 1024 * 1024,
      },
      devOptions: { enabled: false },
    }),
  ],
  worker: { format: 'es' },
  build: {
    target: 'es2023',
    sourcemap: false,
    assetsInlineLimit: (file) => (file.endsWith('.wasm') ? false : undefined),
    chunkSizeWarningLimit: 1024,
  },
  server: { proxy, https },
  preview: { proxy, https, headers: https ? productionHeaders(previewHost) : undefined },
  test: {
    environment: 'node',
    include: ['src/**/*.test.{ts,tsx}'],
    restoreMocks: true,
  },
})

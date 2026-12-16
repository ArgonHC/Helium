// End-to-end tests against a running Helium server (see e2e/README.md).
//
// The web app is served by `vite preview` over HTTPS (Secure cookies, Web
// Crypto and getUserMedia need a secure context) and proxies /api and /ws to
// the Go server at HELIUM_DEV_BACKEND.

import { defineConfig } from '@playwright/test'
import { fileURLToPath } from 'node:url'

const baseURL = process.env.HELIUM_E2E_BASE_URL ?? 'https://localhost:4173'
const toneFile = fileURLToPath(new URL('./e2e/.tmp/voice.wav', import.meta.url))

export default defineConfig({
  testDir: './e2e',
  globalSetup: './e2e/global-setup.ts',
  outputDir: './test-results',
  timeout: 120_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    ignoreHTTPSErrors: true,
    locale: 'en-US',
    permissions: ['microphone', 'camera'],
    trace: process.env.CI ? 'retain-on-failure' : 'off',
    browserName: 'chromium',
    launchOptions: {
      executablePath: process.env.HELIUM_E2E_CHROMIUM || undefined,
      args: [
        '--use-fake-ui-for-media-stream',
        '--use-fake-device-for-media-stream',
        `--use-file-for-fake-audio-capture=${toneFile}`,
        '--autoplay-policy=no-user-gesture-required',
      ],
    },
  },
  webServer: process.env.HELIUM_E2E_BASE_URL
    ? undefined
    : {
        command: 'npx vite preview --host 127.0.0.1 --port 4173 --strictPort',
        url: `${baseURL}/version.json`,
        ignoreHTTPSErrors: true,
        reuseExistingServer: !process.env.CI,
        timeout: 60_000,
      },
})

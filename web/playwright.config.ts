import { existsSync } from 'node:fs'
import { defineConfig } from '@playwright/test'

const system = '/opt/pw-browsers/chromium'

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  workers: 1,
  use: {
    baseURL: process.env.OHJ_E2E_URL ?? 'http://127.0.0.1:18080',
    viewport: { width: 1440, height: 900 },
    launchOptions: existsSync(system) ? { executablePath: system } : {},
    trace: 'off',
  },
})

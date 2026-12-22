import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  testMatch: '*.spec.ts',
  workers: 1,
  use: { baseURL: `http://127.0.0.1:${process.env.E2E_PORT ?? '4179'}`, ...devices['Desktop Chrome'] },
  webServer: { command: 'node e2e/server.mjs', url: `http://127.0.0.1:${process.env.E2E_PORT ?? '4179'}/api/health/live`, reuseExistingServer: !process.env.CI, timeout: 120_000 },
})

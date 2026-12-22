import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  testMatch: '*.spec.ts',
  workers: 1,
  projects: [
    { name: 'collections', testMatch: 'collections.spec.ts', use: { ...devices['Desktop Chrome'], baseURL: 'http://127.0.0.1:4181' } },
    { name: 'subscriptions', testMatch: 'subscriptions.spec.ts', use: { ...devices['Desktop Chrome'], baseURL: 'http://127.0.0.1:4182' } },
    { name: 'share-tokens', testMatch: 'share-tokens.spec.ts', use: { ...devices['Desktop Chrome'], baseURL: 'http://127.0.0.1:4183' } },
    { name: 'preview', testMatch: 'preview.spec.ts', use: { ...devices['Desktop Chrome'], baseURL: 'http://127.0.0.1:4184' } },
  ],
  webServer: [4181, 4182, 4183, 4184].map(port => ({
    command: 'node e2e/server.mjs',
    url: `http://127.0.0.1:${port}/api/health/live`,
    env: { E2E_PORT: String(port) },
    reuseExistingServer: false,
    timeout: 120_000,
  })),
})

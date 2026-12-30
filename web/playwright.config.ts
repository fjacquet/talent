import { defineConfig, devices } from '@playwright/test'

// Another port when several working copies are tested at once.
const port = process.env.TALENT_E2E_PORT ?? '4173'
const origin = `http://localhost:${port}`
// Nothing listens on port 1: the shell must be served with the database down.
const unreachable = 'postgres://talent@127.0.0.1:1/talent'

export default defineConfig({
  // The machines of GitHub are slow at times: a test that passes the second time is reported as flaky.
  retries: process.env.CI ? 1 : 0,
  // One per processor of the machine of GitHub; the default is half.
  workers: process.env.CI ? 4 : undefined,
  testDir: 'e2e',
  forbidOnly: !!process.env.CI,
  use: { baseURL: origin },
  projects: [{ name: 'chromium', use: devices['Desktop Chrome'] }],
  webServer: {
    command: 'go run ./cmd/talent serve',
    cwd: '..',
    url: origin,
    timeout: 120_000,
    env: {
      TALENT_ADDR: `localhost:${port}`,
      TALENT_ORIGIN: origin,
      TALENT_DATABASE_URL: unreachable,
      TALENT_AUTH_DATABASE_URL: unreachable,
    },
  },
})

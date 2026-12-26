import { defineConfig, devices } from '@playwright/test'

const origin = 'http://localhost:4173'
// Nothing listens on port 1: the shell must be served with the database down.
const unreachable = 'postgres://talent@127.0.0.1:1/talent'

export default defineConfig({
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
      TALENT_ADDR: 'localhost:4173',
      TALENT_ORIGIN: origin,
      TALENT_DATABASE_URL: unreachable,
      TALENT_AUTH_DATABASE_URL: unreachable,
      TALENT_TRIAL: '1',
    },
  },
})

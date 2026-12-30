// The real binary with a real, throwaway PostgreSQL. Needs Docker, and `vite build` before.
import { test as base, expect, type BrowserContext, type CDPSession, type Page } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const repository = fileURLToPath(new URL('../..', import.meta.url))

export type Server = {
  origin: string
  /** Runs a talent command, such as invite-space, and returns what it prints. */
  talent: (...args: string[]) => string
  sql: (query: string) => string
}

type Fixtures = {
  /** The virtual authenticator of the page, which answers every request by itself. */
  authenticator: Authenticator
}

export type Authenticator = {
  count: () => Promise<number>
  /** A lost device and a new one: the keys it held are gone. */
  replace: () => Promise<void>
}

async function addAuthenticator(cdp: CDPSession): Promise<string> {
  const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  })
  return authenticatorId
}

export async function virtualAuthenticator(page: Page): Promise<Authenticator> {
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  let authenticatorId = await addAuthenticator(cdp)
  return {
    count: async () => (await cdp.send('WebAuthn.getCredentials', { authenticatorId })).credentials.length,
    replace: async () => {
      await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
      authenticatorId = await addAuthenticator(cdp)
    },
  }
}

const docker = (args: string[], input?: string) => execFileSync('docker', args, { input, encoding: 'utf8' }).trim()

async function until(ready: () => unknown, what: string) {
  for (let n = 0; n < 120; n++) {
    try {
      if (await ready()) return
    } catch {
      // not yet
    }
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  throw new Error(`${what} is not ready`)
}

async function serve(port: number, use: (server: Server) => Promise<void>, settings: Record<string, string> = {}) {
  const container = `talent-e2e-${process.pid}-${port}`
  const work = mkdtempSync(join(tmpdir(), 'talent-e2e-'))
  const origin = `http://localhost:${port}`
  let process_: ReturnType<typeof spawn> | undefined
  try {
    docker(['run', '-d', '--name', container, '-e', 'POSTGRES_PASSWORD=throwaway', '-p', '127.0.0.1::5432', 'pgvector/pgvector:pg18'])
    // Over TCP: the initialisation server listens on the socket only.
    await until(() => docker(['exec', container, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres']), 'PostgreSQL')
    const passwords = ['owner', 'app', 'auth', 'backup'].map((role) => `\\set ${role}_password throwaway\n`).join('')
    docker(
      ['exec', '-i', container, 'psql', '-q', '-U', 'postgres'],
      passwords + readFileSync(join(repository, 'deploy/sql/roles.sql'), 'utf8'),
    )
    const address = docker(['port', container, '5432/tcp']).split('\n')[0]
    const url = (role: string) => `postgres://talent_${role}:throwaway@${address}/talent`

    const binary = join(work, 'talent')
    execFileSync('go', ['build', '-o', binary, './cmd/talent'], { cwd: repository, stdio: 'inherit' })
    const env = {
      ...process.env,
      TALENT_ADDR: `localhost:${port}`,
      TALENT_ORIGIN: origin,
      TALENT_DATABASE_URL: url('app'),
      TALENT_AUTH_DATABASE_URL: url('auth'),
      TALENT_MIGRATE_URL: url('owner'),
      TALENT_OPERATOR: 'Camille Exemple',
      // No test asks outside.
      TALENT_QUOTES: 'off',
      ...settings,
    }
    const talent = (...args: string[]) => execFileSync(binary, args, { env, encoding: 'utf8' }).trim()
    talent('migrate')
    process_ = spawn(binary, ['serve'], { env, stdio: ['ignore', 'ignore', 'inherit'] })
    await until(async () => (await fetch(`${origin}/healthz`)).ok, 'talent')

    await use({
      origin,
      talent,
      sql: (query) => docker(['exec', container, 'psql', '-qtA', '-U', 'postgres', '-d', 'talent', '-c', query]),
    })
  } finally {
    process_?.kill()
    try {
      docker(['rm', '-f', '-v', container])
    } catch {
      // never created
    }
    rmSync(work, { recursive: true, force: true })
  }
}

const portOf = (worker: number) => 4180 + 100 * (Number(process.env.TALENT_E2E_PORT ?? 4173) - 4173) + worker

// The server counts attempts per client address: each test is another client.
let client = 0

/** As the app installed on the home screen: the only place where the device keeps anything. */
export const installed = (on: Page | BrowserContext) =>
  on.addInitScript(() => Object.defineProperty(navigator, 'standalone', { get: () => true }))

/** As private browsing or a refused storage do: the app keeps nothing on the device. */
export const keepNothing = (page: Page) =>
  page.addInitScript(() => Object.defineProperty(window, 'indexedDB', { get: () => undefined }))

export const test = base.extend<Fixtures, { server: Server }>({
  server: [
    // One container for each worker.
    async ({}, use, info) => serve(portOf(info.parallelIndex), use),
    { scope: 'worker', timeout: 240_000 },
  ],
  baseURL: async ({ server }, use) => use(server.origin),
  extraHTTPHeaders: async ({}, use) => use({ 'X-Forwarded-For': `10.0.${process.pid % 250}.${++client % 250}` }),
  // An answer still on its way through page.route when a test ends is no failure.
  page: async ({ page }, use) => {
    await use(page)
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  },
  authenticator: async ({ page }, use) => use(await virtualAuthenticator(page)),
})

/** The same with a demonstration server. */
export const demo = test.extend<object, { server: Server }>({
  server: [async ({}, use, info) => serve(portOf(info.parallelIndex), use, { TALENT_DEMO: '1' }), { scope: 'worker', timeout: 240_000 }],
})

/** The same with /mcp on. */
export const withMCP = test.extend<object, { server: Server }>({
  server: [async ({}, use, info) => serve(portOf(info.parallelIndex), use, { TALENT_MCP: 'on' }), { scope: 'worker', timeout: 240_000 }],
})

/** The same with a false AI service on this machine, which files every merchant under « Loisirs ». */
export const suggesting = test.extend<object, { asked: string[]; server: Server }>({
  asked: [async ({}, use) => use([]), { scope: 'worker' }],
  server: [
    async ({ asked }, use, info) => {
      const fake = createServer((request, response) => {
        let body = ''
        request.on('data', (chunk) => (body += chunk))
        request.on('end', () => {
          const prompt: string = JSON.parse(body).messages[0].content
          asked.push(prompt)
          const merchants = JSON.parse(/Merchants by number: (.*)$/m.exec(prompt)![1])
          const content = JSON.stringify(Object.fromEntries(Object.keys(merchants).map((n) => [n, 'Loisirs'])))
          response.end(JSON.stringify({ choices: [{ message: { content } }] }))
        })
      })
      await new Promise<void>((resolve) => fake.listen(0, '127.0.0.1', resolve))
      const settings = { TALENT_AI_URL: `http://127.0.0.1:${(fake.address() as AddressInfo).port}/v1`, TALENT_AI_MODEL: 'false', TALENT_AI_KEY: 'throwaway' }
      await serve(portOf(info.parallelIndex), use, settings)
      fake.close()
    },
    { scope: 'worker', timeout: 240_000 },
  ],
})

export { expect }

export const title = (page: Page, name: string | RegExp) => page.getByRole('heading', { level: 1, name })

/**
 * Goes to a screen as a link of the app does, without loading the page anew. The menus have a test of their
 * own, menu.spec.ts: any other test comes by here, so that a moved entry breaks none.
 */
export const toScreen = (page: Page, path: string) =>
  page.evaluate((to) => {
    // As React Router writes its own entries, so that the way back finds this one.
    history.pushState({ key: Math.random().toString(36).slice(2, 10), idx: (history.state?.idx ?? 0) + 1 }, '', to)
    dispatchEvent(new PopStateEvent('popstate'))
  }, path)

export const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })

/** Opens a new family invitation and registers. Returns the recovery codes. */
export async function register(page: Page, server: Server, name = 'Alix', family = 'Famille Exemple'): Promise<string[]> {
  await page.goto(server.talent('invite-space'))
  await page.getByLabel('Votre prénom').fill(name)
  await page.getByLabel('Nom de votre famille').fill(family)
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Vos dix codes de secours')).toBeVisible()
  return page.locator('.codes li').allInnerTexts()
}

export async function openApp(page: Page, family = 'Famille Exemple') {
  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  await button(page, 'Ouvrir Talent').click()
  await expect(title(page, family)).toBeVisible()
}

export async function signOut(page: Page) {
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await button(page, 'Se déconnecter').click()
  await expect(title(page, 'Budget familial')).toBeVisible()
}

export async function signIn(page: Page) {
  await button(page, 'Se connecter avec ma clé d’accès').click()
}

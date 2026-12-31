// A signed-in person with books, entered through the API as the screens of this jalon cannot all do it yet.
import AxeBuilder from '@axe-core/playwright'
import { crc32, deflateSync } from 'node:zlib'
import { button, expect, openApp, register, title, virtualAuthenticator, type Authenticator, type Server, toScreen } from './fixtures'
import type { Browser, Page } from '@playwright/test'

export async function start(page: Page, server: Server) {
  await register(page, server)
  await openApp(page)
}

export async function call<T = { id: string }>(page: Page, method: string, path: string, data?: unknown): Promise<T> {
  const response = await page.request.fetch(`/api/v1${path}`, { method, data })
  expect(response.ok(), `${method} ${path}: ${response.status()} ${await response.text()}`).toBe(true)
  return response.status() === 204 ? (undefined as T) : response.json()
}

export const spaceId = async (page: Page): Promise<string> =>
  (await call<{ spaces: { id: string }[] }>(page, 'GET', '/me')).spaces[0].id

const day = (offset = 0) => {
  const d = new Date()
  d.setDate(d.getDate() + offset)
  return d.toLocaleDateString('sv')
}
export { day }

export const account = (page: Page, space: string, name: string, currency = 'CHF', opening = '0', type = 'current') =>
  call(page, 'POST', `/spaces/${space}/accounts`, {
    name,
    type,
    currency,
    opening_balance: { amount: opening, currency },
    opening_date: '2020-01-01',
  })

export const categories = async (page: Page, space: string) =>
  Object.fromEntries(
    (await call<{ categories: { id: string; name: string }[] }>(page, 'GET', `/spaces/${space}/categories`)).categories.map((c) => [c.name, c.id]),
  )

export function operation(
  page: Page,
  space: string,
  account_id: string,
  amount: string,
  currency: string,
  more: { payee?: string; category?: string; date?: string } = {},
) {
  const money = { amount, currency }
  return call<{ id: string; version: number; payee_id?: string }>(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id,
    amount: money,
    operated_on: more.date ?? day(),
    payee: more.payee ?? '',
    splits: [{ category_id: more.category ?? null, amount: money }],
  })
}

/** A plain drawn picture: a disc on a transparent ground. */
export function drawnPng(width: number, height: number, [r, g, b]: [number, number, number]): Buffer {
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type), data])
    const out = Buffer.alloc(body.length + 8)
    out.writeUInt32BE(data.length)
    body.copy(out, 4)
    out.writeUInt32BE(crc32(body), body.length + 4)
    return out
  }
  const header = Buffer.alloc(13)
  header.writeUInt32BE(width)
  header.writeUInt32BE(height, 4)
  header.set([8, 6, 0, 0, 0], 8)
  const radius = Math.min(width, height) * 0.42
  const rows = Buffer.alloc(height * (1 + width * 4))
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const d = Math.hypot(x - width / 2, y - height / 2)
      if (d < radius && d > radius * 0.35) rows.set([r, g, b, 255], y * (1 + width * 4) + 1 + x * 4)
    }
  }
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', header),
    chunk('IDAT', deflateSync(rows)),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

/** No violation of axe and no sideways scroll, light and dark, on a phone and on a computer. */
export async function accessible(page: Page, screen: string) {
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 844 })
      // React Aria's announcer keeps an unnamed image for a few seconds after a pending button.
      const { violations } = await new AxeBuilder({ page }).exclude('[data-live-announcer]').analyze()
      const found = violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
      expect(found, `${screen} ${colorScheme} ${width}`).toEqual([])
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
      expect(overflow, `${screen} ${width} scrolls sideways`).toBeLessThanOrEqual(0)
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
}

/** Another member of the family, signed in on a device of their own. */
export async function member(page: Page, server: Server, browser: Browser, name = 'Noé') {
  const { url } = await call<{ url: string }>(page, 'POST', `/spaces/${await spaceId(page)}/invitations`)
  const context = await browser.newContext({
    baseURL: server.origin,
    extraHTTPHeaders: { 'X-Forwarded-For': `10.8.${process.pid % 250}.${++members % 250}` },
    locale: 'fr-CH',
    viewport: page.viewportSize(),
  })
  const other = await context.newPage()
  await virtualAuthenticator(other)
  await other.goto(url)
  await other.getByLabel('Votre prénom').fill(name)
  await other.getByRole('button', { name: 'Créer ma clé d’accès' }).click()
  await openApp(other)
  const { id } = await call(other, 'GET', '/me')
  return { page: other, context, id }
}
let members = 0

/** Gives a member a right on an account. */
export const share = async (page: Page, space: string, account_id: string, user: string, level = 'edit') =>
  call(page, 'PUT', `/spaces/${space}/accounts/${account_id}/access/${user}`, { level })

/** Ends every session, then lets the page notice it. */
export async function expire(page: Page, server: Server) {
  server.sql('DELETE FROM talent.session')
  await page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
  await expect(page.getByRole('dialog', { name: /Reconnectez-vous|Sign in again/ })).toBeVisible()
}

/** Every screen before and around the app, in one journey. */
export async function tour(page: Page, server: Server, authenticator: Authenticator, en: boolean, visit: (screen: string) => Promise<void>) {
  const t = (fr: string, english: string) => (en ? english : fr)
  const create = () => button(page, t('Créer ma clé d’accès', 'Create my passkey')).click()

  await page.goto(server.talent('invite-space'))
  await page.getByLabel(t('Votre prénom', 'Your first name')).fill('Alix')
  await page.getByLabel(t('Nom de votre famille', 'Your family’s name')).fill('Famille Exemple')
  await visit('invitation')
  await create()
  await expect(page.locator('.codes li')).toHaveCount(10)
  const [code] = await page.locator('.codes li').allInnerTexts()
  await visit('codes')
  await button(page, t('Télécharger', 'Download')).click()
  await page.getByLabel(t('J’ai mis ces codes en lieu sûr', 'I have put these codes somewhere safe')).check({ force: true })
  await button(page, t('Ouvrir Talent', 'Open Talent')).click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await visit('home')
  await toScreen(page, '/operations')
  await visit('operations')
  await toScreen(page, '/settings')
  await visit('settings')
  await expire(page, server)
  await visit('session-expired')
  await button(page, t('Se connecter avec ma clé d’accès', 'Sign in with my passkey')).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button(page, t('Se déconnecter', 'Sign out')).click()
  await expect(title(page, t('Budget familial', 'Family budget'))).toBeVisible()
  await visit('sign-in')
  await button(page, t('Utiliser un code de secours', 'Use a recovery code')).click()
  await visit('recovery-code')
  await authenticator.replace()
  await page.getByLabel(t('Code de secours', 'Recovery code')).fill(code)
  await button(page, t('Entrer', 'Enter')).click()
  await expect(title(page, t('Ajoutez une clé d’accès', 'Add a passkey'))).toBeVisible()
  await visit('add-passkey')
  await page.goto('/invitation#unknown')
  await expect(title(page, t('Ce lien ne peut plus être utilisé', 'This link can no longer be used'))).toBeVisible()
  await visit('dead-link')
}

/** What the device keeps, as it is. */
export const stored = (page: Page, store: 'copy' | 'queue') =>
  page.evaluate(
    (store) =>
      new Promise<Record<string, unknown>[]>((resolve, reject) => {
        const open = indexedDB.open('talent', 1)
        open.onerror = () => reject(open.error)
        open.onsuccess = () => {
          const all = open.result.transaction(store).objectStore(store).getAll()
          all.onsuccess = () => {
            open.result.close()
            resolve(all.result.filter((e) => e.key !== 'erased'))
          }
        }
      }),
    store,
  )

export const dialog = (page: Page) => page.getByRole('dialog')
export const summary = (page: Page) => page.locator('.summary')
export const amountField = (page: Page) => page.getByLabel('Montant', { exact: true })
export const chf = (amount: string) => ({ amount, currency: 'CHF' })
export const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toLocaleDateString('sv')

/** The first day of the month `back` months ago. */
export const monthsAgo = (back: number) => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - back, 1).toLocaleDateString('sv')
}

/** An operation as the API lists it, with what the tests read. */
export type Op = {
  id: string
  account_id: string
  amount: { amount: string; currency: string }
  operated_on: string
  state: string
  payee?: string
  payee_id?: string
  note?: string
  logo?: string
  project_id?: string
  transfer?: { id: string }
  splits: { kind: string; category_id?: string; amount: { amount: string }; refund: boolean }[]
}

export const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations

const shots = process.env.TALENT_SHOTS

/** `accessible`, then the screen as a phone shows it: what follows stays at that size. */
export async function checkPhone(page: Page, screen: string) {
  await accessible(page, screen)
  await page.setViewportSize({ width: 390, height: 844 })
  if (shots) await page.screenshot({ path: `${shots}/${screen}.png`, fullPage: true })
}

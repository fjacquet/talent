// The colour a person chooses: kept with their profile, applied before anything is painted, legible.
import { accessible, call } from './app'
import { button, demo as test, expect, signOut, title } from './fixtures'
import type { Page } from '@playwright/test'

test.use({ locale: 'fr-CH', viewport: { width: 1280, height: 844 } })

const shots = process.env.TALENT_SHOTS
const palettes = [['Vert', 'green'], ['Bleu', 'blue'], ['Prune', 'plum'], ['Terre cuite', 'terracotta'], ['Ardoise', 'slate']]
const frame = (page: Page) => page.evaluate(() => getComputedStyle(document.querySelector('.sidebar, .topbar, .auth .hero')!).backgroundColor)
const chosen = (page: Page) => page.evaluate(() => document.documentElement.dataset.color ?? 'green')

async function enter(page: Page, name: string) {
  await button(page, `Entrer comme ${name}`).click()
  await expect(title(page, 'Famille Exemple')).toBeAttached()
}

async function pick(page: Page, name: string, value: string) {
  await page.goto('/settings')
  await page.getByRole('radio', { name, exact: true }).click()
  await expect.poll(() => chosen(page)).toBe(value)
}

test('each palette is legible on the main screens, in both themes', async ({ page, server }) => {
  test.setTimeout(600_000)
  await page.goto(server.origin)
  await enter(page, 'Alix')
  for (const [name, value] of palettes) {
    await pick(page, name, value)
    for (const [path, screen] of [['/', 'home'], ['/operations', 'operations'], ['/budgets', 'budgets'], ['/settings', 'settings']]) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeAttached()
      await page.waitForLoadState('networkidle')
      await accessible(page, `${screen} ${value}`)
      if (shots && (screen === 'home' || screen === 'settings')) {
        await page.setViewportSize({ width: 1280, height: 844 })
        for (const theme of ['light', 'dark'] as const) {
          await page.emulateMedia({ colorScheme: theme })
          await page.screenshot({ path: `${shots}/color-${value}-${screen}-${theme}.png` })
        }
        await page.emulateMedia({ colorScheme: 'light' })
      }
      await page.setViewportSize({ width: 1280, height: 844 })
    }
  }
})

test('the colour follows the person, not the device', async ({ page, server }) => {
  await page.goto(server.origin)
  await enter(page, 'Alix')
  await pick(page, 'Vert', 'green')
  const green = await frame(page)
  await pick(page, 'Prune', 'plum')
  const plum = await frame(page)
  expect(plum).not.toBe(green)
  expect(await page.locator('meta[name="theme-color"]').getAttribute('content')).toBe(plum)

  // There before the application runs: no flash of green.
  await page.route(/\/assets\/.*\.js$/, (route) => route.abort())
  await page.goto('/')
  expect(await chosen(page)).toBe('plum')
  await page.unroute(/\/assets\/.*\.js$/)

  // Signed out: as it came. Another person finds their own.
  await page.goto('/')
  await signOut(page)
  expect(await chosen(page)).toBe('green')
  await enter(page, 'Sacha')
  await expect.poll(() => chosen(page)).toBe('green')
  await signOut(page)
  await enter(page, 'Alix')
  await expect.poll(() => chosen(page)).toBe('plum')

  // Another device of the same person: nothing kept there, the server says it.
  await page.evaluate(() => localStorage.removeItem('talent.color'))
  await page.reload()
  await expect.poll(() => chosen(page)).toBe('plum')
  await call(page, 'PATCH', '/me', { color: 'green' })
})

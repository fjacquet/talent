// Reading a curve: any day of it by mouse, finger or keyboard, without getting in the way of the page.
import type { Page } from '@playwright/test'
import { accessible, account, call, operation, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

// Set to a folder to keep pictures of the curves at both widths, light and dark.
const shots = process.env.TALENT_SHOTS
async function shot(page: Page, name: string) {
  if (!shots) return
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 844 })
      await page.locator('.history-card').first().screenshot({ path: `${shots}/${name}-${width}-${colorScheme}.png` })
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize({ width: 390, height: 844 })
}

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toLocaleDateString('sv')

test('any day of the net worth, by mouse, keyboard and finger', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-300', 'CHF', { date: ago(250) })
  await operation(page, space, id, '2000', 'CHF', { date: ago(100) })
  await page.goto('/reports')
  const card = page.locator('.history-card')
  const curve = card.getByRole('img', { name: /Courbe du patrimoine en CHF/ })
  const range = card.getByRole('slider')
  const chosen = card.locator('.curve-day')
  const now = card.locator('.now')
  // The last day at first.
  await expect(now).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.curve-change')).toContainText(/\+1.700,00\sCHF depuis le/)
  const lastDay = (await chosen.textContent())!
  const days = Number(await range.getAttribute('max'))
  expect([365, 366]).toContain(days)
  // The table is written when it is opened.
  await expect(card.locator('tbody tr')).toHaveCount(0)
  await shot(page, 'net-worth')

  await curve.scrollIntoViewIfNeeded()
  const box = (await curve.boundingBox())!
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2)
  await expect(now).toContainText(/700,00\sCHF/)
  await expect(chosen).not.toHaveText(lastDay)

  await range.focus()
  const rank = async () => Number(await range.inputValue())
  await page.keyboard.press('Home')
  expect(await rank()).toBe(0)
  await expect(now).toContainText(/1.000,00\sCHF/)
  await expect(range).toHaveAttribute('aria-valuetext', new RegExp(`^${await chosen.textContent()}, 1.000,00\\sCHF$`))
  await page.keyboard.press('PageUp')
  expect(await rank()).toBe(10)
  await page.keyboard.press('ArrowLeft')
  expect(await rank()).toBe(9)
  await page.keyboard.press('End')
  expect(await rank()).toBe(days)

  // A finger: up or down scrolls the page and chooses nothing, sideways chooses.
  const touch = await page.context().newCDPSession(page)
  await touch.send('Emulation.setTouchEmulationEnabled', { enabled: true })
  await page.evaluate(() => window.scrollTo(0, 0))
  await curve.scrollIntoViewIfNeeded()
  const swipe = async (xDistance: number, yDistance: number) => {
    const at = (await curve.boundingBox())!
    await touch.send('Input.synthesizeScrollGesture', {
      x: Math.round(at.x + at.width / 4), y: Math.round(at.y + at.height / 2), xDistance, yDistance, gestureSourceType: 'touch', speed: 600,
    })
  }
  const scrolled = () => page.evaluate(() => window.scrollY)
  const before = await scrolled()
  const room = await page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight - window.scrollY)
  // Towards whichever end of the page has room.
  await swipe(0, room > 100 ? -150 : 150)
  await expect.poll(async () => Math.abs((await scrolled()) - before)).toBeGreaterThan(50)
  expect(await rank()).toBe(days)
  await swipe(150, 0)
  await expect.poll(rank).toBeLessThan(days)
  const slid = await rank()
  // It stays where the finger left it, until the period changes.
  const at = (await curve.boundingBox())!
  await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: at.x + 8, y: at.y + at.height / 2 }] })
  await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  await expect.poll(rank).toBeLessThan(slid)
  await page.getByRole('radio', { name: '1 mois' }).check()
  await expect(now).toContainText(/2.700,00\sCHF/)
  await expect(chosen).toHaveText(lastDay)
  await page.getByRole('radio', { name: '1 an' }).check()
  await expect(chosen).toHaveText(lastDay)

  // Two fingers, as to zoom, choose nothing.
  await page.getByRole('radio', { name: '1 an' }).check()
  await curve.scrollIntoViewIfNeeded()
  const on = (await curve.boundingBox())!
  const fingers = (type: 'touchStart' | 'touchMove', ...xs: number[]) =>
    touch.send('Input.dispatchTouchEvent', { type, touchPoints: xs.map((x, id) => ({ id, x: on.x + x * on.width, y: on.y + on.height / 2 })) })
  await fingers('touchStart', 0.3)
  await fingers('touchStart', 0.3, 0.7)
  for (const apart of [0.01, 0.05, 0.1, 0.2]) await fingers('touchMove', 0.3 - apart, 0.7 + apart)
  await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  await expect(chosen).toHaveText(lastDay)
  expect(await curve.evaluate((e) => getComputedStyle(e).touchAction)).toBe('pan-y pinch-zoom')

  await accessible(page, 'reports with a curve')
})

test('no curve under two known days', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Neuf', type: 'current', currency: 'CHF', opening_balance: { amount: '50', currency: 'CHF' }, opening_date: ago(0),
  })
  await page.goto('/reports')
  const card = page.locator('.history-card')
  await expect(card.locator('.now')).toContainText(/50,00\sCHF/)
  await expect(card.getByRole('img')).toHaveCount(0)
  await expect(card.getByRole('slider')).toHaveCount(0)
})

test('a price carried on is read with the day it is of', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Crypto', 'CHF', '50000', 'invest')).id
  const holding = crypto.randomUUID()
  const path = `/spaces/${space}/holdings/${holding}`
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: id, name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: ago(200), kind: 'buy', quantity: '0.1', amount: { amount: '4000', currency: 'CHF' },
  })
  await call(page, 'PUT', `${path}/prices`, { day: ago(100), price: '50000' })
  await page.goto(`/holdings/${holding}`)
  await expect(title(page, 'Bitcoin')).toBeVisible()
  const curve = page.locator('.price-curve')
  await expect(curve.locator('.now')).toContainText(/50.000,00\sCHF/)
  await expect(curve.locator('.curve-known')).toContainText('cours du')
  await expect(curve.locator('.curve-change')).toContainText(/\+10.000,00\sCHF \(\+25\s?%\)/)
  await expect(curve.getByRole('slider')).toHaveAttribute('aria-valuetext', /50.000,00 CHF, cours du/)
  await shot(page, 'price')
  await accessible(page, 'position with a curve')
  // A month holds the one price known before it, carried: no line.
  await curve.getByRole('radio', { name: '1 mois' }).check()
  await expect(curve.getByText('Pas assez de cours sur cette période')).toBeVisible()
})

test('days on which no account was open have no row in the table', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const francs = (amount: string) => ({ amount, currency: 'CHF' })
  const points = [{ date: ago(2), balance: francs('1.00') }, { date: ago(1) }, { date: ago(0), balance: francs('2.00') }]
  await page.route(/\/reports\/net-worth/, (route) => route.fulfill({ json: { currencies: [{ currency: 'CHF', points }], left_out: 0 } }))
  await page.goto('/reports')
  await page.getByText('Tableau des chiffres').click()
  await expect(page.locator('.history-card tbody tr')).toHaveCount(2)
  await expect(page.locator('.history-card tbody')).not.toContainText('Valeur inconnue')
})

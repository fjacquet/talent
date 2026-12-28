// What a category or a budget line adds up to, above the list of its operations.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { expect, test, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

// Set to a folder to keep pictures of the pages at both widths, light and dark.
const shots = process.env.TALENT_SHOTS
async function shot(page: Page, name: string) {
  if (!shots) return
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 844 })
      await page.screenshot({ path: `${shots}/${name}-${width}-${colorScheme}.png`, fullPage: true })
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize({ width: 390, height: 844 })
}

const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toLocaleDateString('sv')
/** The first day of the month `back` months ago. */
const monthsAgo = (back: number) => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - back, 1).toLocaleDateString('sv')
}

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const c = await categories(page, space)
  return { space, courant, c }
}

const card = (page: Page) => page.locator('.history-card')
const summary = (page: Page) => page.locator('.summary')
const curve = (page: Page) => card(page).getByRole('img')
const choose = (page: Page, name: string) => page.getByRole('radio', { name, exact: true }).check()
const of = (category: string, more = '') => `/operations?category=${category}&side=spent&currency=CHF&state=posted${more}`

async function press(page: Page, key: string, times = 1) {
  await card(page).getByRole('slider').focus()
  for (let i = 0; i < times; i++) await page.keyboard.press(key)
}

/** The figures of the table of the card, added up. */
async function tableSum(page: Page) {
  await card(page).getByText('Tableau des chiffres').click()
  const rows = card(page).locator('tbody td')
  await expect(rows.first()).toBeVisible()
  const cells = await rows.allTextContents()
  await card(page).getByText('Tableau des chiffres').click()
  return cells.reduce((sum, c) => sum + Number(c.replace('−', '-').replace(/[^0-9,.-]/g, '').replace(',', '.')), 0)
}

test('a category: its total, the period before in words, and by month', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant, c } = await books(page, server)
  const food = c['Alimentation']
  await operation(page, space, courant, '-100', 'CHF', { category: food, date: ago(50), payee: 'Épicerie' })
  await operation(page, space, courant, '-220', 'CHF', { category: food, date: ago(10), payee: 'Marché' })
  await operation(page, space, courant, '-30', 'CHF', { category: food, payee: 'Marché' })

  await page.goto(of(food))
  await expect(summary(page)).toContainText(amount('−350,00 CHF'))
  await expect(card(page).getByRole('heading', { name: 'Dépensé en CHF' })).toBeVisible()
  await expect(card(page).locator('.now')).toContainText(amount('350,00 CHF'))
  await expect(card(page)).not.toContainText('depuis le')
  await expect(card(page).locator('.that-day .op')).toContainText('Marché')

  // A month, and the month before on the same day.
  await choose(page, '1 mois')
  const change = card(page).locator('.curve-change')
  await expect(card(page).locator('.now')).toContainText(amount('250,00 CHF'))
  await expect(change).toHaveText(amount('150,00 CHF de plus que la période d’avant au même jour'))
  await expect(card(page)).toContainText('En pointillé, la période d’avant : du')
  await expect(card(page).locator('polyline.behind')).toHaveCount(1)
  await shot(page, 'category')
  await press(page, 'ArrowLeft', 12)
  await expect(change).toHaveText(amount('100,00 CHF de moins que la période d’avant au même jour'))
  await press(page, 'Home')
  await expect(change).toHaveText('Autant que la période d’avant au même jour')

  // Since the first operation: nothing before to compare with, and the line starts above zero.
  await choose(page, 'Tout')
  await expect(card(page).locator('.now')).toContainText(amount('350,00 CHF'))
  await expect(change).toHaveCount(0)
  await expect(card(page).locator('polyline.behind')).toHaveCount(0)
  const first = (await curve(page).locator('polyline').getAttribute('points'))!.split(' ')[0]
  expect(Number(first.split(',')[1])).toBeLessThan(130)

  await choose(page, '1 an')
  await choose(page, 'Par mois')
  await expect(curve(page).locator('rect')).toHaveCount(13)
  await expect(curve(page)).toHaveAccessibleName(/Dépensé en CHF par mois/)
  await press(page, 'End')
  await expect(card(page).getByRole('slider')).toHaveAttribute('aria-valuetext', /en cours/)
  await expect(card(page).locator('.curve-day')).toContainText('en cours')
  expect(await tableSum(page)).toBeCloseTo(350)
  await accessible(page, 'category by month')
  await shot(page, 'months')
  // Kept on the device.
  await page.reload()
  await expect(page.getByRole('radio', { name: 'Par mois' })).toBeChecked()

  // Within one month there is nothing to set side by side: the total, without the choice.
  await page.goto(of(food, `&from=${monthsAgo(0)}&to=${ago(0)}`))
  await expect(card(page).locator('.now')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Par mois' })).toHaveCount(0)
  await expect(page.getByRole('radio', { name: '1 an' })).toHaveCount(0)

  // What the list selects otherwise has no curve.
  for (const path of [of(food, '&q=Mar'), `/operations?category=${food}`, of(food, '&payee=none')]) {
    await page.goto(path)
    await expect(summary(page).or(page.getByRole('heading', { name: 'Aucune opération ne correspond.' }))).toBeVisible()
    await expect(card(page)).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'Cumul' })).toHaveCount(0)
  }
  // Nothing counted: no curve, and no period said.
  await page.goto(of(c['Sport']))
  await expect(page.getByText('Rien sur cette période.')).toBeVisible()
  await expect(card(page)).toHaveCount(0)
})

test('from a report, the last value is the total of the list', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-30', 'CHF', { category: c['Alimentation'], payee: 'Marché' })
  await operation(page, space, courant, '-12.50', 'CHF', { category: c['Alimentation'], date: monthsAgo(0) })
  await page.goto('/reports')
  await page.locator('.sankey-card').getByRole('button', { name: /^Alimentation/ }).click()
  await page.locator('.sankey-detail').getByRole('link').click()
  await expect(summary(page)).toContainText(amount('−42,50 CHF'))
  await expect(card(page).locator('.now')).toContainText(amount('42,50 CHF'))
})

test('a budget line shows its planned amount', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const food = c['Alimentation']
  await operation(page, space, courant, '-60', 'CHF', { category: food, date: monthsAgo(1), payee: 'Boulangerie' })
  await operation(page, space, courant, '-90', 'CHF', { category: food, payee: 'Marché' })
  const line = { category_id: food, side: 'spent', amount: { amount: '400', currency: 'CHF' }, every: 1, unit: 'month', starts_on: monthsAgo(2), ends_on: null, carry: false }
  await call(page, 'POST', `/spaces/${space}/budgets`, { name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line] })
  await page.goto('/budgets')
  await page.getByRole('region', { name: 'Ménage' }).getByRole('link', { name: /^Alimentation/ }).click()
  await expect(summary(page)).toContainText(amount('−90,00 CHF'))
  await expect(card(page).locator('.now')).toContainText(amount('90,00 CHF'))
  // The month before, whole: the same address with another day.
  await page.goto(page.url().replace(/date=[0-9-]+/, `date=${monthsAgo(1)}`))
  await expect(card(page).getByRole('heading', { name: 'Ligne de budget en CHF' })).toBeVisible()
  await expect(card(page).locator('.now')).toContainText(amount('60,00 CHF'))
  await expect(card(page).locator('.curve-level')).toContainText(amount('Prévu 400,00 CHF'))
  await expect(card(page).locator('line.level')).toHaveCount(1)
  await expect(card(page).locator('.curve-change')).toHaveCount(0)
  await expect(page.getByRole('radio', { name: 'Par mois' })).toHaveCount(0)
  await press(page, 'Home')
  await expect(card(page).locator('.that-day .op')).toContainText('Boulangerie')
  await accessible(page, 'budget line')
  await shot(page, 'budget')
  // What no line takes has no curve.
  await page.goto(`/operations?${new URLSearchParams({ ...Object.fromEntries(new URL(page.url()).searchParams), line: 'none' })}`)
  await expect(page.getByRole('heading', { name: 'Aucune opération ne correspond.' }).or(summary(page))).toBeVisible()
  await expect(card(page)).toHaveCount(0)
})

test('without network the list asks for no curve and says why', async ({ page, context, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-30', 'CHF', { category: c['Alimentation'] })
  await page.goto('/operations')
  await expect(summary(page)).toBeVisible()
  await context.setOffline(true)
  await page.evaluate(() => window.dispatchEvent(new Event('offline')))
  const asked: string[] = []
  page.on('request', (r) => r.url().includes('/reports/running') && asked.push(r.url()))
  await page.evaluate((path) => {
    window.history.pushState({}, '', path)
    window.dispatchEvent(new PopStateEvent('popstate'))
  }, of(c['Alimentation']))
  await expect(page.getByText('Cumul : Cela demande le réseau.')).toBeVisible()
  await expect(card(page)).toHaveCount(0)
  expect(asked).toEqual([])
})

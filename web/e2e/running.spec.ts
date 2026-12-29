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
  // The first month of the year shown is cut, and says from which day.
  await press(page, 'Home')
  const since = new RegExp(`, depuis le ${Number(ago(0).slice(8))}$`)
  await expect(card(page).locator('.curve-day')).toHaveText(since)
  await expect(card(page).getByRole('slider')).toHaveAttribute('aria-valuetext', /, depuis le \d+, 0/)
  // A month without anything is chosen all the same, and seen.
  await expect(curve(page).locator('rect.chosen')).toHaveAttribute('height', '1')
  await card(page).getByText('Tableau des chiffres').click()
  await expect(card(page).locator('tbody th').first()).toHaveText(since)
  await card(page).getByText('Tableau des chiffres').click()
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

  // Cut at both ends by the dates of the filters.
  await page.goto(of(food, `&from=${monthsAgo(2).slice(0, 8)}03&to=${monthsAgo(1).slice(0, 8)}14`))
  await choose(page, 'Par mois')
  await press(page, 'Home')
  await expect(card(page).locator('.curve-day')).toHaveText(/, depuis le 3$/)
  await press(page, 'End')
  await expect(card(page).locator('.curve-day')).toHaveText(/, jusqu’au 14$/)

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

test('nothing is compared with a period before that has no operation, and a zero one is', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const food = c['Alimentation']
  await operation(page, space, courant, '-30', 'CHF', { category: food, payee: 'Marché' })
  await page.goto(of(food))
  // The one reading with an end is that of the period before.
  const before = page.waitForResponse((r) => r.url().includes('/reports/running?') && new URL(r.url()).searchParams.has('to'))
  await choose(page, '1 mois')
  await expect(card(page).locator('.now')).toContainText(amount('30,00 CHF'))
  // The period before has answered, with no point, and the page has drawn what follows from it.
  await (await before).finished()
  await page.evaluate(() => new Promise((drawn) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(drawn)), 100)))
  await expect(card(page).locator('.curve-change')).toHaveCount(0)
  await expect(card(page)).not.toContainText('En pointillé')
  await expect(card(page).locator('polyline.behind')).toHaveCount(0)

  // Spent and refunded before: nothing in all, and that is a figure to compare with.
  await operation(page, space, courant, '-50', 'CHF', { category: food, date: ago(45) })
  await operation(page, space, courant, '50', 'CHF', { category: food, date: ago(45) })
  await page.reload()
  await choose(page, '1 mois')
  await expect(card(page).locator('.curve-change')).toHaveText(amount('30,00 CHF de plus que la période d’avant au même jour'))
  await expect(card(page)).toContainText('En pointillé, la période d’avant : du')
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
  await expect(card(page).getByRole('heading', { name: 'Alimentation (budget Ménage), en CHF' })).toBeVisible()
  await expect(card(page).locator('.now')).toContainText(amount('60,00 CHF'))
  await expect(card(page).locator('.curve-level')).toContainText(amount('Prévu 400,00 CHF'))
  await expect(card(page).locator('line.level')).toHaveCount(1)
  await expect(card(page).locator('.curve-change')).toHaveCount(0)
  await expect(page.getByRole('radio', { name: 'Par mois' })).toHaveCount(0)
  await press(page, 'Home')
  await expect(card(page).locator('.that-day .op')).toContainText('Boulangerie')
  await accessible(page, 'budget line')
  await shot(page, 'budget')
  // Nothing spent in the period yet: its planned amount all the same.
  await page.goto(`/operations?${new URLSearchParams({ ...Object.fromEntries(new URL(page.url()).searchParams), date: monthsAgo(2) })}`)
  await expect(card(page).locator('.now')).toContainText(amount('0,00 CHF'))
  await expect(card(page).locator('.curve-level')).toContainText(amount('Prévu 400,00 CHF'))
  // A period that began today has one point, and its planned amount.
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Neuf', currency: 'CHF', account_ids: [courant], lines: [{ ...line, category_id: c['Sport'], starts_on: ago(0) }],
  })
  // The cards of a phone: a computer shows a table.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/budgets')
  await page.getByRole('region', { name: 'Neuf' }).getByRole('link', { name: /^Sport/ }).click()
  await expect(card(page).locator('.now')).toContainText(amount('0,00 CHF'))
  await expect(card(page).locator('.curve-level')).toContainText(amount('Prévu 400,00 CHF'))
  await page.goto('/budgets')
  await page.getByRole('region', { name: 'Ménage' }).getByRole('link', { name: /^Alimentation/ }).click()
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

test('a period of years still has its months', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-40', 'CHF', { category: c['Alimentation'], date: ago(500) })
  await operation(page, space, courant, '-2', 'CHF', { category: c['Alimentation'] })
  await page.goto(of(c['Alimentation']))
  await choose(page, 'Tout')
  await choose(page, 'Par mois')
  await expect.poll(() => curve(page).locator('rect').count()).toBeGreaterThan(16)
  expect(await tableSum(page)).toBeCloseTo(42)
})

test('no period before is drawn or said while another period loads', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-40', 'CHF', { category: c['Alimentation'], date: ago(400) })
  await operation(page, space, courant, '-1', 'CHF', { category: c['Alimentation'], date: ago(45) })
  await operation(page, space, courant, '-2', 'CHF', { category: c['Alimentation'] })
  await page.goto(of(c['Alimentation']))
  await expect(card(page).locator('polyline.behind')).toHaveCount(1)
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route('**/reports/running?*', async (route) => {
    await held
    await route.continue()
  })
  await choose(page, '1 mois')
  await expect(card(page).locator('polyline.behind')).toHaveCount(0)
  await expect(card(page).locator('.curve-change')).toHaveCount(0)
  await expect(card(page)).not.toContainText('En pointillé')
  answer()
  await expect(card(page).locator('.curve-change')).toContainText('de plus')
})

test('back from an operation, the list under a curve is where it was left', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant, c } = await books(page, server)
  for (let i = 0; i < 14; i++) {
    await operation(page, space, courant, '-5', 'CHF', { category: c['Alimentation'], date: ago(i * 2), payee: `Étal ${i}` })
  }
  for (const path of [of(c['Alimentation']), `/accounts/${courant}`]) {
    await page.goto(path)
    // A phone keeps the curve of an account behind its title, and opens it again on the way back.
    if (path === `/accounts/${courant}`) await page.getByRole('heading', { name: 'Évolution du solde' }).click()
    await expect(card(page).locator('.that-day .op').first()).toBeVisible()
    const row = page.locator('[data-chunk] a[data-id]').nth(10)
    await row.scrollIntoViewIfNeeded()
    const top = () => row.evaluate((e) => Math.round(e.getBoundingClientRect().top))
    const left = await top()
    await row.click()
    await expect(row).toHaveCount(0)
    await page.goBack()
    await expect(card(page).locator('.that-day .op').first()).toBeAttached()
    // Past the time a choice settles before its operations are asked for.
    await page.waitForTimeout(700)
    expect(Math.abs((await top()) - left), path).toBeLessThanOrEqual(2)
  }
})

test('a period before that cannot be read is said, and nothing is drawn of it', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-40', 'CHF', { category: c['Alimentation'], date: ago(400) })
  await operation(page, space, courant, '-2', 'CHF', { category: c['Alimentation'] })
  // Of the two readings, only that of the period before has an end.
  await page.route(/\/reports\/running\?.*[?&]to=/, (route) => route.fulfill({ status: 500, body: '' }))
  await page.goto(of(c['Alimentation']))
  await expect(card(page).locator('.now')).toContainText(amount('2,00 CHF'))
  await expect(card(page).getByRole('alert')).toBeVisible()
  await expect(card(page).locator('polyline.behind')).toHaveCount(0)
  await expect(card(page)).not.toContainText('En pointillé')
})

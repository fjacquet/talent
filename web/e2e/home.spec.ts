// The home page answers three questions: where one stands, within budget or not, and the securities.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, chf, day, operation, spaceId, start } from './app'
import { expect, test, title } from './fixtures'
import { amount } from './amount'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

const situation = (page: Page) => page.locator('.situation')
const budget = (page: Page) => page.getByRole('region', { name: 'Mon budget' })
const market = (page: Page) => page.getByRole('region', { name: 'Ma bourse' })
const line = (category_id: string | null, value: string, more: object = {}) => ({
  category_id, side: 'spent', amount: { amount: value, currency: 'CHF' }, every: 1, unit: 'month', starts_on: day(), ends_on: null, carry: false, ...more,
})

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  return { space, courant, c: await categories(page, space) }
}

// Bought yesterday: the history starts at the first movement, and one day is no curve.
async function securities(page: Page, space: string) {
  const broker = (await account(page, space, 'Courtage', 'CHF', '5000', 'invest')).id
  const holding = (await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: broker, name: 'Fonds Exemple', symbol: 'FEX', nature: 'security', currency: 'CHF' })).id
  await call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: holding, day: day(-1), kind: 'buy', quantity: '10', amount: { amount: '1000', currency: 'CHF' } })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: day(-1), price: '125' })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: day(), price: '130' })
  return holding
}

test('an account alone: its total, no change in a month, a link to make a budget and no securities', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, { name: 'Neuf', type: 'current', currency: 'CHF', opening_balance: { amount: '900', currency: 'CHF' }, opening_date: day() })
  await page.goto('/')
  await expect(situation(page).getByRole('heading', { name: 'Ma situation' })).toBeVisible()
  await expect(situation(page)).toContainText(amount('900,00 CHF'))
  await expect(page.getByRole('link', { name: 'Créer un budget' })).toBeVisible()
  await expect(budget(page)).toHaveCount(0)
  await expect(market(page)).toHaveCount(0)
  await expect(situation(page)).not.toContainText('depuis')
  await accessible(page, 'home, one account')
  await page.getByRole('link', { name: 'Créer un budget' }).click()
  await expect(title(page, 'Nouveau budget')).toBeVisible()
})

test('the phone’s home answers and no more', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await securities(page, space)
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], payee: 'Marché' })
  await call(page, 'POST', `/spaces/${space}/budgets`, { name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line(c['Alimentation'], '1600')] })
  await call(page, 'POST', `/spaces/${space}/goals`, { name: 'Vacances', account_id: courant, target: chf('900'), set_aside: chf('100') })
  // Without a category: something left to do.
  await operation(page, space, courant, '-12', 'CHF', { payee: 'Kiosque' })
  const main = page.getByRole('main')
  const headings = main.getByRole('heading', { level: 2 })
  await page.goto('/')
  await expect(headings).toHaveText(['Ma situation', 'Mon budget', 'Ma bourse'])

  const series = (payee: string, start: string) =>
    call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), account_id: courant, amount: chf('-30'), payee, every: 1, unit: 'month', start })
  for (const payee of ['Régie', 'Club', 'Forfait', 'Journal']) await series(payee, day())
  await series('Plus tard', day(20))
  await page.reload()
  await expect(headings).toHaveText(['Ma situation', 'Mon budget', 'Ma bourse', 'À venir'])
  await expect(main.locator('.op')).toHaveCount(3)
  await expect(main).not.toContainText('Plus tard')
  await expect(main.locator('.account-grid, .home-month, .totals')).toHaveCount(0)
  await expect(main.locator('.home-links')).toHaveCount(1)
  const y = async (locator: ReturnType<Page['locator']>) => (await locator.boundingBox())!.y
  const order = [
    await y(main.getByRole('link', { name: /à faire/ })),
    await y(situation(page)),
    await y(main.getByRole('link', { name: /Reste à vivre/ })),
    await y(budget(page)),
    await y(market(page)),
    await y(main.getByRole('heading', { name: 'À venir' })),
  ]
  expect(order).toEqual([...order].sort((a, b) => a - b))
  await accessible(page, 'home, phone')
})

test('the three blocks say their figures and each opens its page', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant, c } = await books(page, server)
  await securities(page, space)
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], payee: 'Marché' })
  await operation(page, space, courant, '-200', 'CHF', { category: c['Restaurants'], payee: 'Brasserie' })
  await operation(page, space, courant, '-300', 'CHF', { category: c['Alimentation'], date: day(10), payee: 'Traiteur' })
  await operation(page, space, courant, '-15', 'CHF', { category: c['Sport'] })
  await call(page, 'POST', `/spaces/${space}/budgets`, { name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line(c['Alimentation'], '1600'), line(c['Restaurants'], '160')] })

  await page.goto('/')
  // 10 000 opened, 605 spent, 1 000 of securities bought by no money of the account and worth 1 300: as on Comptes.
  const total = await situation(page).locator('.sit-figures .money.big').textContent()
  await expect(situation(page)).toContainText('depuis un mois')
  await expect(situation(page).locator('.spark polyline')).not.toHaveCount(0)
  await expect(situation(page).getByRole('slider')).toHaveCount(0)

  await expect(budget(page)).toContainText('Dans le budget, sauf Restaurants')
  await expect(budget(page)).toContainText(amount('290,00 CHF dépensés sur 1 760,00 CHF'))
  await expect(budget(page)).toContainText(amount('encore prévu 300,00 CHF'))
  await expect(budget(page)).toContainText(amount('reste 1 170,00 CHF'))
  await expect(budget(page)).toContainText(amount('Restaurants : au-dessus de 40,00 CHF'))
  await expect(budget(page)).toContainText(amount('15,00 CHF hors budget'))
  await expect(market(page)).toContainText(amount('1 300,00 CHF'))
  await accessible(page, 'home')
  await page.setViewportSize({ width: 390, height: 844 })

  await page.goto('/check')
  await expect(page.locator('.hero .totals .money')).toHaveText(total!)
  await expect(market(page)).toContainText(amount('1 300,00 CHF'))
  // 130 over 125: the move and the titles that moved, the gain on its page alone.
  await expect(market(page)).toContainText('depuis le cours précédent')
  await expect(market(page).locator('.mover')).toContainText(['Fonds Exemple'])
  await expect(market(page).locator('.mover')).toContainText([/\+4,0\s%/])
  await expect(market(page)).not.toContainText(amount('+300,00'))
  await accessible(page, 'check')
  await page.setViewportSize({ width: 390, height: 844 })
  await market(page).getByRole('link', { name: 'Tout voir : Ma bourse' }).click()
  await expect(title(page, 'Ma bourse')).toBeVisible()
  await expect(page.locator('.market')).toContainText(amount('+300,00 CHF'))
  await page.goto('/check')
  await page.getByRole('link', { name: 'Chercher' }).click()
  await expect(page.getByRole('searchbox')).toBeFocused()
  await page.goto('/')
  await situation(page).getByRole('link').click()
  await expect(title(page, 'Patrimoine net')).toBeInViewport()
  await page.goto('/')
  await budget(page).locator('a.budget-summary').click()
  await expect(title(page, 'Budgets')).toBeVisible()

  // A computer says more with the same figures: the year is read, every line has its own, the positions and what comes.
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/')
  await expect(situation(page).getByRole('slider')).toHaveCount(1)
  // One currency: its year takes the whole block.
  const width = async (selector: string) => (await situation(page).locator(selector).boundingBox())!.width
  expect(await width('.year')).toBeCloseTo(await width('.sit-head'), 0)
  await situation(page).getByRole('slider').press('Home')
  const row = budget(page).getByRole('row', { name: /^Restaurants/ })
  await expect(row).toContainText(amount('Au-dessus de 40,00'))
  await expect(row.getByRole('cell')).toHaveText([amount('200,00'), '—', amount('160,00')])
  await expect(market(page).locator('.mover')).toContainText(['Fonds Exemple'])
  await expect(page.getByRole('heading', { name: 'À venir', exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: /Traiteur/ }).first()).toBeVisible()
  await accessible(page, 'home, computer')
  await page.setViewportSize({ width: 1280, height: 900 })
  await row.getByRole('link', { name: 'Restaurants' }).click()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()

  await page.evaluate(() => localStorage.setItem('talent.language', 'en'))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await expect(page.getByRole('region', { name: 'My budget' })).toContainText('Within budget, except Eating out')
  await accessible(page, 'home in English')
})

test('a block keeps its place while it loads, says that it failed, and leaves the others', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await call(page, 'POST', `/spaces/${space}/budgets`, { name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line(c['Alimentation'], '100')] })
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route('**/reports/{situation,net-worth?*}', async (route) => {
    await held
    await route.continue()
  })
  await page.goto('/')
  await expect(situation(page).locator('.sit-figures')).toBeVisible()
  await expect(budget(page)).toContainText('Dans le budget')
  const height = (await situation(page).boundingBox())!.height
  answer()
  await expect(situation(page)).toContainText('depuis un mois')
  await expect(situation(page).locator('.spark polyline')).not.toHaveCount(0)
  expect((await situation(page).boundingBox())!.height).toBeCloseTo(height, 0)

  await page.unroute('**/reports/{situation,net-worth?*}')
  const broken = { status: 500, contentType: 'application/problem+json', body: '{"type":"about:blank","title":"","status":500,"code":"internal"}' }
  await page.route('**/budgets?*', (route) => route.fulfill(broken))
  await page.route('**/reports/situation', (route) => route.fulfill(broken))
  await page.reload()
  await expect(situation(page)).toContainText('L’évolution n’a pas pu être lue.')
  await expect(budget(page).getByRole('button', { name: 'Réessayer' })).toBeVisible()
  await expect(situation(page)).toContainText(amount('5 000,00 CHF'))
})

test('my situation in one currency, chosen in the settings, and each by itself again', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '100')
  await account(page, space, 'Euros', 'EUR', '10')
  await page.goto('/settings')
  // Not check(): the radio moves once the server has kept the choice.
  await page.getByRole('radio', { name: 'Dans une seule monnaie' }).click()
  await expect(page.getByRole('radio', { name: 'Dans une seule monnaie' })).toBeChecked()
  await expect(page.getByLabel('Devise', { exact: true })).toHaveValue('CHF')

  // Nothing leaves the server of a test: without rates, each currency stays by itself and the block says why.
  await page.goto('/')
  await expect(situation(page)).toContainText('Cours des monnaies indisponibles')
  await expect(situation(page)).toContainText(amount('10,00 EUR'))

  const money = (value: string) => ({ amount: value, currency: 'CHF' })
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route('**/situation/converted?*', async (route) => {
    await held
    await route.fulfill({
      json: {
        currency: 'CHF', ready: true, pending: false, total: money('109.00'), change: money('4.50'), since: day(-30), rates_on: day(-1), left_out: 0, added_accounts: 1, added_holdings: 0, unpriced: 0,
        without_rate: [{ amount: '200.00', currency: 'SEK' }], points: [{ date: day(-30), balance: money('104.50') }, { date: day(), balance: money('109.00') }],
      },
    })
  })
  await page.reload()
  // While it is worked out, the block has its shape already, and never the currencies each by itself.
  await expect(situation(page)).toContainText('Chargement')
  await expect(situation(page).locator('.sit-figures')).toHaveCount(1)
  await expect(situation(page)).not.toContainText(amount('10,00 EUR'))
  const height = async () => (await situation(page).locator('.sit-rows').boundingBox())!.height
  const before = await height()
  answer()
  await expect(situation(page).locator('.sit-figures')).toHaveCount(1)
  await expect(situation(page)).toContainText(amount('109,00 CHF'))
  expect(await height()).toBeCloseTo(before, 0)
  await expect(situation(page)).toContainText('Total au cours du')
  await expect(situation(page)).toContainText(amount('sans 200,00 SEK, faute de cours'))
  await expect(situation(page)).toContainText('sans 1 compte ajouté')
  await accessible(page, 'home in one currency')

  await page.goto('/settings')
  await page.getByRole('radio', { name: 'Par monnaie' }).click()
  await expect(page.getByRole('radio', { name: 'Par monnaie' })).toBeChecked()
  await page.goto('/')
  await expect(situation(page).locator('.sit-figures')).toHaveCount(2)
})

test('the securities block is on the phone with securities, says the value of its page and goes once all is sold', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '100')
  await page.goto('/')
  await expect(situation(page)).toBeVisible()
  await expect(market(page)).toHaveCount(0)

  const holding = await securities(page, space)
  await page.reload()
  await expect(market(page)).toContainText(amount('1 300,00 CHF'))
  await expect(market(page).locator('.spark polyline')).not.toHaveCount(0)
  await expect(market(page)).toContainText('elle monte aussi quand vous achetez')
  await page.goto('/portfolio')
  await expect(page.locator('.history-card')).toContainText(amount('1 300,00 CHF'))
  await expect(page.locator('.market')).not.toContainText(amount('1 300,00 CHF'))
  await expect(page.getByRole('slider')).toHaveCount(1)
  await expect(page.getByText('Cette courbe dit une valeur : elle monte aussi quand vous achetez.')).toBeVisible()
  await accessible(page, 'portfolio with its curve')

  await page.setViewportSize({ width: 390, height: 844 })
  await call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: holding, day: day(), kind: 'sell', quantity: '10', amount: { amount: '1300', currency: 'CHF' } })
  await page.goto('/')
  await expect(situation(page)).toBeVisible()
  await expect(market(page)).toHaveCount(0)
})

test('the markets appear once the server has them, and are absent when it has none or fails', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await account(page, await spaceId(page), 'Courant', 'CHF', '100')
  const index = (symbol: string, name: string, ratio: string) => ({
    symbol, name, ratio, day: day(-1), closes: [{ day: day(-2), price: '100' }, { day: day(-1), price: '101' }],
  })
  const markets = [index('^A', 'Indice un', '0.004000'), index('^B', 'Indice deux', '-0.002000'), index('C-USD', 'Indice trois', '0.021000')]
  let asked = 0
  await page.route('**/markets', (route) => route.fulfill({ json: asked++ ? { pending: false, markets } : { pending: true, markets: [] } }))
  await page.goto('/')
  const card = page.getByRole('region', { name: 'Les marchés' })
  await expect(card).toContainText('Dernière clôture', { timeout: 15_000 })
  await expect(card).toContainText(day(-1).split('-').reverse().join('.'))
  await expect(card.getByRole('listitem')).toHaveText([/Indice un.*Hausse \+0,4\s%/, /Indice deux.*Baisse .0,2\s%/, /Indice trois.*\+2,1\s%/])
  await expect(card.getByRole('link', { name: 'Cours fournis par Yahoo Finance' })).toBeVisible()
  await accessible(page, 'home with the markets')

  const problem = (status: number, code: string) => ({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title: '', status, code }) })
  for (const answer of [{ json: { pending: false, markets: [] } }, problem(500, 'internal'), problem(404, 'not_found')]) {
    await page.unroute('**/markets')
    await page.route('**/markets', (route) => route.fulfill(answer))
    const read = page.waitForResponse('**/markets')
    await page.reload()
    await read
    await expect(situation(page)).toBeVisible()
    await expect(card).toHaveCount(0)
    await expect(page.getByText('ne sont peut-être plus à jour')).toHaveCount(0)
  }
})

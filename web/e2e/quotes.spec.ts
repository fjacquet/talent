// The automatic quotes on the screens: the choice of the listing and the source, always named. The server
// of these tests asks nothing outside, so what it would answer with quotes on is put in its place; the Go
// tests prove what it answers.
import type { Page } from '@playwright/test'
import { accessible, account, call, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', serviceWorkers: 'block' })

// Set to a folder to keep a picture of each screen on a phone, light and dark.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  await page.setViewportSize({ width: 390, height: 844 })
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
    await page.screenshot({ path: `${shots}/${screen}-${colorScheme}.png`, fullPage: screen !== 'quote-choice' })
  }
  await page.emulateMedia({ colorScheme: 'light' })
}

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString().slice(0, 10)
const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

test('quotes: the listing is chosen once, the source is named, another currency is not converted', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'CHF', '5000', 'invest')).id
  const holding = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, {
    id: holding, account_id: id, name: 'Société Exemple', symbol: 'SEXA', isin: 'CH0000000001', nature: 'security', currency: 'CHF',
  })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: '2026-02-02', kind: 'buy', quantity: '10', amount: { amount: '1000', currency: 'CHF' },
  })

  // What the server would add with quotes on, once the listing is chosen.
  const quoted: Record<string, object> = {
    'SEXA.SW': { price: '112.4', price_day: '2026-04-14', quoted: true, value: { amount: '1124.00', currency: 'CHF' }, unrealised: { amount: '124.00', currency: 'CHF' } },
    'SEXA.DE': { price: '119.2', price_day: '2026-04-14', quoted: true, price_currency: 'EUR', value: { amount: '1192.00', currency: 'EUR' } },
  }
  const added = <T extends { quote_symbol?: string }>(position: T) => {
    const out: Record<string, unknown> = { ...position, quotes_on: true, ...quoted[position.quote_symbol ?? ''] }
    if (out.price_currency) delete out.unrealised
    return out
  }
  await page.route(/\/api\/v1\/.*\/holdings\/[^/]+$/, async (route) => {
    if (route.request().method() !== 'GET') return route.fallback()
    const response = await route.fetch()
    await route.fulfill({ response, json: added(await response.json()) })
  })
  await page.route(/\/api\/v1\/.*\/portfolio$/, async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { positions: body.positions.map(added) } })
  })
  let searches = 0
  await page.route(/\/quote-search$/, (route) => {
    searches++
    return route.fulfill({
      json: {
        trade_price: '100',
        trade_day: '2026-02-02',
        candidates: [
          { symbol: 'SEXA.SW', name: 'Société Exemple SA', exchange: 'Swiss', currency: 'CHF', price: '112.4', day: '2026-04-14' },
          { symbol: 'SEXA.DE', name: 'Société Exemple SA', exchange: 'XETRA', currency: 'EUR', price: '119.2', day: '2026-04-14' },
        ],
      },
    })
  })

  await page.goto(`/holdings/${holding}`)
  await expect(title(page, 'Société Exemple')).toBeVisible()
  await expect(page.getByText('Cotation à choisir')).toBeVisible()
  await button(page, 'Choisir la cotation').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('Cours fournis par Yahoo Finance')).toBeVisible()
  await expect(dialog.getByText('Votre dernier mouvement')).toContainText(amount('100,00 CHF'))
  await expect(dialog.getByRole('button', { name: /SEXA\.SW/ })).toBeVisible()
  // The keyboard of a phone does not cover the listings found.
  await expect(dialog.getByLabel('Autre symbole')).not.toBeFocused()
  await check(page, 'quote-choice')

  await dialog.getByRole('button', { name: /SEXA\.SW/ }).click()
  await expect(page.locator('.hero-figure')).toContainText(/1.124,00\sCHF/)
  await expect(page.getByRole('link', { name: 'Cours fournis par Yahoo Finance' })).toBeVisible()
  await check(page, 'quoted-position')

  // The closes are read again 2 and 6 seconds after a choice: no search goes out again.
  await page.waitForTimeout(7000)
  expect(searches).toBe(1)
  await button(page, 'Changer').click()
  await dialog.getByRole('button', { name: /SEXA\.DE/ }).click()
  await expect(page.locator('.hero-figure')).toContainText(/1.192,00\sEUR/)
  await expect(page.getByText('aucun gain n’est calculé')).toBeVisible()
  await check(page, 'quoted-other-currency')
  expect(searches).toBe(2)

  await page.goto(`/accounts/${id}`)
  await expect(page.getByRole('link', { name: 'Cours fournis par Yahoo Finance' })).toBeVisible()
  // The list says why the position has no gain.
  await expect(page.getByText('Coût en CHF, cours en EUR : aucun gain n’est calculé.')).toBeVisible()
  // No picture here: the totals above come from the server of the test, which has no quote.
  await accessible(page, 'quoted-account')
})

test('the price of a crypto as a line, its movements on it, and the way to Yahoo Finance', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Crypto', 'CHF', '50000', 'invest')).id
  const holding = crypto.randomUUID()
  const path = `/spaces/${space}/holdings/${holding}`
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: id, name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF' })
  await page.goto(`/holdings/${holding}`)
  await expect(title(page, 'Bitcoin')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Évolution du cours' })).toHaveCount(0)

  const trade = (day: string, kind: string, quantity: string, chf: string) =>
    call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: holding, day, kind, quantity, amount: { amount: chf, currency: 'CHF' } })
  await trade(ago(400), 'buy', '0.1', '4000')
  await trade(ago(100), 'sell', '0.02', '1600')
  for (const [days, price] of [[300, '52000'], [200, '91000.5'], [60, '74000'], [1, '78000']] as const) {
    await call(page, 'PUT', `${path}/prices`, { day: ago(days), price })
  }
  await call(page, 'PATCH', path, { quote_symbol: 'BTC-CHF' })
  await page.reload()
  const curve = page.locator('.price-curve')
  // A year: the purchase is before it, and its price is the one known as the year begins.
  await expect(curve.getByRole('img')).toHaveAccessibleName(/^Cours en CHF .* au plus haut 91.000,50 CHF, au plus bas 40.000,00 CHF\.$/)
  // The price the year begins with is older, and its day is said.
  await expect(curve.getByRole('img')).toHaveAccessibleName(/de 40.000,00 CHF \(cours du [^)]+\) à 78.000,00 CHF/)
  await expect(curve.locator('.curve-change')).toContainText(/depuis le .* \(cours du .+\)/)
  await expect(curve.getByRole('img').locator('circle.mark')).toHaveCount(1)
  await expect(curve.getByText('Vente ou sortie')).toBeVisible()
  await expect(curve.getByText('Achat ou entrée')).toHaveCount(0)
  await curve.getByRole('radio', { name: 'Tout' }).check()
  await expect(curve.getByRole('img').locator('circle.mark')).toHaveCount(2)
  await expect(curve.getByRole('img')).toHaveAccessibleName(/au plus bas 40.000,00 CHF\.$/)
  const link = curve.getByRole('link', { name: 'Voir BTC-CHF sur Yahoo Finance' })
  await expect(link).toHaveAttribute('href', 'https://finance.yahoo.com/quote/BTC-CHF')
  await expect(link).toHaveAttribute('rel', 'noreferrer')
  await check(page, 'price-curve')
  await curve.getByRole('radio', { name: '1 mois' }).check()
  // The price known as the month begins is carried into it.
  await expect(curve.getByRole('img')).toHaveAccessibleName(/au plus haut 78.000,00 CHF, au plus bas 74.000,00 CHF\.$/)
  await expect(link).toBeVisible()
})

test('quotes: the listings of several positions are chosen in turn, and an announced split is said', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'CHF', '5000', 'invest')).id
  const holdings: string[] = []
  for (const name of ['Alpha', 'Beta', 'Gamma']) {
    const holding = crypto.randomUUID()
    holdings.push(holding)
    await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: id, name, symbol: name.toUpperCase(), nature: 'security', currency: 'CHF' })
    await call(page, 'POST', `/spaces/${space}/trades`, {
      id: crypto.randomUUID(), holding_id: holding, day: '2026-02-02', kind: 'buy', quantity: '10', amount: { amount: '1000', currency: 'CHF' },
    })
  }
  // What the server would add with quotes on: Alpha's listing has split since the purchase.
  let split: object | undefined = { day: '2026-03-05', numerator: '4', denominator: '1' }
  const added = (position: { id: string }) => ({ ...position, quotes_on: true, ...(position.id === holdings[0] && split ? { announced_split: split } : {}) })
  await page.route(/\/api\/v1\/.*\/holdings\/[^/]+$/, async (route) => {
    if (route.request().method() === 'PATCH' && route.request().postDataJSON().dismiss_split) {
      expect(route.request().postDataJSON()).toEqual({ dismiss_split: '2026-03-05' })
      split = undefined
      return route.fulfill({ json: {} })
    }
    if (route.request().method() !== 'GET') return route.fallback()
    const response = await route.fetch()
    await route.fulfill({ response, json: added(await response.json()) })
  })
  await page.route(/\/api\/v1\/.*\/portfolio$/, async (route) => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { positions: (await response.json()).positions.map(added) } })
  })
  // The search for Beta does not come back: leaving it cancels it, so that the server stops asking.
  let cancelled = 0
  page.on('requestfailed', (request) => {
    if (request.url().endsWith('/quote-search')) cancelled++
  })
  await page.route(/\/quote-search$/, (route) =>
    route.request().url().includes(holdings[1])
      ? undefined
      : route.fulfill({ json: { candidates: [{ symbol: 'SEXA.SW', name: 'Société Exemple SA', exchange: 'Swiss', currency: 'CHF', price: '112.4', day: '2026-04-14' }] } }),
  )

  await page.goto(`/accounts/${id}`)
  await expect(page.getByText('Yahoo Finance annonce une division 4 pour 1 le 5 mars')).toBeVisible()
  await expect(page.getByText('La valeur peut être fausse')).toBeVisible()
  await check(page, 'split-account')

  await button(page, 'Choisir les cours (3)').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading')).toContainText('Alpha')
  await dialog.getByRole('button', { name: /SEXA\.SW/ }).click()
  await expect(dialog.getByRole('heading')).toContainText('Beta')
  expect(cancelled).toBe(0)
  await button(page, 'Passer').click()
  await expect(dialog.getByRole('heading')).toContainText('Gamma')
  await expect.poll(() => cancelled).toBe(1)
  await button(page, 'Arrêter').click()
  await expect(dialog).toBeHidden()
  await expect(button(page, 'Choisir les cours (2)')).toBeVisible()

  await page.goto(`/holdings/${holdings[0]}`)
  await expect(title(page, 'Alpha')).toBeVisible()
  await check(page, 'split-position')
  await page.getByRole('link', { name: 'Saisir la division' }).click()
  await expect(page.getByLabel('Mouvement')).toHaveValue('split')
  await expect(page.locator('form select').first()).toHaveValue(holdings[0])
  await expect(page.getByLabel('Date')).toHaveValue('2026-03-05')
  await expect(page.getByLabel('Nouvelles unités')).toHaveValue('4')
  await expect(page.getByLabel('Pour anciennes unités')).toHaveValue('1')
  await page.goBack()

  // Entered on another day, with a movement between: the warning says both days and opens the movement.
  const entered = await call<{ trades: { id: string }[] }>(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holdings[0], day: '2026-03-09', kind: 'split', quantity: '4',
  })
  split = { day: '2026-03-05', numerator: '4', denominator: '1', entered_day: '2026-03-09', trade_id: entered.trades[0].id }
  await page.reload()
  await expect(page.getByText('La division est saisie au 9 mars, Yahoo Finance l’annonce le 5 mars')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Saisir la division' })).toHaveCount(0)
  await check(page, 'split-other-day')
  await page.getByRole('link', { name: 'Corriger la date' }).click()
  await expect(page.getByLabel('Mouvement')).toHaveValue('split')
  await expect(page.getByLabel('Date')).toHaveValue('2026-03-05')
  await page.goBack()
  await button(page, 'Ce n’est pas le cas').click()
  await expect(page.getByText('annonce une division')).toBeHidden()
})

// A security or a crypto added by its symbol. The server of these tests asks nothing outside, so what it
// would answer to a search is put in its place; the Go tests prove what it answers. The rest is the server's.
import type { Locator, Page } from '@playwright/test'
import { accessible, account, call, spaceId, start } from './app'
import { button, expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', serviceWorkers: 'block' })

// Set to a folder to keep a picture of each screen, on a phone and a computer, light and dark.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [device, width, height] of [['phone', 390, 844], ['desktop', 1280, 900]] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await page.screenshot({ path: `${shots}/${screen}-${device}-${colorScheme}.png` })
    }
  }
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ colorScheme: 'light' })
}

const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

const listings = [
  { symbol: 'BTC-CHF', name: 'Bitcoin', exchange: 'CCC', currency: 'CHF', price: '74210', day: '2026-12-27', nature: 'crypto' },
  { symbol: 'BTC-USD', name: 'Bitcoin', exchange: 'CCC', currency: 'USD', price: '92800', day: '2026-12-27', nature: 'crypto' },
  { symbol: 'BTC', name: 'Fonds Exemple', exchange: 'Arca', currency: 'USD', price: '30', day: '2026-12-24', nature: 'security' },
]

type Asked = { query: string; day?: string }

/** What the server says of every position with quotes on. */
const quotesOn = (page: Page) =>
  page.route(/\/portfolio$/, async (route) => {
    try {
      const response = await route.fetch()
      const body = await response.json()
      await route.fulfill({ response, json: { positions: body.positions.map((p: object) => ({ ...p, quotes_on: true })) } })
    } catch {
      // The page has moved on while the answer was on its way.
    }
  })

/** Answers the searches; `onDay` is what is added to a listing asked for a day. Returns what was asked. */
async function source(page: Page, onDay: object = { price: '40000' }, found = listings) {
  const asked: Asked[] = []
  await quotesOn(page)
  await page.route(/\/accounts\/[^/]+\/quote-search$/, (route) => {
    const body = route.request().postDataJSON() as Asked
    asked.push(body)
    if (!body.day) return route.fulfill({ json: { candidates: found } })
    const { price: _, day: __, ...listing } = found.find((c) => c.symbol === body.query)!
    const priced = 'price' in onDay ? { day: body.day } : {}
    return route.fulfill({ json: { candidates: [{ ...listing, ...priced, ...onDay }] } })
  })
  return asked
}

async function invest(page: Page, server: Server, opening = '2020-01-01') {
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  const id =
    opening === '2020-01-01'
      ? (await account(page, space, 'Courtage', 'CHF', '5000', 'invest')).id
      : (await call(page, 'POST', `/spaces/${space}/accounts`, { name: 'Courtage', type: 'invest', currency: 'CHF', opening_balance: { amount: '5000', currency: 'CHF' }, opening_date: opening })).id
  await page.goto(`/accounts/${id}`)
  await expect(title(page, 'Courtage')).toBeVisible()
  return { space, id }
}

type Listed = { id: string; name: string; symbol: string; isin?: string; nature: string; currency: string; quote_symbol?: string; quantity: string }
const positions = async (page: Page, space: string, id: string) =>
  (await call<{ positions: Listed[] }>(page, 'GET', `/spaces/${space}/accounts/${id}/portfolio`)).positions
const trades = async (page: Page, space: string, holding: string) =>
  (await call<{ trades: { kind: string; quantity: string }[] }>(page, 'GET', `/spaces/${space}/holdings/${holding}`)).trades

async function search(page: Page, text: string) {
  await button(page, 'Nouveau titre').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Symbole ou ISIN').fill(text)
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  return dialog
}

/** Fills the date and leaves the field, which asks the price of that day. */
async function since(dialog: Locator, day: string) {
  await dialog.getByLabel('Depuis le').fill(day)
  await dialog.getByLabel('Depuis le').blur()
}

test('add by symbol: the listing is chosen, the cost of the day taken, the money of the account left alone', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server)
  const asked = await source(page)

  const dialog = await search(page, 'btc')
  await expect(dialog.getByRole('radio')).toHaveCount(3)
  // Nothing is chosen for the person.
  await expect(dialog.getByRole('radio', { checked: true })).toHaveCount(0)
  await expect(dialog.getByLabel('Quantité')).toHaveCount(0)
  await expect(dialog.getByRole('radio', { name: /BTC-CHF/ })).toHaveAccessibleName(/Bitcoin.*Crypto.*CCC.*CHF/)
  await expect(dialog.getByRole('radio', { name: /Fonds Exemple/ })).toHaveAccessibleName(/Titre.*Arca/)
  await expect(dialog.getByText('Pas la bonne ? Donnez l’ISIN ou le symbole complet, par exemple NESN.SW.')).toBeVisible()
  await expect(dialog.getByText('Cours fournis par Yahoo Finance')).toBeVisible()
  expect(asked).toEqual([{ query: 'BTC' }])
  await check(page, 'add-listings')

  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await expect(dialog.getByText('L’argent du compte ne bouge pas.')).toBeVisible()
  await dialog.getByLabel('Quantité').fill('0,08')
  await since(dialog, '2026-06-15')
  await dialog.getByRole('button', { name: /au cours de ce jour/i }).click()
  await expect(dialog.getByLabel('Coût total (CHF)')).toHaveValue('3200,00')
  expect(asked[1]).toEqual({ query: 'BTC-CHF', day: '2026-06-15' })
  await check(page, 'add-filled')

  // The listing may be changed: the cost is then in its currency, and its price is asked.
  await dialog.getByRole('radio', { name: /BTC-USD/ }).check()
  // A figure typed in one currency is not kept for another.
  await expect(dialog.getByLabel('Coût total (USD)')).toHaveValue('')
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await dialog.getByRole('button', { name: /au cours de ce jour/i }).click()
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()

  const [held] = await positions(page, space, id)
  expect(held).toMatchObject({ name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF', quote_symbol: 'BTC-CHF', quantity: '0.08' })
  expect(await trades(page, space, held.id)).toMatchObject([{ kind: 'in' }])
  await expect(page.getByRole('link', { name: /Bitcoin/ })).toContainText('0,08 BTC')
  await expect(page.locator('.hero-figure')).toContainText(amount('5 000,00 CHF'))
  expect((await call<{ operations: unknown[] }>(page, 'GET', `/spaces/${space}/operations?account_id=${id}`)).operations).toEqual([])
  await page.getByRole('link', { name: /Bitcoin/ }).click()
  await expect(page.locator('.facts')).toContainText(amount('3 200,00 CHF'))

  // The same listing again: it adds to the position that is there.
  await page.goto(`/accounts/${id}`)
  await search(page, 'BTC')
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await expect(dialog.getByText('S’ajoute à Bitcoin, déjà dans ce compte.')).toBeVisible()
  await dialog.getByLabel('Quantité').fill('0,02')
  // The last close before the day, with its day.
  await since(dialog, '2026-06-20')
  await dialog.getByLabel('Coût total (CHF)').fill('900')
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()
  const after = await positions(page, space, id)
  expect(after).toHaveLength(1)
  expect(after[0].quantity).toBe('0.1')
})

test('add by symbol: a lost answer is pressed again, and no quantity makes no movement', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server)
  await source(page, { price: '40000', day: '2026-06-12' })
  // The server does each of the three writes, and its answer is lost once.
  const lose = async (method: string, url: RegExp) => {
    let lost = false
    await page.route(url, async (route) => {
      if (lost || route.request().method() !== method) return route.fallback()
      lost = true
      await route.fetch()
      return route.abort()
    })
  }
  await lose('POST', /\/api\/v1\/spaces\/[^/]+\/holdings$/)
  await lose('POST', /\/api\/v1\/spaces\/[^/]+\/trades$/)
  await lose('PATCH', /\/api\/v1\/spaces\/[^/]+\/holdings\/[^/]+$/)

  const dialog = await search(page, 'BTC')
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await dialog.getByLabel('Quantité').fill('0,08')
  await since(dialog, '2026-06-15')
  await dialog.getByRole('button', { name: /au cours du 12\.06\.2026/i }).click()
  const pressAndLose = async (path: RegExp, method: string) => {
    const failed = page.waitForEvent('requestfailed', (r) => r.method() === method && path.test(r.url()))
    await button(page, 'Enregistrer').click()
    await failed
    await expect(dialog.getByRole('alert')).toBeVisible()
  }
  await pressAndLose(/\/holdings$/, 'POST')
  await expect(dialog.getByText('S’ajoute à')).toHaveCount(0)
  await pressAndLose(/\/trades$/, 'POST')
  await pressAndLose(/\/holdings\/[^/]+$/, 'PATCH')
  // Changed after the movement was written: that movement is corrected, no second one.
  await dialog.getByLabel('Quantité').fill('0,09')
  await dialog.getByRole('button', { name: /au cours du 12\.06\.2026/i }).click()
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()
  const list = await positions(page, space, id)
  expect(list).toHaveLength(1)
  expect(list[0]).toMatchObject({ quote_symbol: 'BTC-CHF', quantity: '0.09' })
  expect(await trades(page, space, list[0].id)).toHaveLength(1)

  await search(page, 'BTC')
  await dialog.getByRole('radio', { name: /Fonds Exemple/ }).check()
  // Nothing is written for a quantity that the server would refuse.
  await dialog.getByLabel('Quantité').fill('0')
  await since(dialog, '2026-06-15')
  await dialog.getByLabel('Coût total (USD)').fill('1')
  await button(page, 'Enregistrer').click()
  await expect(dialog.getByText('Laissez vide ou donnez plus que zéro.')).toBeVisible()
  expect(await positions(page, space, id)).toHaveLength(1)
  await dialog.getByLabel('Quantité').fill('')
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()
  const fund = (await positions(page, space, id)).find((p) => p.name === 'Fonds Exemple')!
  expect(fund).toMatchObject({ symbol: 'BTC', nature: 'security', currency: 'USD', quote_symbol: 'BTC', quantity: '0' })
  expect(await trades(page, space, fund.id)).toEqual([])
})

test('add by symbol: a split, a date before the account, the keyboard alone', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server, '2026-01-01')
  await source(page, { split: true })
  let writes = 0
  page.on('request', (r) => {
    if (r.method() !== 'GET' && /\/(holdings|trades)(\/[^/]+)?$/.test(r.url())) writes++
  })

  await button(page, 'Nouveau titre').focus()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  const tabTo = async (target: Locator) => {
    for (let n = 0; n < 8 && !(await target.evaluate((e) => e === document.activeElement)); n++) await page.keyboard.press('Tab')
    await expect(target).toBeFocused()
  }
  await expect(dialog.getByLabel('Symbole ou ISIN')).toBeFocused()
  await page.keyboard.type('BTC')
  await page.keyboard.press('Enter')
  await expect(dialog.getByRole('radio')).toHaveCount(3)
  await tabTo(dialog.getByRole('radio', { name: /BTC-CHF/ }))
  await page.keyboard.press('Space')
  await tabTo(dialog.getByLabel('Quantité'))
  await page.keyboard.type('2')
  await tabTo(dialog.getByLabel('Depuis le'))
  // The browser of the tests writes a date month first.
  await page.keyboard.type('12312025')
  await expect(dialog.getByLabel('Depuis le')).toHaveValue('2025-12-31')
  await tabTo(dialog.getByLabel('Coût total (CHF)'))
  await expect(dialog.getByText('Une division a eu lieu depuis : donnez la quantité de ce jour-là.')).toBeVisible()
  await expect(dialog.getByRole('button', { name: /au cours/i })).toHaveCount(0)
  await page.keyboard.type('100')
  await expect(dialog.getByText('Le compte commence le 1 janvier 2026. Changez sa date de départ ou celle-ci.')).toBeVisible()
  await check(page, 'add-holding')
  await dialog.getByLabel('Coût total (CHF)').press('Enter')
  await expect(dialog).toBeVisible()
  expect(writes).toBe(0)
  expect(await positions(page, space, id)).toEqual([])
  await dialog.getByRole('link', { name: 'Réglages du compte' }).click()
  await expect(page).toHaveURL(`${server.origin}/accounts/${id}/edit`)
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('add by symbol: nothing found, no quotes, a source that refuses: the form by hand, with what was typed', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server)

  // The server of the test has no quotes: an account without a position learns it from the search.
  let dialog = await search(page, 'sexa')
  await expect(dialog.getByText('Les cours automatiques sont éteints. Saisissez le titre à la main.')).toBeVisible()
  await expect(dialog.getByLabel('Symbole', { exact: true })).toHaveValue('SEXA')
  await check(page, 'add-by-hand')
  // Key by key: the focus must stay where the person types.
  await dialog.getByLabel('Nom', { exact: true }).pressSequentially('Société Exemple')
  await expect(dialog.getByLabel('Nom', { exact: true })).toHaveValue('Société Exemple')
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()
  expect(await positions(page, space, id)).toMatchObject([{ symbol: 'SEXA', currency: 'CHF' }])

  // With a position, the account says that quotes are off: the form by hand at once.
  await page.reload()
  await button(page, 'Nouveau titre').click()
  dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Nom', { exact: true })).toBeVisible()
  await expect(dialog.getByLabel('Symbole ou ISIN')).toHaveCount(0)
  await button(page, 'Annuler').click()

  await quotesOn(page)
  await page.route(/\/accounts\/[^/]+\/quote-search$/, (route) =>
    route.request().postDataJSON().query === 'NONE'
      ? route.fulfill({ status: 409, contentType: 'application/problem+json', json: { code: 'quotes_refused' } })
      : route.fulfill({ json: { candidates: [] } }),
  )
  await page.reload()
  await search(page, 'ch 000000000 1')
  await expect(dialog.getByText('Aucune cotation trouvée. Saisissez le titre à la main.')).toBeVisible()
  await expect(dialog.getByLabel('ISIN')).toHaveValue('CH0000000001')
  await expect(dialog.getByLabel('Symbole', { exact: true })).toHaveValue('')
  await button(page, 'Annuler').click()
  await search(page, 'none')
  await expect(dialog.getByText('Yahoo Finance refuse les demandes')).toBeVisible()
  await expect(dialog.getByLabel('Symbole', { exact: true })).toHaveValue('NONE')
  await button(page, 'Annuler').click()

  // A search that is long is said, and closing the dialog cancels it.
  let cancelled = 0
  page.on('requestfailed', (request) => {
    if (request.url().endsWith('/quote-search')) cancelled++
  })
  await page.route(/\/accounts\/[^/]+\/quote-search$/, () => undefined)
  await search(page, 'SLOW')
  await expect(dialog.getByText('Recherche chez Yahoo Finance…')).toBeVisible()
  // Searched again meanwhile: the first is cancelled, the second is still said to go on.
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  await expect.poll(() => cancelled).toBe(1)
  await page.waitForTimeout(500)
  await expect(dialog.getByText('Recherche chez Yahoo Finance…')).toBeVisible()
  await button(page, 'Annuler').click()
  await expect.poll(() => cancelled).toBe(2)
})

test('add by symbol: by hand at any time, a value taken is of its day, a holding in another currency', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server)
  await source(page)
  await call(page, 'POST', `/spaces/${space}/holdings`, {
    id: crypto.randomUUID(), account_id: id, name: 'Société Exemple', symbol: 'SEXA', isin: 'CH0000000001', nature: 'security', currency: 'CHF',
  })
  await page.reload()

  // Listings are found and none is right.
  let dialog = await search(page, 'btc')
  await expect(dialog.getByRole('radio')).toHaveCount(3)
  // A figure typed for a listing does not follow into the next search, in another currency.
  await dialog.getByRole('radio', { name: /BTC-USD/ }).check()
  await dialog.getByLabel('Coût total (USD)').fill('100')
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await expect(dialog.getByLabel('Coût total (CHF)')).toHaveValue('')
  await button(page, 'Saisir à la main').click()
  await expect(dialog.getByLabel('Symbole', { exact: true })).toHaveValue('BTC')
  await expect(dialog.getByLabel('Nom', { exact: true })).toBeFocused()
  await button(page, 'Annuler').click()

  dialog = await search(page, 'ch0000000001')
  // In the holding's currency, whatever the listing: a figure typed stays.
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await expect(dialog.getByText('S’ajoute à Société Exemple, déjà dans ce compte.')).toBeVisible()
  await dialog.getByLabel('Quantité').fill('1')
  await since(dialog, '2026-06-15')
  const cost = dialog.getByLabel('Coût total (CHF)')
  const take = dialog.getByRole('button', { name: /au cours de ce jour/i })
  await take.click()
  await expect(cost).toHaveValue('40000,00')
  // Taken for that day and that quantity: it does not stay for others.
  await since(dialog, '2026-06-16')
  await expect(cost).toHaveValue('')
  await take.click()
  await dialog.getByLabel('Quantité').fill('2')
  await expect(cost).toHaveValue('')
  await take.click()
  await dialog.getByRole('radio', { name: /Fonds Exemple/ }).check()
  await expect(cost).toHaveValue('')
  await cost.fill('100')
  await since(dialog, '2026-06-15')
  await expect(cost).toHaveValue('100')
  await button(page, 'Enregistrer').click()
  await expect(dialog).toBeHidden()
  const [held, ...others] = await positions(page, space, id)
  expect(others).toEqual([])
  expect(held.quantity).toBe('2')
  // A listing in another currency is not given to it unsaid.
  expect(held.quote_symbol).toBeUndefined()
})

test('add by symbol: a movement that another has changed since is not written over', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  const { space, id } = await invest(page, server)
  await source(page)
  let lost = false
  await page.route(/\/api\/v1\/spaces\/[^/]+\/trades$/, async (route) => {
    if (lost) return route.fallback()
    lost = true
    await route.fetch()
    return route.abort()
  })

  const dialog = await search(page, 'BTC')
  await dialog.getByRole('radio', { name: /BTC-CHF/ }).check()
  await dialog.getByLabel('Quantité').fill('1')
  await since(dialog, '2026-06-15')
  await dialog.getByLabel('Coût total (CHF)').fill('100')
  await button(page, 'Enregistrer').click()
  await expect(dialog.getByRole('alert')).toBeVisible()

  const [held] = await positions(page, space, id)
  const [written] = (await call<{ trades: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/holdings/${held.id}`)).trades
  await call(page, 'PUT', `/spaces/${space}/trades/${written.id}`, {
    id: written.id, holding_id: held.id, day: '2026-06-15', kind: 'in', quantity: '5', amount: { amount: '100', currency: 'CHF' }, version: written.version,
  })

  await dialog.getByLabel('Quantité').fill('2')
  const answered = page.waitForResponse((r) => r.request().method() === 'GET' && r.url().endsWith(`/holdings/${held.id}`))
  await button(page, 'Enregistrer').click()
  await answered
  await expect(dialog.getByRole('alert')).toBeVisible()
  expect(await trades(page, space, held.id)).toMatchObject([{ quantity: '5' }])
})

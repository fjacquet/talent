// « + » on an account of securities or crypto: the movements of securities, then money as ever. The server
// of these tests asks nothing outside, so what it would answer to a search is put in its place.
import type { Page } from '@playwright/test'
import { accessible, account, call, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', serviceWorkers: 'block', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  await page.setViewportSize({ width: 390, height: 844 })
  if (shots) await page.screenshot({ path: `${shots}/${screen}.png`, fullPage: true })
}

const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

async function source(page: Page) {
  const listing = { symbol: 'BTC-CHF', name: 'Bitcoin', exchange: 'CCC', currency: 'CHF', nature: 'crypto' }
  await page.route(/\/accounts\/[^/]+\/quote-search$/, (route) => route.fulfill({ json: { candidates: [listing] } }))
  // What the server says of every position with quotes on: the adding by symbol stays open to the second.
  await page.route(/\/portfolio$/, async (route) => {
    try {
      const response = await route.fetch()
      const body = await response.json()
      await route.fulfill({ response, json: { ...body, positions: body.positions.map((p: object) => ({ ...p, quotes_on: true })) } })
    } catch {
      // The page has moved on while the answer was on its way.
    }
  })
}

const opened = async (page: Page, space: string, id: string) =>
  (await call<{ accounts: { id: string; opening_date?: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts.find((a) => a.id === id)!.opening_date

const books = (page: Page, space: string) =>
  Promise.all([
    call<{ accounts: { name: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`),
    call<{ positions: { name: string; quantity: string }[] }>(page, 'GET', `/spaces/${space}/portfolio`),
  ]).then(([a, p]) => ({
    balance: a.accounts.find((x) => x.name === 'Cryptos')!.balance.amount,
    held: p.positions.map((x) => `${x.name} ${x.quantity}`),
  }))

test('« + » on a crypto account: a purchase of what is not held yet, a sale, and money as ever', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  await source(page)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  const id = (await account(page, space, 'Cryptos', 'CHF', '5000', 'invest')).id
  const plus = page.getByRole('link', { name: 'Nouvelle opération' })
  const titles = page.getByRole('radio', { name: 'Titres' })
  const money = page.getByRole('radio', { name: 'Argent' })
  const chosen = page.getByLabel('Compte')

  // From the account: it is chosen, securities first, and with nothing held the adding opens at once.
  await page.goto(`/accounts/${id}`)
  await expect(title(page, 'Cryptos')).toBeVisible()
  await plus.click()
  await expect(titles).toBeChecked()
  await expect(chosen).toHaveValue(id)
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Symbole ou ISIN').fill('btc')
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  await dialog.getByText('BTC-CHF').click()
  await expect(dialog.getByRole('radio', { name: 'Je l’achète avec ce compte' })).toBeChecked()
  await dialog.getByLabel('Quantité').fill('0,5')
  await dialog.getByLabel('Depuis le').fill(new Date().toLocaleDateString('sv'))
  await dialog.getByLabel('Montant hors frais (CHF)').fill('2000')
  await dialog.getByLabel('Frais (CHF)', { exact: true }).fill('10')
  await check(page, 'plus-buy')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  // Back where one came from.
  await expect(title(page, 'Cryptos')).toBeVisible()
  await expect(page.locator('.hero-figure')).toContainText(amount('2 990,00 CHF'))
  await expect.poll(() => books(page, space)).toEqual({ balance: '2990.00', held: ['Bitcoin 0.5'] })

  // A sale, of what is now held. What was typed stays when going to money and back.
  await plus.click()
  await expect(titles).toBeChecked()
  await check(page, 'plus-crypto')
  await page.getByLabel('Mouvement').selectOption({ label: 'Vente' })
  await page.getByLabel('Quantité').fill('0,2')
  await page.getByLabel('Produit avant frais (CHF)').fill('900')
  await money.check()
  await expect(page.locator('#amount')).toHaveValue('900')
  await check(page, 'plus-money')
  await titles.check()
  await page.getByLabel('Mouvement').selectOption({ label: 'Vente' })
  await expect(page.getByLabel('Produit avant frais (CHF)')).toHaveValue('900')
  await page.getByLabel('Quantité').fill('0,2')
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Cryptos')).toBeVisible()
  await expect.poll(() => books(page, space)).toEqual({ balance: '3890.00', held: ['Bitcoin 0.3'] })

  // Another account brings the form of today back, with the amount and the day; and again.
  await plus.click()
  await money.check()
  await page.locator('#amount').fill('12,5')
  await chosen.selectOption({ label: 'Courant (CHF)' })
  await expect(titles).toHaveCount(0)
  await expect(page.locator('#amount')).toHaveValue('12,5')
  await chosen.selectOption({ label: 'Cryptos (CHF)' })
  await expect(titles).toBeChecked()
  await expect(page.getByLabel(/Montant hors frais/)).toHaveValue('12,5')

  // On the page of a security, « + » comes with it; « Nouveau » asks from there, held already the second choice.
  await page.getByRole('link', { name: 'Annuler' }).or(button(page, 'Annuler')).first().click()
  await page.locator('.position').filter({ hasText: 'Bitcoin' }).click()
  await expect(title(page, 'Bitcoin')).toBeVisible()
  await plus.click()
  await expect(page.getByRole('combobox', { name: 'Titre', exact: true })).toContainText('Bitcoin')
  await page.getByRole('combobox', { name: 'Titre', exact: true }).selectOption({ label: 'Nouveau titre ou crypto…' })
  await expect(page.getByRole('dialog')).toBeVisible()
})

test('« + » on a crypto account, in English', async ({ server, page, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Cryptos', 'CHF', '5000', 'invest')).id
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name: 'Sample Coin', symbol: 'SC', nature: 'crypto', currency: 'CHF' })
  await page.evaluate(() => localStorage.setItem('talent.language', 'en'))
  await page.goto(`/operations/new?account=${id}`)
  await expect(page.getByRole('radio', { name: 'Securities' })).toBeChecked()
  await expect(page.getByRole('radio', { name: 'Money' })).toBeVisible()
  await check(page, 'plus-english')
})

test('an account opened today takes a crypto bought last year: one press moves its start', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  await source(page)
  const space = await spaceId(page)
  const now = new Date().toLocaleDateString('sv')
  const lastYear = `${Number(now.slice(0, 4)) - 1}-03-12`
  const money = { amount: '5000', currency: 'CHF' }
  const open = (name: string) => call(page, 'POST', `/spaces/${space}/accounts`, { name, type: 'invest', currency: 'CHF', opening_balance: money, opening_date: now })
  const id = (await open('Cryptos')).id
  const other = (await open('Autres')).id
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: other, name: 'Jeton', symbol: 'JET', nature: 'crypto', currency: 'CHF' })
  const moveIt = button(page, `Faire commencer le compte le 12 mars ${lastYear.slice(0, 4)}`)

  // From « + », adding by symbol: what is typed stays.
  await page.goto(`/operations/new?account=${id}`)
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Symbole ou ISIN').fill('btc')
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  await dialog.getByText('BTC-CHF').click()
  await dialog.getByLabel('Quantité').fill('0,5')
  await dialog.getByLabel('Depuis le').fill(lastYear)
  await dialog.getByLabel('Montant hors frais (CHF)').fill('2000')
  await check(page, 'plus-earlier')
  await moveIt.scrollIntoViewIfNeeded()
  if (shots) await page.screenshot({ path: `${shots}/plus-earlier.png` })
  await moveIt.click()
  await expect(dialog).toContainText(amount('Le compte commencera le 12 mars ' + lastYear.slice(0, 4) + ', avec 7 000,00 CHF.'))
  // Only marked: nothing is written before the save.
  expect(await opened(page, space, id)).toBe(now)
  await expect(dialog.getByLabel('Solde ce jour-là')).toHaveValue('7000,00')
  await expect(dialog).toContainText(amount('Pour que le solde d’aujourd’hui reste 5 000,00 CHF.'))
  await expect(dialog.getByLabel('Montant hors frais (CHF)')).toHaveValue('2000')
  await expect(dialog.getByLabel('Depuis le')).toHaveValue(lastYear)
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => books(page, space)).toEqual({ balance: '5000.00', held: ['Bitcoin 0.5'] })

  // Nothing is gained by it: the same total today as a month ago, and along the curve since the purchase.
  const situation = await call<{ currencies: { change?: { amount: string }; added_accounts: number }[] }>(page, 'GET', `/spaces/${space}/reports/situation`)
  expect(situation.currencies.map((c) => c.change?.amount)).toEqual(['0.00'])
  const curve = await call<{ currencies: { points: { balance?: { amount: string } }[] }[] }>(page, 'GET', `/spaces/${space}/reports/net-worth?step=month&from=${lastYear}&account=${id}`)
  expect(new Set(curve.currencies[0].points.map((p) => p.balance?.amount))).toEqual(new Set(['7000.00']))

  // From the page of the account: the form of a movement says it too.
  await page.goto(`/accounts/${other}/trade`)
  await page.getByLabel('Quantité').fill('1')
  await page.getByLabel('Montant hors frais (CHF)').fill('100')
  await page.getByLabel('Date').fill(lastYear)
  await moveIt.click()
  // The figure follows the amount until one is typed.
  await expect(page.getByLabel('Solde ce jour-là')).toHaveValue('5100,00')
  await page.getByLabel('Montant hors frais (CHF)').fill('150')
  await expect(page.getByLabel('Solde ce jour-là')).toHaveValue('5150,00')
  await button(page, 'Revenir en arrière').click()
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Jeton')).toHaveCount(0)
  expect(await opened(page, space, other)).toBe(now)
  await moveIt.click()
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Jeton')).toBeVisible()

})

test('a purchase dated before an empty account begins leaves it empty today, and loses nothing', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await source(page)
  const space = await spaceId(page)
  const now = new Date().toLocaleDateString('sv')
  const lastYear = `${Number(now.slice(0, 4)) - 1}-03-12`
  const opening_balance = { amount: '0', currency: 'CHF' }
  const id = (await call(page, 'POST', `/spaces/${space}/accounts`, { name: 'Cryptos', type: 'invest', currency: 'CHF', opening_balance, opening_date: now })).id
  await page.goto(`/operations/new?account=${id}`)
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Symbole ou ISIN').fill('btc')
  await dialog.getByLabel('Symbole ou ISIN').press('Enter')
  await dialog.getByText('BTC-CHF').click()
  await dialog.getByLabel('Quantité').fill('0,01')
  await dialog.getByLabel('Depuis le').fill(lastYear)
  await dialog.getByLabel('Montant hors frais (CHF)').fill('740')
  await button(page, `Faire commencer le compte le 12 mars ${lastYear.slice(0, 4)}`).click()
  await expect(dialog.getByLabel('Solde ce jour-là')).toHaveValue('740,00')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => books(page, space)).toEqual({ balance: '0.00', held: ['Bitcoin 0.01'] })
  const situation = await call<{ currencies: { change?: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/reports/situation`)
  expect(situation.currencies.map((c) => c.change?.amount)).toEqual(['0.00'])
})

test('a validated statement keeps the opening balance, and says what today becomes', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const now = new Date().toLocaleDateString('sv')
  const lastYear = `${Number(now.slice(0, 4)) - 1}-03-12`
  const hundred = { amount: '100', currency: 'CHF' }
  // Validated before it became an account of securities, which have no new statement.
  const id = (await call(page, 'POST', `/spaces/${space}/accounts`, { name: 'Cryptos', type: 'current', currency: 'CHF', opening_balance: hundred, opening_date: now })).id
  const statement = await call(page, 'POST', `/spaces/${space}/accounts/${id}/statements`, { to_on: now, closing: hundred })
  await call(page, 'POST', `/spaces/${space}/statements/${statement.id}/close`)
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { type: 'invest' })
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name: 'Jeton', symbol: 'JET', nature: 'crypto', currency: 'CHF' })
  await page.goto(`/accounts/${id}/trade`)
  await page.getByLabel('Quantité').fill('1')
  await page.getByLabel('Montant hors frais (CHF)').fill('40')
  await page.getByLabel('Date').fill(lastYear)
  await expect(page.locator('main')).toContainText(amount('Le solde d’aujourd’hui deviendra 60,00 CHF.'))
  await button(page, `Faire commencer le compte le 12 mars ${lastYear.slice(0, 4)}`).click()
  await expect(page.getByLabel('Solde ce jour-là')).toHaveCount(0)
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Jeton')).toBeVisible()
  expect(await opened(page, space, id)).toBe(lastYear)
  const list = await call<{ accounts: { balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  expect(list.accounts[0].balance.amount).toBe('60.00')
})

test('a refused movement leaves the account as it was, and « Défaire » gives back day and balance', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const now = new Date().toLocaleDateString('sv')
  const lastYear = `${Number(now.slice(0, 4)) - 1}-03-12`
  const money = { amount: '5000', currency: 'CHF' }
  const id = (await call(page, 'POST', `/spaces/${space}/accounts`, { name: 'Cryptos', type: 'invest', currency: 'CHF', opening_balance: money, opening_date: now })).id
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name: 'Jeton', symbol: 'JET', nature: 'crypto', currency: 'CHF' })
  const state = async () => {
    const a = (await call<{ accounts: { opening_date: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts[0]
    return `${a.opening_date} ${a.balance.amount}`
  }
  const moveIt = button(page, `Faire commencer le compte le 12 mars ${lastYear.slice(0, 4)}`)
  await page.goto(`/accounts/${id}/trade`)
  await page.getByLabel('Mouvement').selectOption({ label: 'Vente' })
  await page.getByLabel('Quantité').fill('1')
  await page.getByLabel('Produit avant frais (CHF)').fill('200')
  await page.getByLabel('Date').fill(lastYear)
  await moveIt.click()
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('plus de vendu ou de sorti que détenu')).toBeVisible()
  expect(await state()).toBe(`${now} 5000.00`)

  await page.getByLabel('Mouvement').selectOption({ label: 'Achat' })
  await page.getByLabel('Montant hors frais (CHF)').fill('200')
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Jeton')).toBeVisible()
  expect(await state()).toBe(`${lastYear} 5000.00`)
  await button(page, 'Défaire').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect.poll(state).toBe(`${now} 5000.00`)
})

test('a movement typed survives a look at money and another account', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Cryptos', 'CHF', '5000', 'invest')).id
  await account(page, space, 'Courant', 'CHF', '100')
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name: 'Jeton', symbol: 'JET', nature: 'crypto', currency: 'CHF' })
  await page.goto(`/operations/new?account=${id}`)
  await page.getByLabel('Quantité').fill('3')
  await page.getByLabel('Frais (CHF)', { exact: true }).fill('2')
  await page.getByRole('radio', { name: 'Argent' }).check()
  await page.getByLabel('Compte').selectOption({ label: 'Courant (CHF)' })
  await page.getByLabel('Compte').selectOption({ label: 'Cryptos (CHF)' })
  await expect(page.getByLabel('Quantité')).toHaveValue('3')
  await expect(page.getByLabel('Frais (CHF)', { exact: true })).toHaveValue('2')
})

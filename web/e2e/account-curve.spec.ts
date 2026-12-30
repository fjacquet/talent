// The balance of an account and of a goal over time.
import type { Locator, Page } from '@playwright/test'
import { accessible, account, call, member, operation, share, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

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

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toLocaleDateString('sv')
const curves = (page: Page) => page.getByRole('img', { name: /Courbe du solde/ })

/** A phone keeps the curve of an account behind its title. */
async function openAccount(page: Page, id: string) {
  await page.goto(`/accounts/${id}`)
  await page.getByRole('heading', { name: 'Évolution du solde' }).click()
}

/** Presses key that many times on the slider of a card. */
async function press(page: Page, card: Locator, key: string, times = 1) {
  await card.getByRole('slider').focus()
  for (let i = 0; i < times; i++) await page.keyboard.press(key)
}

test('the curve of an account ends on its balance', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-300', 'CHF', { date: ago(250) })
  await operation(page, space, id, '2000', 'CHF', { date: ago(100), payee: 'Salaire' })
  // Out of the total, its page has its curve all the same.
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, { accounts: [{ account_id: id, in_total: false }] })
  await openAccount(page, id)
  const card = page.locator('.history-card')
  await expect(page.locator('.hero-figure')).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.now')).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.curve-change')).toContainText(/\+1.700,00\sCHF depuis le/)
  await expect(curves(page)).toBeVisible()
  await expect(card.locator('text.peak')).toHaveText([/^Au plus haut 2.700,00\sCHF$/, /^Au plus bas 700,00\sCHF$/])
  await card.getByText('Tableau des chiffres').click()
  await expect.poll(() => card.getByRole('table', { name: 'Solde en CHF' }).locator('tbody tr').count()).toBeGreaterThan(360)
  await card.getByText('Tableau des chiffres').click()
  // A hundred days back, the day of the salary: listed although the account is out of the total.
  await press(page, card, 'PageDown', 10)
  await expect(card.locator('.that-day .op')).toContainText('Salaire')
  await expect(card.locator('.that-day').getByRole('link', { name: 'Voir l’opération' })).toHaveAttribute('href', new RegExp(`account=${id}`))
  await shot(page, 'account')
  await press(page, card, 'Home')
  await expect(card.locator('.now')).toContainText(/1.000,00\sCHF/)
  await page.getByRole('radio', { name: 'Tout' }).check()
  await expect(card.locator('.span')).toContainText('2020')
  await expect(card.locator('.now')).toContainText(/2.700,00\sCHF/)
  await accessible(page, 'account with a curve')
})

test('an account of securities has a line per currency, money and values together', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Titres', 'CHF', '5000', 'invest')).id
  for (const [name, currency] of [['Alpha', 'CHF'], ['Beta', 'USD']] as const) {
    const holding = crypto.randomUUID()
    await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: id, name, symbol: name.toUpperCase(), nature: 'security', currency })
    await call(page, 'POST', `/spaces/${space}/trades`, {
      id: crypto.randomUUID(), holding_id: holding, day: ago(60), kind: 'in', quantity: '2', amount: { amount: '100', currency },
    })
    await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: ago(30), price: '70' })
    if (currency === 'CHF') {
      await call(page, 'POST', `/spaces/${space}/trades`, {
        id: crypto.randomUUID(), holding_id: holding, day: ago(5), kind: 'buy', quantity: '1', amount: { amount: '70', currency },
      })
    }
  }
  // Held before any price of it is known.
  const late = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: late, account_id: id, name: 'Gamma', symbol: 'GAMMA', nature: 'security', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: late, day: ago(50), kind: 'reward', quantity: '1' })
  await call(page, 'PUT', `/spaces/${space}/holdings/${late}/prices`, { day: ago(10), price: '10' })
  await openAccount(page, id)
  await expect(page.locator('.history-card')).toHaveCount(2)
  await expect(page.locator('.history-card').nth(0).locator('.now')).toContainText(/5.150,00\sCHF/)
  await expect(page.locator('.history-card').nth(1).locator('.now')).toContainText(/140,00\sUSD/)
  await expect(page.locator('.account-total')).toContainText(/5.150,00\sCHF/)
  await expect(page.locator('.account-total')).toContainText(/140,00\sUSD/)
  const [francs, dollars] = [page.locator('.history-card').nth(0), page.locator('.history-card').nth(1)]
  // The name is said of the day chosen, not of the last one.
  await expect(francs).not.toContainText('Sans cours')
  await page.getByRole('radio', { name: '1 mois' }).check()
  await expect(francs.getByRole('slider')).toHaveAttribute('max', '30')
  await press(page, francs, 'Home')
  await expect(francs.getByText('Sans cours, non compté : Gamma').first()).toBeVisible()
  // The day of the purchase: its money, in the currency of the account alone.
  await press(page, francs, 'End')
  await press(page, francs, 'ArrowLeft', 5)
  await expect(francs.locator('.that-day .op')).toHaveCount(1)
  await expect(francs.locator('.that-day').getByRole('link', { name: 'Voir l’opération' })).toHaveAttribute('href', /currency=CHF/)
  await press(page, dollars, 'ArrowLeft', 5)
  await expect(dollars.locator('.that-day')).toHaveCount(0)
  await shot(page, 'securities')
  await accessible(page, 'account of securities with curves')
})

test('a goal shows its target, to who still reads the account', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Épargne', 'CHF', '1200', 'savings')).id
  await operation(page, space, id, '300', 'CHF', { date: ago(40), payee: 'Versement' })
  const other = await member(page, server, browser)
  await share(page, space, id, other.id, 'read')
  const goal = await call(other.page, 'POST', `/spaces/${space}/goals`, {
    name: 'Vacances', account_id: id, target: { amount: '3000', currency: 'CHF' },
  })
  await other.page.goto(`/goals/${goal.id}`)
  const card = other.page.locator('.history-card')
  await expect(card.locator('.now')).toContainText(/1.500,00\sCHF/)
  await expect(card.locator('.curve-level')).toContainText(/Cible 3.000,00\sCHF/)
  await expect(card.locator('line.level')).toHaveCount(1)
  await press(other.page, card, 'PageDown', 4)
  await expect(card.locator('.that-day .op')).toContainText('Versement')
  await shot(other.page, 'goal')
  await accessible(other.page, 'goal with a curve')

  // The balance alone: no curve, on the account nor on the goal, and nothing is asked.
  await share(page, space, id, other.id, 'balance')
  const asked: string[] = []
  other.page.on('request', (r) => r.url().includes('/net-worth') && asked.push(r.url()))
  await other.page.goto(`/accounts/${id}`)
  await expect(other.page.locator('.hero-figure')).toContainText(/1.500,00\sCHF/)
  await expect(other.page.getByText('Évolution du solde')).toHaveCount(0)
  await other.page.goto(`/goals/${goal.id}`)
  // The goal is gone with the right to read: its page leads to the budgets.
  await expect(other.page).toHaveURL(/\/budgets$/)
  await expect(title(other.page, 'Budgets')).toBeVisible()
  await expect(other.page.getByText('Évolution du solde')).toHaveCount(0)
  await expect(other.page.getByRole('alert')).toHaveCount(0)
  expect(asked).toEqual([])
  await other.context.close()
})

test('without network the page of an account asks for no curve and says why', async ({ page, context, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await page.goto('/accounts')
  const link = page.locator(`a[href="/accounts/${id}"]`).first()
  await expect(link).toBeVisible()
  await context.setOffline(true)
  await page.evaluate(() => window.dispatchEvent(new Event('offline')))
  const asked: string[] = []
  page.on('request', (r) => r.url().includes('/net-worth') && asked.push(r.url()))
  await link.click()
  await expect(page.getByText('Cela demande le réseau.').first()).toBeVisible()
  await expect(curves(page)).toHaveCount(0)
  expect(asked).toEqual([])
})

test('an account closed long ago shows the year and the month before its closing', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Ancien', 'CHF', '40')).id
  await operation(page, space, id, '-40', 'CHF', { date: ago(800) })
  await call(page, 'POST', `/spaces/${space}/accounts/${id}/close`)
  server.sql(`UPDATE talent.account SET closed_at = '${ago(700)}T12:00:00Z' WHERE id = '${id}'`)
  await openAccount(page, id)
  const card = page.locator('.history-card')
  const said = (days: number) =>
    new Intl.DateTimeFormat('fr', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).format(new Date(ago(days)))
  await expect(card.locator('.span')).toContainText(said(701))
  await expect(card.locator('.now')).toContainText(/0,00\sCHF/)
  await expect(card.locator('text.peak').first()).toHaveText(/^Au plus haut 40,00\sCHF$/)
  expect(Number(await card.getByRole('slider').getAttribute('max'))).toBeGreaterThanOrEqual(365)
  await page.getByRole('radio', { name: '1 mois' }).check()
  await expect(card.getByRole('slider')).toHaveAttribute('max', '30')
  await expect(card.locator('.span')).toContainText(said(701))
})

test('what is dated tomorrow is listed with the last point, whose figure counts it', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-30', 'CHF', { date: ago(-1), payee: 'Avance' })
  const goal = await call(page, 'POST', `/spaces/${space}/goals`, { name: 'Vacances', account_id: id, target: { amount: '3000', currency: 'CHF' } })
  for (const path of [`/accounts/${id}`, `/goals/${goal.id}`, '/reports/net-worth']) {
    await page.goto(path)
    if (path === `/accounts/${id}`) await page.getByRole('heading', { name: 'Évolution du solde' }).click()
    const card = page.locator('.history-card')
    await expect(card.locator('.now')).toContainText(/970,00\sCHF/)
    const list = card.locator('.that-day')
    await expect(list).toContainText('Ce jour-là')
    await expect(list.locator('.op')).toContainText('Avance')
    // Under its own day, which is not the one chosen.
    await expect(list.getByRole('heading', { level: path === '/reports/net-worth' ? 3 : 4 })).toBeVisible()
    await expect(list.getByRole('link', { name: 'Voir l’opération' })).toHaveAttribute('href', new RegExp(`to=${ago(-1)}`))
  }
})

test('a key pressed while the figures of another period are shown chooses nothing', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await openAccount(page, id)
  const card = page.locator('.history-card')
  const chosen = card.locator('.curve-day')
  const last = (await chosen.textContent())!
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route(/net-worth/, async (route) => {
    await held
    await route.continue()
  })
  await page.getByRole('radio', { name: '1 mois' }).check()
  await press(page, card, 'Home')
  await expect(chosen).toHaveText(last)
  answer()
  await expect(card.getByRole('slider')).toHaveAttribute('max', '30')
  await press(page, card, 'Home')
  await expect(chosen).not.toHaveText(last)
})

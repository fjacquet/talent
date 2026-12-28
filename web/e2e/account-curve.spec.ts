// The balance of an account and of a goal over time.
import type { Page } from '@playwright/test'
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

test('the curve of an account ends on its balance', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-300', 'CHF', { date: ago(250) })
  await operation(page, space, id, '2000', 'CHF', { date: ago(100) })
  // Out of the total, its page has its curve all the same.
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, { accounts: [{ account_id: id, in_total: false }] })
  await page.goto(`/accounts/${id}`)
  const card = page.locator('.history-card')
  await expect(page.locator('.hero-figure')).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.now')).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.curve-change')).toContainText(/\+1.700,00\sCHF depuis le/)
  await expect(curves(page)).toBeVisible()
  await shot(page, 'account')
  await card.getByRole('slider').focus()
  await page.keyboard.press('Home')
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
  }
  await page.goto(`/accounts/${id}`)
  await expect(page.locator('.history-card')).toHaveCount(2)
  await expect(page.locator('.history-card').nth(0).locator('.now')).toContainText(/5.140,00\sCHF/)
  await expect(page.locator('.history-card').nth(1).locator('.now')).toContainText(/140,00\sUSD/)
  await expect(page.locator('.account-total')).toContainText(/5.140,00\sCHF/)
  await expect(page.locator('.account-total')).toContainText(/140,00\sUSD/)
  await shot(page, 'securities')
  await accessible(page, 'account of securities with curves')
})

test('a goal shows its target, to who still reads the account', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Épargne', 'CHF', '1200', 'savings')).id
  await operation(page, space, id, '300', 'CHF', { date: ago(40) })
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
  await expect(title(other.page, /Vacances|Objectif/)).toBeVisible()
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

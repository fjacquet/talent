// An account of securities: a holding, its movements entered by hand, the figures and their undo.
import type { Page } from '@playwright/test'
import { accessible, account, call, day, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

// Set to a folder to keep a picture of each screen, on a phone and a computer, light and dark.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  const size = page.viewportSize()!
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [device, width, height] of [['phone', 390, 844], ['desktop', 1280, 900]] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await page.screenshot({ path: `${shots}/${screen}-${device}-${colorScheme}.png`, fullPage: true })
    }
  }
  await page.setViewportSize(size)
  await page.emulateMedia({ colorScheme: 'light' })
}

const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

test('securities: a purchase in fractions, a taxed dividend, a price and the undo', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'USD', '5000', 'invest')).id
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/accounts/${id}`)
  await expect(title(page, 'Courtage')).toBeVisible()
  await check(page, 'account-empty')

  await button(page, 'Nouveau titre').click()
  // The server of the test has no quotes: the search leads to the form by hand, with what was typed.
  await page.getByLabel('Symbole ou ISIN').fill('sexa')
  await page.getByLabel('Symbole ou ISIN').press('Enter')
  await page.getByLabel('Nom', { exact: true }).fill('Société Exemple')
  await expect(page.getByLabel('Devise')).toHaveValue('USD')
  await check(page, 'new-holding')
  await button(page, 'Enregistrer').click()

  // Entered with the keyboard alone: the holding is chosen, the quantity has the focus, Enter saves.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.keyboard.type('2,5')
  await page.getByLabel('Montant hors frais (USD)').fill('250')
  await check(page, 'trade-buy')
  await page.keyboard.press('Enter')
  await expect(title(page, 'Société Exemple')).toBeVisible()
  await expect(page.locator('.facts')).toContainText(amount('100,00 USD'))
  await expect(page.locator('.hero-figure')).toContainText(amount('250,00 USD'))

  // The last price is proposed, and written only when taken.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Quantité').fill('0,5')
  await expect(page.getByLabel('Montant hors frais (USD)')).toHaveValue('')
  await button(page, 'Au dernier cours : 50,00 USD').click()
  await expect(page.getByLabel('Montant hors frais (USD)')).toHaveValue('50,00')
  await page.getByLabel('Montant hors frais (USD)').press('Enter')
  await expect(page.locator('.facts')).toContainText('3')

  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Mouvement').selectOption({ label: 'Dividende' })
  await page.getByLabel('Dividende brut (USD)').fill('12')
  await page.getByLabel('Impôt retenu (USD)').fill('1,80')
  await check(page, 'trade-dividend')
  await page.keyboard.press('Enter')
  await expect(page.locator('.facts')).toContainText('Impôt retenu')
  await expect(page.locator('.facts')).toContainText(amount('1,80 USD'))

  // More than held: refused, and said.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Mouvement').selectOption({ label: 'Vente' })
  await page.getByLabel('Quantité').fill('4')
  await page.getByLabel('Produit avant frais (USD)').fill('400')
  await page.keyboard.press('Enter')
  await expect(page.getByText('plus de vendu ou de sorti que détenu')).toBeVisible()
  await page.getByRole('link', { name: 'Annuler' }).click()

  await page.getByLabel('Cours (USD)').fill('120,5')
  await button(page, 'Enregistrer le cours').click()
  await expect(page.locator('.hero-figure')).toContainText(amount('361,50 USD'))
  await check(page, 'holding')

  await page.goto(`/accounts/${id}`)
  // 5000 - 250 - 50 + 10.20
  await expect(page.locator('.hero-figure')).toContainText(amount('4 710,20 USD'))
  await expect(page.locator('.positions-value')).toContainText(amount('361,50 USD'))
  await check(page, 'account')
  await page.goto('/accounts')
  await expect(page.locator('.totals')).toContainText(amount('5 071,70 USD'))
  await check(page, 'accounts')

  // The money of a movement leads back to it, and is not changed on its own.
  await page.goto('/operations')
  await page.getByRole('link', { name: /Dividende · Société Exemple/ }).click()
  await expect(page.getByRole('link', { name: 'Voir le mouvement' })).toBeVisible()
  await expect(button(page, 'Supprimer')).toHaveCount(0)
  await check(page, 'operation')
  await page.getByRole('link', { name: 'Voir le mouvement' }).click()
  await button(page, 'Supprimer').click()
  await expect(title(page, 'Société Exemple')).toBeVisible()
  await expect(page.locator('.facts')).not.toContainText('Impôt retenu')
  await button(page, 'Défaire').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect(page.locator('.facts')).toContainText('Impôt retenu')

  const list = await call<{ accounts: { id: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  expect(list.accounts.find((a) => a.id === id)!.balance.amount).toBe('4710.20')
})

test('securities: the head total, a dividend that is filed, a cost of zero and figures that are unknown', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'USD', '100', 'invest')).id
  const holding = async (name: string, symbol: string, currency: string) =>
    (await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name, symbol, nature: 'security', currency })).id
  const share = await holding('Société Exemple', 'SEXA', 'USD')
  const coin = await holding('Jeton Exemple', 'JEX', 'GBP')
  const money = (amount: string, currency = 'USD') => ({ amount, currency })
  const trade = async (holding_id: string, kind: string, more: object) =>
    (await call<{ trades: { id: string }[] }>(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id, day: day(), kind, ...more })).trades[0].id
  const free = await trade(share, 'in', { quantity: '2', amount: money('0') })
  await trade(share, 'dividend', { amount: money('10'), fee: money('1.5') })
  await trade(coin, 'in', { quantity: '1', amount: money('5', 'GBP') })
  await call(page, 'PUT', `/spaces/${space}/holdings/${share}/prices`, { day: day(), price: '50' })
  await page.setViewportSize({ width: 390, height: 844 })

  await page.goto(`/accounts/${id}`)
  // 100 + 8.50 of money and 100 of positions.
  await expect(page.locator('.account-total')).toContainText(amount('208,50 USD'))
  await expect(page.locator('.hero')).toContainText('Jeton Exemple')
  await check(page, 'account-total')

  await page.goto('/reports/net-worth')
  await expect(page.locator('.history-card').filter({ hasText: 'GBP' })).toContainText('Valeur inconnue')
  await check(page, 'reports-unknown')

  // The dividend is changed from its operation too, its two lines as they were.
  await page.goto('/operations')
  await page.getByRole('link', { name: /Dividende · Société Exemple/ }).click()
  await page.getByRole('link', { name: 'Modifier' }).click()
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Note').fill('Trimestre')
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('Trimestre')).toBeVisible()
  await expect(page.locator('.lines')).toContainText('Impôts')

  await page.goto(`/accounts/${id}/trade/${free}?holding=${share}`)
  await expect(page.getByLabel('Coût total (USD)')).toHaveValue('0,00')
  await page.getByLabel('Quantité').fill('1,200')
  await expect(page.getByText('Lu : 1,2.')).toBeVisible()

  await page.goto(`/accounts/${id}`)
  await button(page, 'Importer des cours').click()
  const lines = Array.from({ length: 60 }, () => `NONE;2026-01-05;1;USD`).join('\n')
  await page.getByLabel('Fichier de cours').setInputFiles({ name: 'p.csv', mimeType: 'text/csv', buffer: Buffer.from(`symbol;day;price;currency\n${lines}\n`) })
  await expect(page.getByText('et 10 autres')).toBeVisible()
})

test('securities: every account on one page, as rows on a phone and as a sorted table on a computer', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  const holding = async (account_id: string, name: string, symbol: string, currency: string) =>
    (await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id, name, symbol, nature: 'security', currency })).id
  const buy = async (holding_id: string, quantity: string, amount: string, currency: string) =>
    call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id, day: day(-1), kind: 'buy', quantity, amount: { amount, currency } })
  const broker = (await account(page, space, 'Courtage', 'CHF', '5000', 'invest')).id
  const savings = (await account(page, space, 'Placements', 'CHF', '5000', 'invest')).id
  const fund = await holding(broker, 'Fonds Exemple', 'FEX', 'CHF')
  await buy(fund, '10', '1000', 'CHF')
  await call(page, 'PUT', `/spaces/${space}/holdings/${fund}/prices`, { day: day(), price: '130' })
  await buy(await holding(savings, 'Société Exemple', 'SEXA', 'CHF'), '2', '400', 'CHF')
  await page.setViewportSize({ width: 390, height: 844 })

  await page.goto('/portfolio')
  await expect(title(page, 'Ma bourse')).toBeVisible()
  const rows = page.locator('.position')
  await expect(rows).toHaveCount(2)
  await expect(rows.first()).toContainText('Fonds Exemple')
  await expect(rows.first()).toContainText('Courtage')
  await expect(rows.last()).toContainText('Placements')
  // 1300 and 400 of value, 300 gained on a cost of 1400.
  // The value is said once, by the curve.
  await expect(page.locator('.history-card')).toContainText(amount('1 700,00 CHF'))
  await expect(page.locator('.market')).not.toContainText(amount('1 700,00 CHF'))
  await expect(page.locator('.market')).toContainText(amount('+300,00 CHF'))
  await expect(page.locator('.market')).toContainText(/\+21,4\s%/)
  await expect(page.getByText('Cours fournis par Yahoo Finance')).toHaveCount(0)
  await expect(page.getByRole('slider')).toHaveCount(1)
  // 1300 of 1700 and the rest; 300 gained and nothing.
  const shares = page.locator('.breakdown .card').first()
  await expect(shares.getByRole('listitem')).toHaveText([/Fonds Exemple.*76,5\s%/, /Société Exemple.*23,5\s%/])
  const gains = page.locator('.breakdown .card').last()
  await expect(gains.getByRole('listitem')).toHaveText([/Fonds Exemple.*\+300,00/, /Société Exemple.*0,00/])
  await expect(gains.locator('svg.bar')).toHaveCount(2)
  await page.getByRole('button', { name: 'Masquer les montants' }).click()
  await expect(gains.locator('svg.bar')).toHaveCount(0)
  await expect(shares).toContainText(/76,5\s%/)
  await page.getByRole('button', { name: 'Masquer les montants' }).click()
  await rows.first().click()
  await expect(title(page, 'Fonds Exemple')).toBeVisible()

  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/portfolio')
  const names = page.locator('.positions-table tbody th a')
  await expect(names).toHaveText(['Fonds Exemple', 'Société Exemple'])
  await expect(page.getByRole('columnheader', { name: 'Valeur' })).toHaveAttribute('aria-sort', 'descending')
  await page.getByRole('button', { name: 'Compte', exact: true }).press('Enter')
  await expect(page.getByRole('columnheader', { name: 'Compte' })).toHaveAttribute('aria-sort', 'ascending')
  await page.getByRole('button', { name: 'Compte', exact: true }).press('Enter')
  await expect(page.getByRole('columnheader', { name: 'Compte' })).toHaveAttribute('aria-sort', 'descending')
  await expect(names).toHaveText(['Société Exemple', 'Fonds Exemple'])
  await expect(page).toHaveURL(/sort=account&dir=desc/)
  await page.reload()
  await expect(names).toHaveText(['Société Exemple', 'Fonds Exemple'])
  await check(page, 'portfolio')

  // Without quotes the server offers nothing: said here as one with quotes would.
  const choose = page.getByRole('button', { name: 'Choisir les cours (2)' })
  await expect(choose).toHaveCount(0)
  await page.route('**/spaces/*/portfolio', async (route) => {
    const json = await (await route.fetch()).json()
    await route.fulfill({ json: { ...json, positions: json.positions.map((p: object) => ({ ...p, quotes_on: true })) } })
  })
  await page.reload()
  await choose.click()
  await expect(page.getByRole('dialog')).toContainText('Choisir la cotation')
})

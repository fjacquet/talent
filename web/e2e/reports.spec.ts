// Spending and received by category, payee and account, the operations behind a figure, net worth.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { expect, test, title, type Server } from './fixtures'
import { shiftMonth } from '../src/lib/dateInput'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

/** Amounts as read: any kind of space is a space, any apostrophe too. */
const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
const report = (page: Page, currency: string) => page.locator('.report').filter({ has: page.getByRole('heading', { name: currency, exact: true }) })
const line = (page: Page, name: string) => report(page, 'CHF').getByRole('link', { name: new RegExp(`^${name}`) })
const summary = (page: Page) => page.locator('.summary')
const refine = (page: Page) => page.locator('.report-refine summary').click()
// The radios are invisible over their label, as in the entry screen.
const choose = async (page: Page, name: string) => {
  const radio = page.getByRole('radio', { name, exact: true })
  // Not check(): the router answers a moment after the click.
  await radio.click({ force: true })
  await expect(radio).toBeChecked()
}

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '100')).id
  const c = await categories(page, space)
  const bio = (await call(page, 'POST', `/spaces/${space}/categories`, { name: 'Bio', sense: 'expense', parent_id: c['Alimentation'] })).id
  await operation(page, space, courant, '-70', 'CHF', { payee: 'Marché', category: c['Alimentation'] })
  await operation(page, space, courant, '-30', 'CHF', { payee: 'Marché', category: bio })
  await operation(page, space, courant, '10', 'CHF', { payee: 'Marché', category: bio })
  await operation(page, space, courant, '-10', 'CHF')
  await operation(page, space, courant, '2000', 'CHF', { payee: 'Employeur', category: c['Salaire'] })
  await operation(page, space, euros, '-9.60', 'EUR', { payee: 'Café des Tilleuls' })
  return { space, courant, euros, c }
}

test('figures, and the operations behind each', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await books(page, server)
  await page.goto('/areas/reports')
  await page.getByRole('link', { name: 'Dépenses et revenus' }).click()
  await expect(title(page, 'Dépenses et revenus')).toBeVisible()

  await expect(report(page, 'CHF').locator('.total')).toContainText(amount('100,00 CHF'))
  await expect(report(page, 'EUR').locator('.total')).toContainText(amount('9,60 EUR'))
  await expect(line(page, 'Alimentation')).toContainText(amount('90,00 CHF'))
  await expect(line(page, 'Alimentation')).toContainText(/90\s?%/)
  await expect(line(page, 'Sans sous-catégorie')).toContainText(amount('70,00 CHF'))
  await expect(line(page, 'Bio')).toContainText(amount('20,00 CHF'))
  await expect(line(page, 'Sans catégorie')).toContainText(amount('10,00 CHF'))

  for (const [name, count, total, chip] of [
    ['Alimentation', '3 opérations', '−90,00 CHF', 'Alimentation et ses sous-catégories'],
    ['Sans sous-catégorie', '1 opération', '−70,00 CHF', 'Alimentation'],
    ['Bio', '2 opérations', '−20,00 CHF', 'Bio'],
    ['Sans catégorie', '1 opération', '−10,00 CHF', 'Sans catégorie'],
  ]) {
    await line(page, name).click()
    await expect(title(page, 'Toutes les opérations')).toBeVisible()
    await expect(summary(page)).toContainText(count)
    await expect(summary(page)).toContainText(amount(total))
    await expect(summary(page)).not.toContainText('EUR')
    await expect(page.getByRole('button', { name: `Retirer le filtre : ${chip}`, exact: true })).toBeVisible()
    await page.goBack()
    await expect(title(page, 'Dépenses et revenus')).toBeVisible()
  }

  await refine(page)
  await choose(page, 'Tiers')
  await line(page, 'Sans tiers').click()
  await expect(summary(page)).toContainText(amount('−10,00 CHF'))
  await page.goBack()
  await line(page, 'Marché').click()
  await expect(summary(page)).toContainText('3 opérations')
  await expect(summary(page)).toContainText(amount('−90,00 CHF'))
  await expect(page.getByRole('button', { name: 'Retirer le filtre : Marché' })).toBeVisible()
  await page.goBack()
  // The report is as it was left, and the folded panel says what is chosen.
  await expect(page.locator('.report-refine summary')).toHaveText('Affiner · par tiers')
  await refine(page)
  await expect(page.getByRole('radio', { name: 'Tiers', exact: true })).toBeChecked()

  await choose(page, 'Revenus')
  await choose(page, 'Compte')
  await expect(page.locator('.report-refine summary')).toHaveText('Affiner · par compte')
  await line(page, 'Courant').click()
  await expect(summary(page)).toContainText('1 opération')
  await expect(summary(page)).toContainText(amount('+2’000,00 CHF'))
  await page.goBack()

  // Net worth, on its own page: the total first, then the same figures in a table.
  await page.goto('/reports/net-worth')
  await expect(page.locator('.hero')).toContainText(amount('2’900,00 CHF'))
  await expect(page.getByRole('main').getByRole('heading', { name: 'Patrimoine net' })).toHaveCount(1)
  const chf = page.locator('.history-card').filter({ has: page.getByRole('heading', { name: 'Patrimoine en CHF' }) })
  await expect(chf.getByRole('img', { name: /Courbe du patrimoine en CHF/ })).toBeVisible()
  await expect(chf.locator('.now')).toContainText(amount('2’900,00 CHF'))
  await chf.getByText('Tableau des chiffres').click()
  // A year day by day, both ends of it.
  const since = (from: string) => (Date.parse(day()) - Date.parse(from)) / 86_400_000
  await expect(chf.getByRole('row')).toHaveCount(since(shiftMonth(day(), -12)) + 2)
  await expect(chf.getByRole('row').last()).toContainText(amount('2’900,00 CHF'))
  // Dots only where there are few.
  await expect(chf.locator('.line-chart circle:not(.chosen)')).toHaveCount(0)
  await choose(page, '1 mois')
  await expect(chf.getByRole('row')).toHaveCount(32)
  await expect(chf.getByRole('row').last()).toContainText(amount('2’900,00 CHF'))
  // Since the first account, by week while that fits in 400 points, then by month.
  await choose(page, 'Tout')
  const [days, months] = [since('2020-01-01'), 12 * (Number(day().slice(0, 4)) - 2020) + Number(day().slice(5, 7))]
  await expect(chf.getByRole('row')).toHaveCount(1 + (days < 2800 ? Math.floor(days / 7) + 1 : months))
  await expect(chf.getByRole('row').last()).toContainText(amount('2’900,00 CHF'))
})

test('periods, by the keyboard', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await page.goto('/reports')
  await expect(line(page, 'Alimentation')).toBeVisible()
  const previous = page.getByRole('button', { name: 'Période précédente' })
  await previous.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByText('Rien sur cette période.')).toBeVisible()
  await page.getByRole('button', { name: 'Période suivante' }).focus()
  await page.keyboard.press('Enter')
  await expect(line(page, 'Alimentation')).toBeVisible()
  await page.getByRole('radio', { name: 'Mois', exact: true }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('radio', { name: 'Trimestre', exact: true })).toBeChecked()
  await expect(page.locator('.period-nav p')).toContainText(/^T[1-4] \d{4}$/)
  await page.keyboard.press('ArrowRight')
  await expect(page.locator('.period-nav p')).toHaveText(day().slice(0, 4))
  await page.keyboard.press('ArrowRight')
  await expect(page.getByLabel('Du', { exact: true })).toHaveValue(`${day().slice(0, 4)}-01-01`)
  await page.getByLabel('Au', { exact: true }).fill('2020-01-01')
  await page.getByLabel('Du', { exact: true }).fill('2020-01-01')
  await expect(page.getByText('Rien sur cette période.')).toBeVisible()
  await page.getByLabel('Au', { exact: true }).fill(day())
  await line(page, 'Alimentation').focus()
  await page.keyboard.press('Enter')
  await expect(summary(page)).toContainText(amount('−90,00 CHF'))

  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/areas/reports')
  await page.getByRole('link', { name: 'Dépenses et revenus' }).last().click()
  await expect(title(page, 'Dépenses et revenus')).toBeVisible()
})

test('a balance alone has no history, and is said', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant, euros } = await books(page, server)
  const noe = await member(page, server, browser)
  await share(page, space, courant, noe.id)
  await share(page, space, euros, noe.id, 'balance')
  await noe.page.goto('/reports')
  await expect(report(noe.page, 'CHF')).toBeVisible()
  await expect(report(noe.page, 'EUR')).toHaveCount(0)
  await noe.page.goto('/reports/net-worth')
  await expect(noe.page.getByText('1 compte dont vous ne voyez que le solde n’est pas compté')).toBeVisible()
  await expect(noe.page.getByRole('heading', { name: 'Patrimoine en EUR' })).toHaveCount(0)
  await noe.context.close()
})

for (const [language, heading] of [['fr', 'Dépenses et revenus'], ['en', 'Spending and income']]) {
  test(`accessible in ${language}`, async ({ page, server, authenticator: _ }) => {
    test.slow()
    await books(page, server)
    await page.evaluate((chosen) => localStorage.setItem('talent.language', chosen), language)
    await page.goto('/reports')
    await expect(title(page, heading)).toBeVisible()
    await page.locator('.report-refine summary').click()
    await accessible(page, 'reports')
    await page.goto('/reports/net-worth')
    await expect(page.locator('.history-card')).toHaveCount(2)
    await page.locator('.history-card summary').first().click()
    await accessible(page, 'net worth')
    await page.goto('/reports?period=free&from=2020-01-01&to=2020-01-01')
    await expect(page.locator('.card.empty')).toBeVisible()
    await accessible(page, 'empty report')
    await page.goto('/operations?category=none&side=spent&currency=CHF&payee=none')
    await expect(page.locator('li.op')).toHaveCount(1)
    await accessible(page, 'list behind a figure')
  })
}

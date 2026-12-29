// Two periods side by side, a saved report, and the printed page.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
const shots = process.env.TALENT_SHOTS
const card = (page: Page, currency: string) => page.locator('.report').filter({ has: page.getByRole('heading', { name: currency, exact: true }) })
const row = (page: Page, name: string) => card(page, 'CHF').getByRole('row').filter({ has: page.getByRole('rowheader', { name, exact: true }) })
const summary = (page: Page) => page.locator('.summary')
const refine = (page: Page) => page.locator('.report-refine summary').click()
const more = (page: Page) => button(page, 'Autres actions').click()

/** The first day of the month before this one. */
const lastMonth = () => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - 1, 1).toLocaleDateString('sv')
}

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const commun = (await account(page, space, 'Commun', 'CHF', '800')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '100')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], payee: 'Marché' })
  await operation(page, space, courant, '-12', 'CHF', { category: c['Sport'] })
  await operation(page, space, commun, '-20', 'CHF', { category: c['Alimentation'] })
  // Before: the first of the month, within as many days of it as have passed.
  await operation(page, space, courant, '-60', 'CHF', { category: c['Alimentation'], date: lastMonth() })
  await operation(page, space, courant, '-45', 'CHF', { category: c['Restaurants'], date: lastMonth() })
  await operation(page, space, euros, '-9.60', 'EUR', { date: lastMonth() })
  return { space, courant, commun, euros }
}

test('two periods, a saved report and its page', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  const { space, commun } = await books(page, server)
  const shot = async (name: string, width = 390) => {
    await page.setViewportSize({ width, height: 844 })
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true })
  }
  await page.goto('/reports')
  // Nothing saved, nothing about it.
  await expect(page.locator('.saved-reports')).toHaveCount(0)
  await refine(page)
  await page.getByLabel('Comparer avec').selectOption({ label: 'La période précédente' })
  await expect(page.locator('.report-refine summary')).toHaveText('Affiner · comparé à la période précédente')
  await expect(row(page, 'Alimentation')).toContainText(amount('110,00'))
  await expect(row(page, 'Alimentation')).toContainText(amount('60,00'))
  await expect(row(page, 'Alimentation')).toContainText(amount('+50,00'))
  await expect(row(page, 'Sport')).toContainText('rien')
  await expect(row(page, 'Restaurants')).toContainText(amount('−45,00'))
  await expect(row(page, 'Total des dépenses')).toContainText(amount('+17,00'))
  await expect(card(page, 'EUR')).toContainText('rien')
  await expect(page.locator('.compare')).not.toContainText(['%'])
  await accessible(page, 'comparison')
  await shot('comparison-phone')
  await shot('comparison-wide', 1280)
  await page.setViewportSize({ width: 390, height: 844 })

  // Each figure opens its operations, in its own period.
  await row(page, 'Alimentation').getByRole('link').nth(1).click()
  await expect(summary(page)).toContainText('1 opération')
  await expect(summary(page)).toContainText(amount('−60,00 CHF'))
  await page.goBack()

  // Accounts chosen, down to the list behind a figure.
  await refine(page)
  await page.getByRole('checkbox', { name: 'Commun' }).click()
  await expect(page.getByRole('checkbox', { name: 'Commun' })).toBeChecked()
  await expect(row(page, 'Alimentation')).toContainText(amount('+20,00'))
  await expect(row(page, 'Sport')).toHaveCount(0)
  await row(page, 'Alimentation').getByRole('link').first().click()
  await expect(summary(page)).toContainText('1 opération')
  await expect(page.getByRole('button', { name: 'Retirer le filtre : 1 compte choisi' })).toBeVisible()
  await page.goBack()

  // Saved by the keyboard, opened from a screen set otherwise, renamed.
  await more(page)
  await button(page, 'Enregistrer le rapport').click()
  await expect(page.getByRole('dialog')).toContainText('la période en cours')
  await page.getByRole('textbox', { name: 'Nom' }).fill('Commun du mois')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.goto('/reports?side=received&by=account')
  await page.getByText('1 rapport enregistré').click()
  await button(page, 'Commun du mois').click()
  await expect(page.getByRole('radio', { name: 'Dépenses', exact: true })).toBeChecked()
  await expect(page.locator('.report-refine summary')).toHaveText('Affiner · comparé à la période précédente · 1 compte choisi')
  await refine(page)
  await expect(page.getByRole('radio', { name: 'Catégorie', exact: true })).toBeChecked()
  await expect(page.getByLabel('Comparer avec')).toHaveValue('previous')
  await button(page, 'Renommer « Commun du mois »').click()
  await page.getByRole('textbox', { name: 'Nom' }).fill('Ménage')
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer', exact: true }).click()
  await expect(button(page, 'Ménage')).toBeVisible()
  await accessible(page, 'saved reports')
  await shot('saved-phone')
  await shot('saved-wide', 1280)

  // On paper: a title with the period and the day, no navigation, black on white in the dark too.
  await page.setViewportSize({ width: 794, height: 1123 })
  await page.emulateMedia({ media: 'print', colorScheme: 'dark' })
  const head = page.locator('.print-head')
  await expect(head).toContainText('Dépenses, par catégorie')
  await expect(head).toContainText('comparé à')
  await expect(head).toContainText('Comptes : Commun')
  await expect(head).toContainText('Imprimé le')
  // The report alone: the net worth of every account is not for who the page is handed to.
  await expect(page.getByRole('heading', { name: 'Patrimoine net' })).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Patrimoine en CHF' })).toBeHidden()
  await expect(page.locator('.topbar')).toBeHidden()
  await expect(page.getByLabel('Comparer avec')).toBeHidden()
  await expect(button(page, 'Autres actions')).toBeHidden()
  await expect(row(page, 'Alimentation')).toHaveCSS('break-inside', 'avoid')
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(255, 255, 255)')
  await expect(row(page, 'Alimentation').getByRole('rowheader')).toHaveCSS('color', 'rgb(0, 0, 0)')
  if (shots) await page.pdf({ path: `${shots}/print.pdf`, format: 'A4' })
  await page.emulateMedia({ media: 'screen', colorScheme: null })
  await page.setViewportSize({ width: 390, height: 844 })

  // Another member sees none of it; and an account no longer read leaves a saved report without a word.
  const noe = await member(page, server, browser)
  await noe.page.goto('/reports')
  await expect(noe.page.getByRole('heading', { level: 1, name: 'Dépenses et revenus' })).toBeVisible()
  await expect(noe.page.locator('.saved-reports')).toHaveCount(0)
  await share(page, space, commun, noe.id)
  await call(noe.page, 'POST', `/spaces/${space}/reports/saved`, {
    name: 'Chez Noé', period: 'month', back: 0, side: 'spent', by: 'category', account_ids: [commun],
  })
  await call(page, 'PUT', `/spaces/${space}/accounts/${commun}/access/${noe.id}`, { level: 'balance' })
  await noe.page.goto('/reports')
  await noe.page.getByText('1 rapport enregistré').click()
  await noe.page.getByRole('button', { name: 'Chez Noé', exact: true }).click()
  await expect(noe.page.getByText('Rien sur cette période.')).toBeVisible()
  await expect(noe.page.locator('.page-body')).not.toContainText('Commun')
  await expect(noe.page.locator('.print-head')).not.toContainText('Comptes')
  await more(noe.page)
  await expect(button(noe.page, 'Enregistrer le rapport')).toBeDisabled()
  await noe.context.close()

  await button(page, 'Supprimer « Ménage »').click()
  await expect(page.locator('.saved-reports')).toHaveCount(0)
  await expect(title(page, 'Dépenses et revenus')).toBeVisible()
})

test('unticking, loading, eight digits, and how figures look', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  const c = await categories(page, space)
  await operation(page, space, courant, '-12345678', 'CHF', { category: c['Alimentation'] })
  await operation(page, space, courant, '-23456789', 'CHF', { category: c['Alimentation'], date: lastMonth() })
  await page.goto('/reports')
  await expect(card(page, 'CHF')).toBeVisible()

  // The last account unticked is all accounts again.
  await refine(page)
  const box = page.getByRole('checkbox', { name: 'Courant' })
  await box.click()
  await expect(box).toBeChecked()
  await box.click()
  await expect(box).not.toBeChecked()
  await expect(page.locator('.report-refine summary')).toHaveText('Affiner')
  await expect(card(page, 'CHF').locator('.total')).toContainText(amount('12’345’800,00'))

  // While the answers are on their way, no figure stands for another.
  let release = () => {}
  const held = new Promise<void>((resolve) => (release = resolve))
  await page.route('**/reports/spending*', async (route) => {
    await held
    await route.continue()
  })
  await page.getByLabel('Comparer avec').selectOption('previous')
  await expect(page.locator('.compared')).toBeVisible()
  await expect(page.locator('.compare')).toHaveCount(0)
  release()
  await expect(row(page, 'Alimentation')).toContainText(amount('23’456’849,00'))

  // Eight digits on a phone: nothing to scroll sideways, the name on one line of its own.
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth)
  expect(await wide()).toBeLessThanOrEqual(390)
  // Nor with a wider font than the one here: the large figure is the first to pass the edge.
  await page.locator('.money.big').evaluateAll((all) => all.forEach((e) => (e.style.letterSpacing = '0.05em')))
  expect(await wide()).toBeLessThanOrEqual(390)
  if (shots) await page.screenshot({ path: `${shots}/eight-digits-wide-font.png`, fullPage: true })
  const name = (await row(page, 'Alimentation').getByRole('rowheader').boundingBox())!
  expect(name.width).toBeGreaterThan(200)
  const figure = row(page, 'Alimentation').getByRole('link').first()
  await expect(figure).toHaveCSS('color', 'rgb(15, 92, 77)')
  // More or less spent is neither good nor bad news.
  const text = await row(page, 'Sport').getByRole('rowheader').evaluate((e) => getComputedStyle(e).color)
  await expect(row(page, 'Sport').locator('td .money').last()).toHaveCSS('color', text)
  await expect(row(page, 'Sport').locator('td .money').last()).toHaveClass('money')
  if (shots) await page.screenshot({ path: `${shots}/eight-digits-phone.png`, fullPage: true })
  await accessible(page, 'large comparison')
})

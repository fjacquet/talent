// One field for text and amount, filters as chips, all of it in the address.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
const rows = (page: Page) => page.locator('.ops li')
const summary = (page: Page) => page.locator('.summary')
const dialog = (page: Page) => page.getByRole('dialog')
const chip = (page: Page, name: string) => button(page, `Retirer le filtre : ${name}`)
const shots = process.env.SHOTS
const shot = async (page: Page, name: string) => shots && (await page.screenshot({ path: `${shots}/${name}.png` }))

test('search by text and amount, filters that add up, all in the address', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '100')).id
  const c = await categories(page, space)
  const bio = (await call(page, 'POST', `/spaces/${space}/categories`, { name: 'Bio', sense: 'expense', parent_id: c['Alimentation'] })).id
  await operation(page, space, courant, '-62.40', 'CHF', { payee: 'Coop', category: c['Alimentation'] })
  await operation(page, space, courant, '-12', 'CHF', { payee: 'Coop', category: bio })
  await operation(page, space, courant, '-1200', 'CHF', { payee: 'Régie', category: c['Logement'] })
  await operation(page, space, courant, '-49.90', 'CHF', { payee: 'Librairie', date: day(-400) })
  await operation(page, space, euros, '-70', 'EUR', { payee: 'Coop Annecy' })

  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.keyboard.press('/')
  const search = page.getByRole('searchbox', { name: 'Chercher un tiers, une note ou un montant' })
  await expect(search).toBeFocused()

  await search.fill('coop > 50')
  await expect(rows(page)).toHaveCount(2)
  await expect(summary(page)).toContainText('2 opérations')
  await expect(summary(page)).toContainText(amount('−62,40 CHF'))
  await expect(summary(page)).toContainText(amount('−70,00 EUR'))
  await shot(page, 'text-and-amount')
  await search.fill('coop > 50 eur')
  await expect(rows(page)).toHaveCount(1)
  await search.fill("1'200")
  await expect(rows(page)).toHaveCount(1)
  await expect(rows(page)).toContainText('Régie')
  await search.fill('49,90')
  await expect(rows(page)).toContainText('Librairie')
  // Not understood: text.
  await search.fill('> <')
  await expect(page.getByText('Aucune opération ne correspond.')).toBeVisible()
  await button(page, 'Retirer les filtres').click()
  await expect(rows(page)).toHaveCount(5)
  await expect(search).toHaveValue('')

  // Filters, in the usual dialog.
  await button(page, 'Filtres').click()
  // Nothing is chosen yet: no name of the list may look as if it were.
  await expect(dialog(page).getByRole('textbox', { name: 'Tiers' })).toHaveAttribute('placeholder', '')
  await dialog(page).getByLabel('Catégorie').selectOption(c['Alimentation'])
  await dialog(page).getByRole('textbox', { name: 'Tiers' }).fill('coo')
  await dialog(page).getByRole('button', { name: 'Coop', exact: true }).click()
  await button(page, 'Ce mois-ci').click()
  await shot(page, 'filters-dialog')
  await accessible(page, 'filters dialog')
  await page.setViewportSize({ width: 390, height: 844 })
  await button(page, 'Terminé').click()
  await expect(rows(page)).toHaveCount(2)
  await expect(chip(page, 'Alimentation et ses sous-catégories')).toBeVisible()
  await expect(chip(page, 'Coop')).toBeVisible()
  await search.fill('< 20')
  await expect(rows(page)).toHaveCount(1)
  await expect(summary(page)).toContainText(amount('−12,00 CHF'))
  await shot(page, 'chips')

  // All of it is in the address: a reload, and back from another screen.
  await page.reload()
  await expect(rows(page)).toHaveCount(1)
  await expect(search).toHaveValue('< 20')
  await expect(chip(page, 'Alimentation et ses sous-catégories')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Accueil' }).click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.goBack()
  await expect(rows(page)).toHaveCount(1)
  await expect(search).toHaveValue('< 20')
  await page.goForward()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.goBack()

  // Removed one by one.
  await chip(page, '« < 20 »').click()
  await expect(rows(page)).toHaveCount(2)
  await chip(page, 'Alimentation et ses sous-catégories').click()
  await chip(page, 'Coop').click()
  await expect(rows(page)).toHaveCount(4)
})

// Where the money comes from and where it goes: the Sankey of the reports.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

/** Amounts as read: any kind of space is a space, any apostrophe too. */
const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const c = await categories(page, space)
  const charges = (await call(page, 'POST', `/spaces/${space}/categories`, { name: 'Charges', sense: 'expense', parent_id: c['Logement'] })).id
  await operation(page, space, courant, '-1800', 'CHF', { category: c['Logement'] })
  await operation(page, space, courant, '-200', 'CHF', { category: charges })
  await operation(page, space, courant, '-500', 'CHF', { category: c['Alimentation'] })
  await operation(page, space, courant, '5000', 'CHF', { category: c['Salaire'] })
}

const drawing = (page: Page) => page.locator('.sankey-card')
const band = (page: Page, name: string) => drawing(page).getByRole('button', { name: new RegExp(`^${name}`) })
const detail = (page: Page) => drawing(page).locator('.sankey-detail')

test('a band by the finger and by the keyboard, or the bars', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await books(page, server)
  await page.goto('/reports')
  await expect(drawing(page).getByRole('heading', { name: /CHF/ })).toBeVisible()
  await expect(band(page, 'Reste')).toBeVisible()
  await expect(drawing(page)).toContainText('Les virements n’y sont pas')

  await band(page, 'Logement').click()
  await expect(band(page, 'Logement')).toHaveAttribute('aria-pressed', 'true')
  await expect(detail(page)).toContainText(amount('2’000,00 CHF'))
  await expect(detail(page)).toContainText(/40\s?% du total/)
  await detail(page).getByRole('link', { name: 'Voir les opérations' }).click()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(page.locator('.summary')).toContainText(amount('−2’000,00 CHF'))
  await page.goBack()

  // A second touch unfolds the subcategories, and all folds back.
  await band(page, 'Logement').click()
  await band(page, 'Logement').click()
  await expect(band(page, 'Charges')).toBeVisible()
  await expect(band(page, 'Sans sous-catégorie')).toBeVisible()
  await expect(band(page, 'Logement')).toHaveCount(0)
  await accessible(page, 'sankey')
  await drawing(page).getByRole('button', { name: 'Tout replier' }).click()
  await expect(band(page, 'Charges')).toHaveCount(0)

  // The same by the keyboard.
  await band(page, 'Alimentation').focus()
  await page.keyboard.press('Shift+Tab')
  await expect(band(page, 'Logement')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(detail(page)).toContainText(amount('2’000,00 CHF'))
  await page.keyboard.press('Space')
  await expect(band(page, 'Sans sous-catégorie')).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(band(page, 'Charges')).toBeFocused()

  await page.emulateMedia({ media: 'print' })
  await expect(drawing(page)).toBeHidden()
  await expect(page.locator('.report-rows')).toBeVisible()
  await page.emulateMedia({ media: 'screen' })

  await page.getByRole('radio', { name: 'Barres' }).check()
  await expect(drawing(page)).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('radio', { name: 'Barres' })).toBeChecked()
  await expect(page.locator('.report-rows')).toBeVisible()
  await expect(drawing(page)).toHaveCount(0)

  // Grouped otherwise or compared, the page is as it was.
  await page.goto('/reports?by=payee')
  await expect(page.locator('.report-rows')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Sankey' })).toHaveCount(0)
})

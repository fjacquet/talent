// One year on one page: the figures of the reports, and why there is no comparison.
import { accessible, account, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('the year on one page', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '4000', 'CHF', { payee: 'Salaire' })
  await operation(page, space, courant, '-1000', 'CHF', { payee: 'Loyer' })

  await page.goto('/areas/reports')
  await page.getByRole('link', { name: 'Bilan annuel' }).click()
  await expect(title(page, 'Bilan annuel')).toBeVisible()
  // In January and February the page opens on the year before.
  await page.getByLabel('Année').selectOption(String(new Date().getFullYear()))
  const block = (name: string | RegExp) => page.locator('.tax-block').filter({ has: page.getByRole('heading', { name }) })
  await expect(block('Reçu et dépensé en CHF')).toContainText(/Taux d.épargne : 75\s%/)
  await expect(block('Patrimoine net')).toContainText(/4.000,00\sCHF/)
  await expect(block('Cinq premiers tiers en CHF')).toContainText(/Loyer.*1.000,00/)
  // The account opened in 2020: the year before is in the books, so it is compared.
  await expect(page.getByRole('table')).toBeVisible()
  await accessible(page, 'year')
  // The check of accessibility ends on the width of a computer.
  await page.setViewportSize({ width: 390, height: 844 })
  await button(page, 'Autres actions').click()
  await expect(button(page, 'Imprimer')).toBeVisible()
  await page.keyboard.press('Escape')

  await page.emulateMedia({ media: 'print' })
  await expect(page.getByRole('button', { name: 'Imprimer' })).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Patrimoine net' })).toBeVisible()
})

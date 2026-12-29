// Imaginary amounts on the forecast: the lowest point moves, and nothing is kept.
import { account, call, day, spaceId, start } from './app'
import { expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('a hypothesis moves the lowest point and is gone on leaving', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await call(page, 'PUT', `/spaces/${space}/accounts/${courant}/minimum`, { minimum: { amount: '700', currency: 'CHF' } })

  await page.goto('/reports/forecast')
  const card = page.locator('.forecast-card')
  // Open without being asked.
  await expect(card.getByLabel('Montant imaginé')).toBeVisible()
  await card.getByLabel('Montant imaginé').fill('400')
  await card.getByLabel('À partir du').fill(day(1))
  await card.getByLabel('Chaque mois').uncheck()
  await card.getByRole('button', { name: 'Ajouter' }).click()

  const after = card.locator('.what-if-lowest')
  await expect(after).toContainText(/600.*au lieu de.*1.?000/)
  await expect(card).toContainText('Avec l’hypothèse, sous le minimum dès le')
  await expect(card.getByRole('slider')).toHaveAttribute('aria-valuetext', /Avec l’hypothèse .*600/)
  await expect(card.locator('svg[role="img"] polyline.supposed')).toHaveCount(1)
  expect(new URL(page.url()).search).toBe('')

  // Inside the app: loading another document would forget it whatever the code did.
  await page.getByRole('navigation').getByRole('link', { name: 'Accueil' }).click()
  await expect(card).toHaveCount(0)
  await page.goBack()
  await expect(card.getByRole('slider')).toBeVisible()
  await expect(card.locator('svg[role="img"] polyline.supposed')).toHaveCount(0)
  await expect(after).toHaveCount(0)
})

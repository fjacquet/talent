// The quiet line under the amount: an entry already made is said, and saved all the same.
import { account, call, operation, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('an entry already made is said, and saved all the same', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const first = await operation(page, space, courant, '-45.20', 'CHF', { payee: 'Marché' })

  await page.goto('/operations/new')
  const amount = page.locator('#amount')
  await amount.fill('45.20')
  const hint = page.locator('.entry-hint')
  await expect(hint).toContainText(/Déjà saisi le .+ : Marché, 45[.,]20/)
  await expect(hint.getByRole('link')).toHaveAttribute('href', `/operations/${first.id}`)
  await expect(amount).toBeFocused()
  await button(page, 'Enregistrer').click()
  await expect(page).not.toHaveURL(/operations\/new/)
  const saved = await call<{ count: number }>(page, 'GET', `/spaces/${space}/operations?account=${courant}&amount_gte=45.20&amount_lte=45.20`)
  expect(saved.count).toBe(2)
})

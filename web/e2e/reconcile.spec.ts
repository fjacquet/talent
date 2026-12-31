// A transfer entered as an expense and an income: proposed, tied, and taken back.
import { accessible, account, call, checkPhone, day, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('ties two sides that are in the books, and takes it back', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const commun = (await account(page, space, 'Commun', 'CHF', '0')).id
  await operation(page, space, courant, '-80', 'CHF', { payee: 'Commun', date: day(-3) })
  await operation(page, space, commun, '80', 'CHF', { payee: 'Courant', date: day(-2) })
  const proposals = async () => (await call<{ proposals: unknown[] }>(page, 'GET', `/spaces/${space}/reconcile`)).proposals.length

  await page.goto('/todo')
  await page.getByRole('link', { name: 'Voir : Virements à relier' }).click()
  await expect(title(page, 'Virements à relier')).toBeVisible()
  await expect(page.getByRole('heading', { name: '1 à confirmer' })).toBeVisible()
  await accessible(page, 'reconcile')
  await checkPhone(page, 'reconcile')
  await page.getByRole('button', { name: /^Relier : Courant/ }).click()
  await expect(page.getByText('1 virement relié')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Aucun virement à relier' })).toBeVisible()
  expect(await proposals()).toBe(0)

  await button(page, 'Défaire').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect(page.getByRole('heading', { name: '1 à confirmer' })).toBeVisible()
  await page.getByRole('button', { name: /^Ce n’est pas un virement : Courant/ }).click()
  await expect(page.getByRole('heading', { name: 'Aucun virement à relier' })).toBeVisible()
  expect(await proposals()).toBe(0)
})

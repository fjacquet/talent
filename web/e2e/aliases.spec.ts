// A name above payees: proposed, kept, opened in the reports, and taken back without a trace on the payees.
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { button, expect, test, toScreen } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('an alias is accepted, adds its payees up in the report, and goes', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const food = Object.values(await categories(page, space))[0]
  for (const [payee, amount] of [['Coop-2231 Montreux', '-20'], ['Coop Pronto Sion', '-30'], ['Coop Bulle', '-8'], ['Boulangerie Exemple', '-5']]) {
    await operation(page, space, courant, amount, 'CHF', { payee, category: food })
  }
  const names = async () => (await call<{ payees: { name: string }[] }>(page, 'GET', `/spaces/${space}/payees/all`)).payees.map((p) => p.name)
  const before = await names()

  await toScreen(page, '/settings/payees')
  await page.getByText('1 alias proposé').first().click()
  await button(page, 'Créer l’alias : Coop').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('3 tiers en font partie')).toBeVisible()
  await accessible(page, 'alias')
  await page.setViewportSize({ width: 390, height: 844 })
  await dialog.getByRole('button', { name: 'Enregistrer', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  const group = page.getByRole('region', { name: 'Coop' })
  await group.getByText('3 tiers', { exact: true }).click()
  await expect(group.locator('.link-row')).toHaveCount(3)
  expect(await names()).toEqual(before)

  await toScreen(page, '/reports?by=payee')
  const row = page.locator('.report-rows > li').filter({ hasText: 'Coop' })
  await expect(row.first()).toContainText('58')
  await row.first().getByText('3 tiers', { exact: true }).click()
  await expect(row.first().getByRole('link')).toHaveCount(4)
  await row.first().getByRole('link').first().click()
  await expect(button(page, 'Retirer le filtre : Coop')).toBeVisible()
  await expect(page.getByText('Boulangerie Exemple')).toHaveCount(0)

  // Not shown on this device, but still there.
  await toScreen(page, '/settings')
  await page.getByLabel('Grouper les tiers par alias').uncheck()
  await toScreen(page, '/reports?by=payee')
  await expect(page.locator('.report-rows > li').filter({ hasText: 'Coop' })).toHaveCount(3)
  await toScreen(page, '/settings/payees')
  await expect(page.getByText('Coop Bulle')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Coop' })).toHaveCount(0)
  await toScreen(page, '/settings')
  await page.getByLabel('Grouper les tiers par alias').check()

  await toScreen(page, '/settings/payees')
  await button(page, 'Modifier : Coop').click()
  await dialog.getByRole('button', { name: 'Supprimer', exact: true }).click()
  await dialog.getByRole('button', { name: 'Supprimer', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Coop' })).toHaveCount(0)
  expect(await names()).toEqual(before)
})

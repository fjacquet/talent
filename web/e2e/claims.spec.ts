// Two bills to be paid back, one refund that covers both.
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

test('two bills, one refund', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const { id: current } = await account(page, space, 'Courant', 'CHF', '1000')
  const health = (await categories(page, space))['Santé']
  const bill = (amount: string, payee: string) => operation(page, space, current, amount, 'CHF', { payee, category: health })
  const first = await bill('-120.00', 'Cabinet du Lac')
  const second = await bill('-80.00', 'Pharmacie du Parc')
  const refund = await operation(page, space, current, '150.00', 'CHF', { payee: 'Caisse Exemple' })

  const main = page.getByRole('main')
  for (const id of [first.id, second.id]) {
    await page.goto(`/operations/${id}`)
    await button(page, 'À me faire rembourser').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel(/^De qui/).fill('Caisse Exemple')
    await dialog.getByRole('button', { name: 'Attendre' }).click()
    await expect(main).toContainText('Attendu de Caisse Exemple')
  }
  // What is awaited is said on the home page of a computer.
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/')
  await expect(page.getByRole('link', { name: /200,00.*attendus/ })).toBeVisible()

  await page.goto(`/operations/${refund.id}`)
  await main.getByRole('checkbox', { name: /Cabinet du Lac/ }).check()
  await main.getByRole('checkbox', { name: /Pharmacie du Parc/ }).check()
  // What the entry still has is proposed: 120, then the 30 left of the 150.
  await expect(main.getByLabel(/^Montant pour Pharmacie/)).toHaveValue('30,00')
  await accessible(page, 'linking a refund')
  await button(page, 'Enregistrer les liens').click()
  await expect(page.getByRole('status').filter({ hasText: 'Liens enregistrés' })).toBeVisible()

  await page.goto('/claims')
  await expect(main.getByRole('region', { name: 'Caisse Exemple' })).toContainText('Pharmacie du Parc')
  await expect(main).not.toContainText('Cabinet du Lac')
  await accessible(page, 'expected refunds')

  // The rest of the second bill is given up; the home page expects nothing more.
  await page.goto(`/operations/${second.id}`)
  await button(page, 'N’attend plus rien').click()
  await expect(main).toContainText('N’est plus attendu')
  await page.goto('/')
  await expect(main).toContainText('Courant')
  await expect(page.getByRole('link', { name: /attendus/ })).toHaveCount(0)

  // The refund counts as health, and lowers it: 200 spent, 150 back.
  type Report = { currencies: { spent: { rows: { id: string; total: { amount: string } }[] } }[] }
  const report = await call<Report>(page, 'GET', `/spaces/${space}/reports/spending?by=category&from=2020-01-01`)
  expect(report.currencies[0].spent.rows.find((r) => r.id === health)?.total.amount).toBe('50.00')
})

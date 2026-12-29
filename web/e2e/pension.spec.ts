// A pension account: apart from the total, and what was paid into a 3a this year.
import { accessible, account, call, spaceId, start } from './app'
import { expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

test('a 3a account shows what was paid this year', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await page.goto('/pension')
  await expect(page.getByText('Pour suivre un compte ici')).toBeVisible()
  const current = (await account(page, space, 'Courant', 'CHF', '10000')).id

  await page.goto('/accounts/new')
  await page.getByLabel('Nom', { exact: true }).fill('Pilier')
  await page.getByLabel('Type').selectOption('savings')
  await page.getByLabel('Prévoyance').selectOption('3a')
  await page.getByLabel('Solde au départ').fill('0')
  await expect(page.getByLabel('Compter dans le total')).not.toBeChecked()
  await page.getByRole('button', { name: 'Créer le compte' }).click()

  await expect(page.getByRole('link', { name: /Pilier/ })).toBeVisible()
  const { accounts } = await call<{ accounts: { id: string; name: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  const pillar = accounts.find((a) => a.name === 'Pilier')!.id
  const money = { amount: '4000', currency: 'CHF' }
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    id: crypto.randomUUID(),
    out_id: crypto.randomUUID(),
    in_id: crypto.randomUUID(),
    from: current,
    to: pillar,
    sent: money,
    received: money,
    date: new Date().toLocaleDateString('sv'),
  })

  await page.reload()
  await expect(page.locator('.totals').filter({ hasText: 'Prévoyance' })).toContainText(/4.000,00\sCHF/)
  await page.goto(`/accounts/${pillar}`)
  // The year and its ceiling are those of the day the test runs: a later year may have none.
  await expect(page.getByText(new RegExp(`Versé en ${new Date().getFullYear()} : 4.000,00\\sCHF`))).toBeVisible()
  await accessible(page, 'pension account')

  await page.goto('/pension')
  await expect(page.locator('.account-link')).toHaveText([/Pilier.*4.000,00/])
  await expect(page.locator('.totals')).toContainText(/4.000,00\sCHF/)
  await expect(page.getByText(new RegExp(`Versé en ${new Date().getFullYear()} : 4.000,00\\sCHF`))).toBeVisible()
  await accessible(page, 'pension')
})

// A loan from its creation to an instalment recorded and taken back.
import { accessible, account, call, day, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

const amount = (text: string) => new RegExp(text.replace(/ /g, '\\s').replace(/’/g, '.'))

test('a loan: its terms, its table, an instalment recorded, undone, and said late', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '20000')

  await page.goto('/accounts/new')
  await page.getByLabel('Nom').fill('Voiture à crédit')
  await page.getByLabel('Type').selectOption('loan')
  await page.getByLabel(/^Capital restant dû/).fill('10000')
  await page.getByLabel(/^Date/).fill(day(-60))
  await button(page, 'Créer le compte').click()
  await expect(page).toHaveURL(/\/accounts$/)
  const { accounts } = await call<{ accounts: { id: string; name: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  const loan = accounts.find((a) => a.name === 'Voiture à crédit')!
  expect(loan.balance.amount).toBe('-10000.00')

  await page.goto(`/accounts/${loan.id}`)
  await button(page, 'Renseigner les conditions').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Première échéance').fill(day(-10))
  await dialog.getByLabel(/^Nombre d’échéances/).fill('10')
  await dialog.getByLabel('Taux annuel en %').fill('12')
  await dialog.getByLabel('Compte qui paie').selectOption({ label: 'Courant' })
  await accessible(page, 'terms of a loan')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  const main = page.getByRole('main')
  await expect(main).toContainText(amount('1’055,82'))
  await expect(page.getByRole('region', { name: /Tableau des échéances/ })).toBeVisible()
  await accessible(page, 'page of a loan')
  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/loan.png`, fullPage: true })

  await page.goto('/todo')
  await expect(page.getByRole('list', { name: 'Emprunts' })).toContainText('pas enregistrée')
  await page.getByRole('link', { name: /^Enregistrer l’échéance/ }).click()

  await button(page, 'Enregistrer l’échéance').click()
  await accessible(page, 'recording an instalment')
  await dialog.getByRole('button', { name: 'Enregistrer l’échéance' }).click()
  // 10 000 less 955.82 of capital.
  await expect(main).toContainText(amount('9’044,18'))
  await button(page, 'Défaire').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire', exact: true }).click()
  await expect(main).toContainText(amount('10’000,00'))

  await page.setViewportSize({ width: 1280, height: 800 })
  await accessible(page, 'page of a loan on a computer')
})

// A bill that comes back: proposed from the rent, set aside for, paid, and taken back.
import { accessible, account, call, day, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('a provision is proposed, set aside for, paid and undone', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const { id: livret } = await account(page, space, 'Livret', 'CHF', '10000', 'savings')
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: livret,
    amount: { amount: '-1200.00', currency: 'CHF' },
    payee: 'Assurance',
    every: 1,
    unit: 'year',
    start: day(200),
  })

  await page.goto('/budgets')
  await page.getByRole('link', { name: /Créer la provision : Assurance/ }).click()
  await expect(page.getByLabel('Nom')).toHaveValue('Assurance')
  await expect(page.getByLabel('Revient tous les (mois)')).toHaveValue('12')
  await expect(page.getByLabel(/^Montant à atteindre/)).toHaveValue(/^1.?200/)
  await button(page, 'Enregistrer').click()
  await expect(page).toHaveURL(/\/budgets$/)
  await expect(page.getByRole('heading', { name: 'Provisions proposées' })).toBeHidden()

  const row = page.getByRole('list', { name: 'Objectifs d’épargne' }).getByRole('link', { name: /^Assurance/ })
  const total = page.getByText(/^À mettre de côté ce mois/)
  await expect(total).toBeVisible()
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/')
  await page.getByRole('link', { name: /^À mettre de côté ce mois/ }).click()
  await page.getByRole('button', { name: /^Mettre de côté .* : Assurance/ }).click()
  await expect(row).toContainText('Mis de côté ce mois-ci')
  // The way back stays where the gesture was made.
  await expect(page.getByRole('button', { name: /^Annuler la mise de côté : Assurance/ })).toBeVisible()
  await expect(total).toBeHidden()
  await accessible(page, 'provisions')
  await page.setViewportSize({ width: 390, height: 844 })
  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/provisions.png`, fullPage: true })

  await row.click()
  await button(page, 'Payée').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel(/^Montant payé/)).toHaveValue(/^1.?200/)
  await dialog.getByLabel(/^Montant payé/).fill('1300')
  await dialog.getByLabel('Viser ce montant la prochaine fois').check()
  await accessible(page, 'provision paid')
  await page.setViewportSize({ width: 390, height: 844 })
  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/paid.png` })
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByLabel(/^Montant à atteindre/)).toHaveValue(/^1.?300/)
  await expect(page.getByLabel(/^Mis de côté/)).toHaveValue(/^0/)

  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/goal.png`, fullPage: true })
  await button(page, 'Annuler le paiement').click()
  await expect(page.getByLabel(/^Montant à atteindre/)).toHaveValue(/^1.?200/)
  await expect(page.getByLabel(/^Mis de côté/)).not.toHaveValue(/^0/)

  await button(page, 'Payée').click()
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByLabel(/^Montant à atteindre/)).toHaveValue(/^1.?200/)
})

// Linking bank lines and operations by hand: correct a different amount, detach, separate, undo.
import type { Page } from '@playwright/test'
import { accessible, call, categories, day, operation, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { button, expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS

/** An account with bank lines that nothing is linked to: imported, detached, deleted. */
async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (
    await call(page, 'POST', `/spaces/${space}/accounts`, {
      name: 'Courant', type: 'current', currency: 'CHF', iban,
      opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2020-01-01',
    })
  ).id
  const file = camt('file', iban, [[6, '-150.00', 'Meubles Exemple'], [3, '-150.00', 'Meubles Exemple'], [2, '-49.50', 'Epicerie du Coin']])
  await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64') })
  const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
  await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
  const list = await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations?account=${courant}`)
  for (const o of list.operations) {
    const detached = await call<{ version: number }>(page, 'POST', `/spaces/${space}/operations/${o.id}/detach`, { version: o.version })
    await call(page, 'DELETE', `/spaces/${space}/operations/${o.id}`, { version: detached.version })
  }
  return { space, courant }
}

const balance = async (page: Page, space: string, account: string) =>
  (await call<{ accounts: { id: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts.find((a) => a.id === account)!.balance.amount

test('link, correct, detach, separate and undo', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  const food = Object.values(await categories(page, space))[0]
  await operation(page, space, courant, '-300', 'CHF', { payee: 'Meubles', date: day(-6), category: food })
  await operation(page, space, courant, '-50', 'CHF', { payee: 'Courses', date: day(-2) })
  const check = async (screen: string) => {
    await accessible(page, screen)
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme: 'light' })
    if (shots) await page.screenshot({ path: `${shots}/${screen}.png`, fullPage: true })
  }

  await page.goto(`/accounts/${courant}`)
  await page.getByRole('link', { name: '3 lignes de banque à relier' }).click()
  await expect(title(page, 'Lignes à relier')).toBeVisible()
  await check('lines')

  // Another amount: said, then corrected, with what the balance does.
  await page.getByRole('link', { name: /^Relier : Epicerie/ }).click()
  await page.getByRole('checkbox', { name: /Courses/ }).check()
  await expect(page.getByText('Reste à relier : 0,00')).toBeVisible()
  await expect(page.getByText('Que faire de l’écart ?', { exact: false })).toBeVisible()
  await page.getByLabel('Corriger l’opération au montant de la banque').check()
  await expect(page.getByText('Le solde du compte change de 0,50 CHF.')).toBeVisible()
  await check('match-different')
  await page.getByLabel(/^Ajouter une ligne pour l’écart/).check()
  await button(page, 'Relier à la banque').click()
  await expect(title(page, 'Lignes à relier')).toBeVisible()
  expect(await balance(page, space, courant)).toBe('650.50')

  // One operation, two lines, by keyboard.
  for (const n of [0, 1]) {
    await page.getByRole('link', { name: /^Relier : Meubles/ }).first().click()
    const box = page.getByRole('checkbox', { name: /Meubles/ })
    await box.focus()
    await page.keyboard.press('Space')
    await expect(page.getByLabel(/^Part de la ligne/)).toHaveValue('150,00')
    if (!n) await check('match-part')
    await button(page, 'Relier à la banque').focus()
    await page.keyboard.press('Enter')
    await expect(title(page, 'Lignes à relier')).toBeVisible()
  }
  await expect(page.getByText('Aucune ligne de la banque n’est à relier.')).toBeVisible()

  await page.goto(`/accounts/${courant}`)
  await page.locator('li.op').filter({ hasText: 'Meubles' }).getByRole('link').click()
  await expect(button(page, 'Détacher de la banque')).toBeVisible()
  await expect(button(page, 'Dépointer')).toHaveCount(0)
  await expect(page.getByText('Détachez d’abord de la banque', { exact: false })).toBeVisible()
  await check('detail-linked')
  await button(page, 'Séparer en deux').click()
  await page.getByRole('dialog').getByRole('checkbox').last().check()
  await check('split')
  await page.getByRole('dialog').getByRole('button', { name: 'Séparer en deux' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('.hero-figure')).toContainText('150,00')
  expect(await balance(page, space, courant)).toBe('650.50')

  await button(page, 'Détacher de la banque').click()
  await check('detach')
  await page.getByRole('dialog').getByRole('button', { name: 'Détacher de la banque' }).click()
  await expect(button(page, 'Détacher de la banque')).toHaveCount(0)

  // Both taken back, one after the other.
  const undo = async (screen: string) => {
    await button(page, 'Autres actions').click()
    await button(page, 'Défaire').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByRole('button', { name: 'Défaire' })).toBeVisible()
    await check(screen)
    await dialog.getByRole('button', { name: 'Défaire' }).click()
    await expect(dialog).toHaveCount(0)
  }
  await page.goto('/operations')
  await undo('undo-detach')
  await undo('undo-split')
  await expect(page.locator('li.op').filter({ hasText: 'Meubles' })).toHaveCount(1)
  expect(await balance(page, space, courant)).toBe('650.50')
})

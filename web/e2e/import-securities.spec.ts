// A file of securities: the positions shown before anything is written, the movements, a sale that the
// file cannot justify, and the whole import taken back.
import type { Page } from '@playwright/test'
import { accessible, account, call, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

// Set to a folder to keep a picture of the preview and of the result, on a phone.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: `${shots}/${screen}.png`, fullPage: true })
}

const file = {
  name: 'releve-titres.csv',
  mimeType: 'text/csv',
  buffer: Buffer.from(
    [
      'Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares',
      '2026-01-05,cash_transfer,1,,1000,CHF,',
      '2026-01-06,trade,2,XX0000000001,-400,CHF,4',
      '2026-01-06,stamp_duty,3,XX0000000001,-1,CHF,4',
      '2026-02-02,dividend,4,XX0000000001,10,CHF,',
      '2026-02-02,withholding_tax,5,XX0000000001,-3.50,CHF,',
      '2026-02-03,selma_fee,6,,-2,CHF,',
      '2026-03-02,trade,7,XX0000000002,120,CHF,1',
      '',
    ].join('\n'),
  ),
}

test('a file of securities: positions, movements, a sale refused, and the undo', { tag: '@essential' }, async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([file])

  // The account to create is one of securities.
  await expect(title(page, 'Nouveau compte')).toBeVisible()
  await expect(page.getByLabel('Type')).toHaveValue('invest')
  await button(page, 'Créer et continuer').click()

  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Titres à créer' })).toContainText('XX0000000001 · CHF')
  await expect(page.getByRole('button', { name: /Achat · XX0000000001/ })).toContainText('Quantité : 4')
  await expect(page.getByText('plus de vendu que détenu à cette date')).toBeVisible()
  await check(page, 'import-securities-preview')

  await page.locator('.commit button').click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByRole('heading', { name: '4 opérations à jour' })).toBeVisible()
  await check(page, 'import-securities-done')

  const accounts = (await call<{ accounts: { id: string; name: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts
  const account = accounts.find((a) => a.name === 'Selma CHF')!
  expect(account.balance.amount).toBe('603.50')
  await page.goto(`/accounts/${account.id}`)
  await expect(page.locator('a.position')).toContainText('XX0000000001')

  await page.goto('/import')
  await button(page, 'Retirer l’import de releve-titres.csv').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Retirer l’import', exact: true }).click()
  await expect(page.getByText('Aucun import pour l’instant.')).toBeVisible()
  await page.goto(`/accounts/${account.id}`)
  await expect(title(page, 'Selma CHF')).toBeVisible()
  await expect(page.locator('a.position')).toHaveCount(0)
})

const securities = (name: string, ...rows: string[]) => ({
  name,
  mimeType: 'text/csv',
  buffer: Buffer.from(['Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares', ...rows, ''].join('\n')),
})

test('a later file first: the missing money, the start moved back, and transfers accepted at once', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  await page.setViewportSize({ width: 390, height: 844 })
  // The bank was imported before: the money paid in left an account of the family.
  const bank = (await account(page, space, 'Courant', 'CHF', '1000', 'current')).id
  await operation(page, space, bank, '-500', 'CHF', { date: '2026-01-05' })
  await operation(page, space, bank, '-300', 'CHF', { date: '2026-01-07' })

  const choose = (file: ReturnType<typeof securities>) => page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([file])
  await page.goto('/import')
  await choose(securities('mars.csv', '2026-03-02,trade,9,XX0000000001,120,CHF,1', '2026-03-03,selma_fee,10,,-2,CHF,'))
  await button(page, 'Créer et continuer').click()
  await expect(page.getByText(/L’argent des lignes refusées n’est pas dans le solde.*120/)).toBeVisible()
  await expect(page.getByRole('button', { name: /Frais de gestion/ })).toBeVisible()
  await page.locator('.commit button').click()
  await expect(page.getByText(/L’argent des lignes refusées n’est pas dans le solde/)).toBeVisible()

  await page.goto('/import')
  await choose(securities('janvier.csv', '2026-01-05,cash_transfer,1,,500,CHF,', '2026-01-06,trade,2,XX0000000001,-400,CHF,4', '2026-01-07,cash_transfer,3,,300,CHF,'))
  await expect(page.getByText(/Ce fichier commence le 5 janvier 2026, le compte le/)).toBeVisible()
  await check(page, 'import-securities-earlier')
  await button(page, 'Reculer le départ du compte').click()
  await expect(page.getByText(/Le départ du compte sera reculé au 5 janvier 2026/)).toBeVisible()
  await expect(page.getByText('2 virements ont chacun une seule opération qui leur correspond.')).toBeVisible()
  await check(page, 'import-securities-transfers')
  await button(page, 'Accepter les 2 virements').click()
  await expect(page.locator('.commit button')).toHaveText('Importer 3 opérations')
  await page.locator('.commit button').click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByRole('link', { name: /virement.*autre côté/ })).toBeHidden()
})

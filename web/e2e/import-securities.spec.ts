// A file of securities: the positions shown before anything is written, the movements, a sale that the
// file cannot justify, and the whole import taken back.
import type { Page } from '@playwright/test'
import { accessible, call, spaceId, start } from './app'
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

test('a file of securities: positions, movements, a sale refused, and the undo', async ({ page, server, authenticator: _ }) => {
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
  await expect(page.getByRole('region', { name: 'Titres ajoutés' })).toContainText('XX0000000001 · CHF')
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
  await button(page, 'Annuler l’import de releve-titres.csv').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Annuler l’import', exact: true }).click()
  await expect(page.getByText('Aucun import pour l’instant.')).toBeVisible()
  await page.goto(`/accounts/${account.id}`)
  await expect(title(page, 'Selma CHF')).toBeVisible()
  await expect(page.locator('a.position')).toHaveCount(0)
})

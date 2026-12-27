// An account of securities: a holding, its movements entered by hand, the figures and their undo.
import type { Page } from '@playwright/test'
import { accessible, account, call, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

// Set to a folder to keep a picture of each screen, on a phone and a computer, light and dark.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  const size = page.viewportSize()!
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [device, width, height] of [['phone', 390, 844], ['desktop', 1280, 900]] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await page.screenshot({ path: `${shots}/${screen}-${device}-${colorScheme}.png`, fullPage: true })
    }
  }
  await page.setViewportSize(size)
  await page.emulateMedia({ colorScheme: 'light' })
}

const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

test('securities: a purchase in fractions, a taxed dividend, a price and the undo', async ({ page, server, authenticator: _ }) => {
  test.setTimeout(240_000)
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'USD', '5000', 'invest')).id
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/accounts/${id}`)
  await expect(title(page, 'Courtage')).toBeVisible()
  await check(page, 'account-empty')

  await button(page, 'Nouveau titre').click()
  await page.getByLabel('Nom', { exact: true }).fill('Société Exemple')
  await page.getByLabel('Symbole').fill('sexa')
  await expect(page.getByLabel('Devise')).toHaveValue('USD')
  await check(page, 'new-holding')
  await button(page, 'Enregistrer').click()

  // Entered with the keyboard alone: the holding is chosen, the quantity has the focus, Enter saves.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.keyboard.type('2,5')
  await page.getByLabel('Montant hors frais (USD)').fill('250')
  await check(page, 'trade-buy')
  await page.keyboard.press('Enter')
  await expect(title(page, 'Société Exemple')).toBeVisible()
  await expect(page.locator('.facts')).toContainText(amount('100,00 USD'))
  await expect(page.locator('.hero-figure')).toContainText(amount('250,00 USD'))

  // The last price is proposed, and written only when taken.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Quantité').fill('0,5')
  await expect(page.getByLabel('Montant hors frais (USD)')).toHaveValue('')
  await button(page, 'Au dernier cours : 50,00 USD').click()
  await expect(page.getByLabel('Montant hors frais (USD)')).toHaveValue('50,00')
  await page.getByLabel('Montant hors frais (USD)').press('Enter')
  await expect(page.locator('.facts')).toContainText('3')

  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Mouvement').selectOption({ label: 'Dividende' })
  await page.getByLabel('Dividende brut (USD)').fill('12')
  await page.getByLabel('Impôt retenu (USD)').fill('1,80')
  await check(page, 'trade-dividend')
  await page.keyboard.press('Enter')
  await expect(page.locator('.facts')).toContainText('Impôt retenu')
  await expect(page.locator('.facts')).toContainText(amount('1,80 USD'))

  // More than held: refused, and said.
  await page.getByRole('link', { name: 'Saisir un mouvement' }).click()
  await expect(page.getByLabel('Quantité')).toBeFocused()
  await page.getByLabel('Mouvement').selectOption({ label: 'Vente' })
  await page.getByLabel('Quantité').fill('4')
  await page.getByLabel('Produit avant frais (USD)').fill('400')
  await page.keyboard.press('Enter')
  await expect(page.getByText('plus de vendu ou de sorti que détenu')).toBeVisible()
  await page.getByRole('link', { name: 'Annuler' }).click()

  await page.getByLabel('Cours (USD)').fill('120,5')
  await button(page, 'Enregistrer le cours').click()
  await expect(page.locator('.hero-figure')).toContainText(amount('361,50 USD'))
  await check(page, 'holding')

  await page.goto(`/accounts/${id}`)
  // 5000 - 250 - 50 + 10.20
  await expect(page.locator('.hero-figure')).toContainText(amount('4 710,20 USD'))
  await expect(page.locator('.positions-value')).toContainText(amount('361,50 USD'))
  await check(page, 'account')
  await page.goto('/accounts')
  await expect(page.locator('.totals')).toContainText(amount('5 071,70 USD'))
  await check(page, 'accounts')

  // The money of a movement leads back to it, and is not changed on its own.
  await page.goto('/operations')
  await page.getByRole('link', { name: /Dividende · Société Exemple/ }).click()
  await expect(page.getByRole('link', { name: 'Voir le mouvement' })).toBeVisible()
  await expect(button(page, 'Supprimer')).toHaveCount(0)
  await check(page, 'operation')
  await page.getByRole('link', { name: 'Voir le mouvement' }).click()
  await button(page, 'Supprimer').click()
  await expect(title(page, 'Société Exemple')).toBeVisible()
  await expect(page.locator('.facts')).not.toContainText('Impôt retenu')
  await button(page, 'Défaire').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect(page.locator('.facts')).toContainText('Impôt retenu')

  const list = await call<{ accounts: { id: string; balance: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  expect(list.accounts.find((a) => a.id === id)!.balance.amount).toBe('4710.20')
})

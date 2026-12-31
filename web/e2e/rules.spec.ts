// A rule made from an operation, and categories suggested by a false AI service, at the width of a phone.
import type { Page } from '@playwright/test'
import { account, accessible, call, categories, day, operation, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { button, expect, suggesting as test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shot = (name: string) => `${process.env.TALENT_SHOTS ?? 'test-results'}/${name}.png`

/** The accessibility check looks at two widths: back to that of the phone for what follows. */
const phone = async (page: Page, screen: string) => {
  await accessible(page, screen)
  await page.setViewportSize({ width: 390, height: 844 })
}

test('makes a rule from an operation, sees what it changes, lists it', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const filed = await categories(page, space)
  const one = await operation(page, space, courant, '-12.00', 'CHF', { payee: 'Kiosque Exemple', category: filed['Loisirs'], date: day(-2) })
  await operation(page, space, courant, '-8.50', 'CHF', { payee: 'Kiosque Exemple', date: day(-9) })

  await page.goto(`/operations/${one.id}`)
  await button(page, 'Toujours faire ainsi pour ce libellé').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Le libellé contient')).toHaveValue('Kiosque Exemple')
  // The usual gesture is the text and the category: the rest is closed.
  await expect(dialog.getByLabel('Compte')).toBeHidden()
  await page.screenshot({ path: shot('1-rule-form') })
  await dialog.getByText('Plus de détails').click()
  await dialog.getByLabel('Montant à partir de (CHF)').fill('5')
  await page.screenshot({ path: shot('1b-rule-form-details') })
  await phone(page, 'rule form')
  await button(page, 'Voir ce qui change').click()
  await expect(dialog.getByRole('status')).toHaveText('1 opération existante changerait :')
  await expect(dialog).toContainText('Sans catégorie → Loisirs')
  await page.screenshot({ path: shot('2-rule-preview') })
  await phone(page, 'rule preview')
  await button(page, 'Enregistrer et changer 1 opération').click()
  await expect(page.getByText('Règle enregistrée, 1 opération changée.')).toBeVisible()

  await page.goto('/settings/known-names')
  await expect(page.getByRole('button', { name: /Kiosque Exemple/ }).first()).toBeVisible()
  await page.screenshot({ path: shot('3-rule-list'), fullPage: true })
  await phone(page, 'rule list')
  await page.getByRole('button', { name: /^Kiosque Exemple Dépense/ }).click()
  await dialog.getByText('Plus de détails').click()
  await expect(dialog.getByLabel('Montant à partir de (CHF)')).toHaveValue('5,00')
  await button(page, 'Annuler').click()
  await button(page, 'Supprimer la règle « Kiosque Exemple »').click()
  await expect(page.getByText(/^Aucune règle/)).toBeVisible()
})

test('suggests categories for merchants alone, and accepts them as known names', async ({ page, server, asked, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban,
    opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2020-01-01',
  })
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles(
    camt('releve.xml', iban, [[3, '-62.40', 'PMT CARTE Boulangerie Modele'], [2, '-34.00', 'PMT CARTE Cinema Modele'], [2, '-15.00', 'PMT CARTE Jean Modele']], '1000.00'),
  )
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByText(/le nom des commerçants payés par carte \(2\)/)).toBeVisible()
  expect(asked).toHaveLength(0)
  await expect(page.getByText(/Un commerce peut porter le nom de son propriétaire/)).toBeVisible()
  await page.screenshot({ path: shot('4-import-before'), fullPage: true })
  await phone(page, 'preview before')
  await button(page, 'Proposer des catégories').click()
  await expect(page.getByLabel(/^Proposé pour/)).toHaveCount(2)
  expect(asked).toHaveLength(1)
  expect(asked[0]).not.toMatch(/62\.40|34\.00|Jean|Courant|CH93/)
  await page.screenshot({ path: shot('5-import-suggested'), fullPage: true })
  await phone(page, 'preview suggested')
  await button(page, 'Accepter pour Cinema Modele').click()
  await expect(page.getByRole('button', { name: /^Cinema Modele/ })).toContainText('Loisirs')
  // Changed on the spot, then accepted.
  await page.getByLabel('Proposé pour Boulangerie Modele').selectOption({ label: 'Courses' })
  await button(page, 'Accepter pour Boulangerie Modele').click()
  await expect(page.getByRole('button', { name: /^Boulangerie Modele/ })).toContainText('Courses')
  await page.screenshot({ path: shot('6-import-accepted'), fullPage: true })
  const names = await call<{ labels: { label: string }[] }>(page, 'GET', `/spaces/${space}/known-labels`)
  expect(names.labels.map((l) => l.label.toLowerCase()).sort()).toEqual(['boulangerie modele', 'cinema modele'])
})

// The helpers register in French; the screen is then read in English.
test('says in English what is sent', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Current', type: 'current', currency: 'CHF', iban,
    opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2020-01-01',
  })
  await page.evaluate(() => localStorage.setItem('talent.language', 'en'))
  await page.goto('/import')
  await page.locator('input[type=file]').setInputFiles(camt('statement.xml', iban, [[2, '-34.00', 'PMT CARTE Bakery Sample Cafe']], '1000.00'))
  await expect(page.getByText(/names of the merchants paid by card \(1\)/)).toBeVisible()
  await button(page, 'Suggest categories').click()
  await expect(page.getByLabel(/^Suggested for/)).toBeVisible()
  await page.screenshot({ path: shot('7-english-suggested'), fullPage: true })
  await phone(page, 'preview in English')
})

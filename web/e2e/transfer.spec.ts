import type { Page } from '@playwright/test'
import { accessible, account, call, categories, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Op = { account_id: string; amount: { amount: string; currency: string }; splits: { kind: string; category_id?: string; amount: { amount: string } }[] }

const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations
const amount = (text: string) => new RegExp(text.replace(/\+/g, '\\+').replace(/ /g, '\\s'))
const preview = (page: Page) => page.locator('.written li')
const save = (page: Page) => button(page, 'Enregistrer le virement')

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const epargne = (await account(page, space, 'Épargne', 'CHF', '250', 'savings')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '0')).id
  await page.evaluate((id) => localStorage.setItem('talent.account', id), courant)
  return { space, courant, epargne, euros, c: await categories(page, space) }
}

async function open(page: Page) {
  await page.goto('/operations/new')
  await page.getByRole('radio', { name: 'Virement' }).check({ force: true })
}

test('one currency, with a fee', async ({ page, server, authenticator: _ }) => {
  const { space, courant, epargne, c } = await books(page, server)
  await open(page)
  await page.getByLabel('Depuis').selectOption(courant)
  await page.getByLabel('Vers').selectOption(epargne)
  await page.getByLabel('Montant envoyé').fill('500')
  await page.getByLabel('Frais', { exact: true }).fill('2,50')
  await expect(page.getByLabel('Catégorie des frais')).toHaveValue(c['Frais bancaires'])
  await expect(page.getByLabel('Montant reçu')).toHaveCount(0)
  await expect(preview(page)).toHaveText([amount('Courant.*−500,00 CHF.*frais.*2,50 CHF.*Frais bancaires'), amount('Épargne.*+497,50 CHF')])
  await save(page).click()
  await expect(page.getByText('Virement enregistré : 500,00')).toBeVisible()
  const ops = await entered(page, space)
  expect(ops.map((o) => [o.account_id, o.amount.amount]).sort()).toEqual([[courant, '-500.00'], [epargne, '497.50']].sort())
  expect(ops.find((o) => o.account_id === courant)!.splits.find((s) => s.kind === 'category')!.category_id).toBe(c['Frais bancaires'])
})

test('two currencies', async ({ page, server, authenticator: _ }) => {
  const { space, courant, euros } = await books(page, server)
  await open(page)
  await page.getByLabel('Vers').selectOption(euros)
  await page.getByLabel('Montant envoyé').fill('500')
  await page.getByLabel('Frais', { exact: true }).fill('2,50')
  await save(page).click()
  await expect(page.getByText('Saisissez le montant reçu.')).toBeVisible()
  await page.getByLabel('Montant reçu').fill('532,10')
  const rate = page.locator('.ratebox')
  await expect(rate).toContainText('1 CHF = 1,0695 EUR')
  await expect(rate).toContainText(amount('532,10 EUR reçus ÷ 497,50 CHF convertis'))
  await expect(preview(page)).toHaveText([amount('Courant.*−500,00 CHF'), amount('Euros.*+532,10 EUR')])
  await save(page).click()
  await expect(page.getByText('Virement enregistré')).toBeVisible()
  expect((await entered(page, space)).map((o) => [o.account_id, o.amount.currency, o.amount.amount]).sort()).toEqual(
    [[courant, 'CHF', '-500.00'], [euros, 'EUR', '532.10']].sort(),
  )
})

test('an empty amount is asked for', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await open(page)
  await save(page).click()
  await expect(page.getByText('Saisissez un montant.')).toBeVisible()
  await expect(page.getByLabel('Montant envoyé')).toBeFocused()
  expect(await entered(page, space)).toEqual([])
})

test('never the same account twice', async ({ page, server, authenticator: _ }) => {
  const { courant, epargne } = await books(page, server)
  await open(page)
  await page.getByLabel('Depuis').selectOption(courant)
  await page.getByLabel('Vers').selectOption(epargne)
  await page.getByLabel('Depuis').selectOption(epargne)
  await expect(page.getByLabel('Vers')).toHaveValue(courant)
})

test('from the closing of an account', async ({ page, server, authenticator: _ }) => {
  const { epargne } = await books(page, server)
  await page.goto(`/accounts/${epargne}`)
  await button(page, 'Clôturer').click()
  await page.getByRole('link', { name: 'Faire un virement' }).click()
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Virement' })).toBeChecked()
  await expect(page.getByLabel('Depuis')).toHaveValue(epargne)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('250,00')
  await save(page).click()
  // Back on the account, now empty.
  await expect(title(page, 'Épargne')).toBeVisible()
  await expect(page.locator('.hero-figure')).toContainText(amount('0,00 CHF'))
})

test('accessibility', async ({ page, server, authenticator: _ }) => {
  const { euros } = await books(page, server)
  await open(page)
  await accessible(page, 'transfer')
  await page.getByLabel('Vers').selectOption(euros)
  await page.getByLabel('Montant envoyé').fill('500')
  await page.getByLabel('Montant reçu').fill('532,10')
  await accessible(page, 'exchange')
})

// What a line says of reports and budgets is kept by the screens that write it again, and the budget
// screens cope with an ended line and an account that changed currency.
import type { Page } from '@playwright/test'
import { account, call, categories, day, operation, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Split = { kind: string; excluded?: boolean; budget_shift?: number; category_id?: string; amount: { amount: string } }
const splits = async (page: Page, space: string, id: string) =>
  (await call<{ splits: Split[] }>(page, 'GET', `/spaces/${space}/operations/${id}`)).splits
const chf = (amount: string) => ({ amount, currency: 'CHF' })

const marked = (page: Page, space: string, accountId: string, amount: string, payee: string, date = day()) =>
  call<{ id: string }>(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id: accountId,
    amount: chf(amount),
    operated_on: date,
    payee,
    splits: [{ category_id: null, amount: chf(amount), excluded: true }],
  })

test('splitting an excluded operation keeps it out', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '100')).id
  const op = await marked(page, space, courant, '-60', 'Marché')
  await page.goto(`/operations/${op.id}/edit`)
  await button(page, 'Répartir Une seule catégorie').click()
  const parts = page.locator('.split input[inputmode]')
  await parts.first().fill('40')
  await parts.nth(1).fill('20')
  await button(page, 'Enregistrer').click()
  await expect.poll(async () => (await splits(page, space, op.id)).length).toBe(2)
  expect((await splits(page, space, op.id)).map((s) => s.excluded)).toEqual([true, true])
})

test('correcting an excluded operation to the amount of the bank keeps it out', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (
    await call(page, 'POST', `/spaces/${space}/accounts`, {
      name: 'Courant', type: 'current', currency: 'CHF', iban, opening_balance: chf('1000'), opening_date: '2020-01-01',
    })
  ).id
  // A bank line that nothing holds: imported, detached, deleted.
  const file = camt('file', iban, [[2, '-61.00', 'Epicerie du Coin']])
  await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64') })
  const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
  await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
  const [imported] = (await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations?account=${courant}`)).operations
  const detached = await call<{ version: number }>(page, 'POST', `/spaces/${space}/operations/${imported.id}/detach`, { version: imported.version })
  await call(page, 'DELETE', `/spaces/${space}/operations/${imported.id}`, { version: detached.version })
  const op = await marked(page, space, courant, '-60', 'Courses', day(-2))

  await page.goto(`/accounts/${courant}/lines`)
  await page.getByRole('link', { name: /^Relier : Epicerie/ }).click()
  await page.getByRole('checkbox', { name: /Courses/ }).check()
  await page.getByLabel('Corriger l’opération au montant de la banque').check()
  await button(page, 'Relier à la banque').click()
  await expect(title(page, 'Lignes à relier')).toBeVisible()
  expect((await splits(page, space, op.id)).map((s) => [s.amount.amount, s.excluded])).toEqual([['-61.00', true]])
})

test('an ended line takes no amount, and an account of another currency blocks nothing', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '100')).id
  const autre = (await account(page, space, 'Autre', 'CHF', '100')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-10', 'CHF', { category: c['Restaurants'] })
  const line = { side: 'spent', amount: chf('50'), every: 1, unit: 'month', starts_on: '2020-01-01' }
  const budget = await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant, autre],
    lines: [{ ...line, category_id: c['Restaurants'], ends_on: '2020-03-31' }, { ...line, category_id: c['Alimentation'] }],
  })
  await call(page, 'POST', `/spaces/${space}/goals`, { name: 'Vacances', account_id: autre, target: chf('500') })
  await call(page, 'PATCH', `/spaces/${space}/accounts/${autre}`, { currency: 'EUR' })

  await page.goto(`/budgets/${budget.id}`)
  const card = (name: string) => page.getByRole('group', { name, exact: true })
  await expect(card('Alimentation').getByLabel('Montant')).toBeVisible()
  await expect(card('Restaurants').getByLabel('Montant')).toHaveCount(0)
  await page.getByLabel('Nom', { exact: true }).fill('Maison')
  await page.locator('form').first().getByRole('button', { name: 'Enregistrer' }).click()
  await expect(title(page, 'Maison')).toBeVisible()

  await page.goto('/budgets')
  await page.getByRole('link', { name: /^Vacances/ }).click()
  await button(page, 'Supprimer l’objectif').click()
  await expect(title(page, 'Budgets')).toBeVisible()
  await expect(page.getByRole('link', { name: /^Vacances/ })).toHaveCount(0)
})

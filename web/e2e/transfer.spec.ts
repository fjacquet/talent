import type { Page } from '@playwright/test'
import { account, call, categories, day, member, share, spaceId, start } from './app'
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
  await expect(page.getByLabel('Catégorie des frais')).toHaveValue(c['Frais Bancaires'])
  await expect(page.getByLabel('Montant reçu')).toHaveCount(0)
  await expect(preview(page)).toHaveText([amount('Courant.*−500,00 CHF.*frais.*2,50 CHF.*Frais Bancaires'), amount('Épargne.*+497,50 CHF')])
  await save(page).click()
  await expect(page.getByText('Virement enregistré : 500,00')).toBeVisible()
  const ops = await entered(page, space)
  expect(ops.map((o) => [o.account_id, o.amount.amount]).sort()).toEqual([[courant, '-500.00'], [epargne, '497.50']].sort())
  expect(ops.find((o) => o.account_id === courant)!.splits.find((s) => s.kind === 'category')!.category_id).toBe(c['Frais Bancaires'])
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
  await page.goto(`/accounts/${epargne}/edit`)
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

test('a debt is filled from an account of its currency', async ({ page, server, authenticator: _ }) => {
  const { space, courant, euros } = await books(page, server)
  const card = (await account(page, space, 'Carte', 'CHF', '-120', 'card')).id
  // The last used account is of another currency.
  await page.evaluate((id) => localStorage.setItem('talent.account', id), euros)
  await page.goto(`/operations/new?empty=${card}`)
  await expect(page.getByLabel('Vers')).toHaveValue(card)
  await expect(page.getByLabel('Depuis')).toHaveValue(courant)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('120,00')
  await expect(page.getByLabel(/Montant reçu/)).toHaveCount(0)
})

test('a debt without a source in its currency is what must arrive', async ({ page, server, authenticator: _ }) => {
  const { space, euros } = await books(page, server)
  const card = (await account(page, space, 'Carte dollars', 'USD', '-120', 'card')).id
  await page.goto(`/operations/new?empty=${card}`)
  await expect(page.getByLabel('Vers')).toHaveValue(card)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('')
  await expect(page.getByLabel('Montant reçu (USD)')).toHaveValue('120,00')
  // In another currency the figure means nothing.
  await page.getByLabel('Vers').selectOption(euros)
  await expect(page.getByLabel('Montant reçu (EUR)')).toHaveValue('')
})

test('refused fields say why and take the focus', async ({ page, server, authenticator: _ }) => {
  const { euros } = await books(page, server)
  await open(page)
  await page.getByLabel('Vers').selectOption(euros)
  const sent = page.getByLabel('Montant envoyé')
  await sent.fill('-5')
  await expect(page.getByRole('alert')).toHaveText('Saisissez le montant sans signe.')
  await sent.fill('500')
  const received = page.getByLabel('Montant reçu (EUR)')
  await save(page).click()
  await expect(received).toBeFocused()
  await expect(received).toHaveAccessibleDescription('Saisissez le montant reçu.')
  await received.fill('-5')
  await expect(received).toHaveAccessibleDescription('Saisissez le montant sans signe.')
  await received.fill('530')
  const fee = page.getByLabel('Frais', { exact: true })
  await fee.fill('-1')
  await expect(fee).toHaveAccessibleDescription('Saisissez le montant sans signe.')
  await save(page).click()
  await expect(fee).toBeFocused()
})

test('with one account the button says why', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await account(page, await spaceId(page), 'Seul', 'CHF', '10')
  await open(page)
  await expect(save(page)).toBeDisabled()
  await expect(save(page)).toHaveAccessibleDescription('Il faut deux comptes que vous pouvez modifier pour faire un virement.')
})

test('correct an exchange from either side', async ({ page, server, authenticator: _ }) => {
  const { space, courant, euros } = await books(page, server)
  const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    ...ids, from: courant, to: euros, sent: { amount: '500', currency: 'CHF' }, received: { amount: '532.10', currency: 'EUR' }, date: day(),
  })
  const amounts = async () => (await entered(page, space)).map((o) => [o.account_id, o.amount.amount]).sort()

  await page.goto(`/operations/${ids.out_id}/edit`)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('500,00')
  await expect(page.getByLabel('Montant reçu')).toHaveValue('532,10')
  await page.getByLabel('Montant envoyé').fill('510')
  await page.getByLabel('Frais', { exact: true }).fill('2')
  await expect(preview(page)).toHaveText([amount('Courant.*−510,00 CHF'), amount('Euros.*+532,10 EUR')])
  await button(page, 'Enregistrer').click()
  await expect(page.locator('.toast')).toContainText('Enregistré')
  expect(await amounts()).toEqual([[courant, '-510.00'], [euros, '532.10']].sort())

  await page.goto(`/operations/${ids.in_id}/edit`)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('510,00')
  await expect(page.getByLabel('Frais', { exact: true })).toHaveValue('2,00')
  await page.getByLabel('Montant reçu').fill('540')
  await expect(preview(page)).toHaveText([amount('Courant.*−510,00 CHF'), amount('Euros.*+540,00 EUR')])
  await button(page, 'Enregistrer').click()
  await expect(page.locator('.toast')).toContainText('Enregistré')
  expect(await amounts()).toEqual([[courant, '-510.00'], [euros, '540.00']].sort())
})

test('a side whose other account is not shared', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant, epargne } = await books(page, server)
  const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
  const money = { amount: '40', currency: 'CHF' }
  await call(page, 'POST', `/spaces/${space}/transfers`, { ...ids, from: courant, to: epargne, sent: money, received: money, date: day() })
  const noe = await member(page, server, browser)
  await share(page, space, epargne, noe.id)

  await noe.page.goto(`/operations/${ids.in_id}/edit`)
  const field = noe.page.getByLabel('Montant', { exact: true })
  await expect(field).toHaveValue('40,00')
  await expect(field).not.toBeEditable()
  await expect(noe.page.getByText('Le montant ne peut pas être changé ici')).toBeVisible()
  await noe.page.getByText('Plus de détails').click()
  await noe.page.getByLabel('Note', { exact: true }).fill('reçu')
  await button(noe.page, 'Enregistrer').click()
  await expect(noe.page.locator('.toast')).toContainText('Enregistré')
  await noe.context.close()
})

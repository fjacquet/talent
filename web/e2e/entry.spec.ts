import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, drawnPng, operation, spaceId, start } from './app'
import { button, expect, signIn, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Op = {
  id: string
  account_id: string
  amount: { amount: string }
  operated_on: string
  payee?: string
  payee_id?: string
  note?: string
  logo?: string
  splits: { category_id?: string; amount: { amount: string }; refund: boolean }[]
}

const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations
const amountField = (page: Page) => page.getByLabel('Montant', { exact: true })
const total = (page: Page) => page.locator('.entry-total')
const save = (page: Page) => button(page, 'Enregistrer')
const category = (page: Page, name: string) => page.getByRole('radio', { name, exact: true })
const pick = (page: Page, name: string) => page.locator('.cats label').filter({ hasText: name }).click()
const payee = (page: Page) => page.getByLabel('Chez qui ?')
/** Amounts as read: any kind of space is a space. */
const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s'))

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const commun = (await account(page, space, 'Commun', 'CHF', '500')).id
  return { space, courant, commun, c: await categories(page, space) }
}

async function open(page: Page) {
  await page.goto('/operations/new')
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(amountField(page)).toBeFocused()
}

test('amount field', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await open(page)
  await amountField(page).fill('12,50*3')
  await expect(total(page)).toHaveText(amount('−37,50 CHF'))
  await page.getByRole('radio', { name: 'Revenu' }).check({ force: true })
  await expect(total(page)).toHaveText(amount('+37,50 CHF'))

  await amountField(page).fill('48 EUR')
  await expect(page.getByText('Saisissez seulement un montant, sans la devise.')).toBeVisible()
  await save(page).click()
  await expect(amountField(page)).toHaveValue('48 EUR')
  await expect(amountField(page)).toBeFocused()
  await amountField(page).fill('12,345')
  await expect(page.getByText('CHF a 2 décimales au plus.')).toBeVisible()
  await amountField(page).fill('')
  await save(page).click()
  await expect(page.getByText('Saisissez un montant.')).toBeVisible()
  expect(await entered(page, space)).toEqual([])
})

test.describe('in English', () => {
  test.use({ locale: 'en-GB' })

  test('a thousands comma is refused', async ({ page, server, authenticator: _ }) => {
    // The fixtures sign up in French.
    await page.addInitScript(() => localStorage.getItem('talent.language') ?? localStorage.setItem('talent.language', 'fr'))
    const { space } = await books(page, server)
    await page.evaluate(() => localStorage.setItem('talent.language', 'en'))
    await page.goto('/operations/new')
    await page.getByLabel('Amount', { exact: true }).fill('1,200')
    await expect(page.getByText('CHF has 2 decimals at most.')).toBeVisible()
    await button(page, 'Save').click()
    await expect(title(page, 'New transaction')).toBeVisible()
    expect(await entered(page, space)).toEqual([])
  })
})

test('phone keyboard', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await open(page)
  await expect(amountField(page)).toHaveAttribute('inputmode', 'decimal')
  await expect(page.getByRole('button', { name: /^[0-9]$/ })).toHaveCount(0)
  expect(await amountField(page).evaluate((e) => parseFloat(getComputedStyle(e).fontSize))).toBeGreaterThanOrEqual(16)
  // What matters comes above what the keyboard would hide, and saving stays on screen.
  const top = async (selector: string) => (await page.locator(selector).first().boundingBox())!.y
  expect(await top('.payee')).toBeLessThan(await top('.cats'))
  expect(await top('.cats')).toBeLessThan(await top('.rows'))
  await expect(save(page)).toBeInViewport()
})

test('remainder', async ({ page, server, authenticator: _ }) => {
  const { space, c } = await books(page, server)
  await open(page)
  await amountField(page).fill('100')
  await pick(page, 'Alimentation')
  await button(page, 'Répartir Une seule catégorie').click()
  const rest = page.locator('.rest')
  await expect(rest).toContainText('Reste à répartir')
  await expect(rest).toContainText(amount('100,00 CHF'))
  await expect(save(page)).toBeDisabled()
  await page.getByLabel('Montant 1').fill('60')
  await expect(rest).toContainText(amount('40,00 CHF'))
  await page.getByLabel('Catégorie 2').selectOption({ label: 'Logement' })
  await expect(save(page)).toBeDisabled()
  await button(page, 'Mettre le reste ici : ligne 2').click()
  await expect(page.getByLabel('Montant 2')).toHaveValue('40,00')
  await expect(rest).toContainText('Tout est réparti.')

  // In percentages the same lines are shares.
  await page.getByRole('radio', { name: 'Parts en %' }).check({ force: true })
  await page.getByLabel('Part 1 en %').fill('75')
  await expect(rest).toContainText('25 %')
  await page.getByLabel('Part 2 en %').fill('25')
  await save(page).click()
  await expect(page.getByText('Enregistré : −100,00')).toBeVisible()
  const [op] = await entered(page, space)
  expect(op.splits.map((s) => [s.category_id, s.amount.amount])).toEqual([
    [c['Alimentation'], '-75.00'],
    [c['Logement'], '-25.00'],
  ])
})

test('known payee fills blanks only', async ({ page, server, authenticator: _ }) => {
  const { space, courant, commun, c } = await books(page, server)
  const before = await operation(page, space, commun, '-20', 'CHF', { payee: 'Marché du Pont', category: c['Alimentation'] })
  await call(page, 'PUT', `/spaces/${space}/payees/${before.payee_id}/logo`, { image: drawnPng(64, 64, [200, 80, 20]).toString('base64') })
  await page.evaluate((id) => localStorage.setItem('talent.account', id), courant)

  await open(page)
  const account_ = page.getByLabel('Compte')
  await expect(account_).toHaveValue(courant)
  await payee(page).fill('marché du pont')
  await expect(category(page, 'Alimentation')).toBeChecked()
  await expect(account_).toHaveValue(commun)
  await expect(page.locator('.payee .disc img')).toBeVisible()

  // What was chosen stays.
  await payee(page).fill('')
  await expect(category(page, 'Alimentation')).not.toBeChecked()
  await pick(page, 'Logement')
  await account_.selectOption(courant)
  await payee(page).fill('Mar')
  await button(page, 'Marché du Pont').click()
  await expect(payee(page)).toHaveValue('Marché du Pont')
  await expect(category(page, 'Logement')).toBeChecked()
  await expect(account_).toHaveValue(courant)
})

test('new payee logo', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await open(page)
  await amountField(page).fill('8')
  await payee(page).fill('Atelier Nord')
  await save(page).click()
  // Saved before anything is asked about its logo.
  await expect(page.getByRole('heading', { name: 'Un logo pour « Atelier Nord » ?' })).toBeVisible()
  expect(await entered(page, space)).toHaveLength(1)
  await page.getByLabel('Site du commerçant').fill('logo.invalid')
  await button(page, 'Chercher le logo').click()
  await expect(page.getByText('Aucun logo n’a été trouvé')).toBeVisible()
  await page.locator('input[type=file]').setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: drawnPng(64, 64, [20, 90, 200]) })
  await expect(page.locator('.logo-site .disc img')).toBeVisible()
  expect((await entered(page, space))[0].logo).toBeTruthy()
  await button(page, 'Terminé').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()

  // A known payee without a logo: offered next to it, over the form, and nothing typed is lost.
  await operation(page, space, (await entered(page, space))[0].account_id, '-3', 'CHF', { payee: 'Kiosque' })
  await open(page)
  await amountField(page).fill('5')
  await payee(page).fill('Kiosque')
  await button(page, 'Ajouter un logo').click()
  await expect(page.getByRole('dialog', { name: 'Logo de « Kiosque »' })).toBeVisible()
  await button(page, 'Fermer').click()
  await expect(amountField(page)).toHaveValue('5')
})

test('category picker', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  for (const name of ['Cadeaux', 'Cadeaux', 'Voyages']) await operation(page, space, courant, '-1', 'CHF', { category: c[name] })
  await open(page)
  const discs = page.locator('.cats label')
  await expect(discs).toHaveText(['Cadeaux', 'Voyages', 'Alimentation', 'Logement', 'Transports', 'Santé', 'Assurances'])
  // Income shows its own.
  await page.getByRole('radio', { name: 'Revenu' }).check({ force: true })
  await expect(discs.filter({ hasText: 'Salaire' })).toBeVisible()
  await expect(discs.filter({ hasText: 'Logement' })).toHaveCount(0)
  await page.getByRole('radio', { name: 'Dépense' }).check({ force: true })

  await button(page, 'Autres').click()
  const dialog = page.getByRole('dialog', { name: 'Catégories' })
  await dialog.getByLabel('Chercher').fill('energie')
  await expect(dialog.getByRole('listitem')).toHaveCount(1)
  await page.getByLabel('Chercher').press('Enter')
  await expect(dialog).toHaveCount(0)
  await expect(category(page, 'Énergie et eau')).toBeChecked()
  expect(await entered(page, space)).toHaveLength(3)
})

test('double submit', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await open(page)
  await amountField(page).fill('7')
  await save(page).dblclick()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  expect(await entered(page, space)).toHaveLength(1)

  // The server writes, and both the answer and that of the client's second sending are lost.
  await open(page)
  await amountField(page).fill('9')
  let lost = 2
  await page.route('**/operations', async (route) => {
    if (route.request().method() !== 'POST' || lost-- <= 0) return route.continue()
    await route.fetch()
    await route.abort()
  })
  await save(page).click()
  await expect(page.getByText('Le serveur ne répond pas.')).toBeVisible()
  await expect(amountField(page)).toHaveValue('9')
  await save(page).click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  expect((await entered(page, space)).map((o) => o.amount.amount).sort()).toEqual(['-7.00', '-9.00'])
})

test('session expired keeps the form', async ({ page, server, authenticator: _ }) => {
  const { space, c } = await books(page, server)
  await open(page)
  await amountField(page).fill('12,30')
  await payee(page).fill('Kiosque')
  await pick(page, 'Santé')
  await page.context().clearCookies()
  await save(page).click()
  const dialog = page.getByRole('dialog', { name: 'Reconnectez-vous' })
  await expect(dialog).toBeVisible()
  await signIn(page)
  await expect(dialog).toHaveCount(0)
  await expect(amountField(page)).toHaveValue('12,30')
  await expect(payee(page)).toHaveValue('Kiosque')
  await expect(category(page, 'Santé')).toBeChecked()
  await save(page).click()
  await expect(page.getByText('Enregistré : −12,30')).toBeVisible()
  const [op] = await entered(page, space)
  expect([op.payee, op.splits[0].category_id]).toEqual(['Kiosque', c['Santé']])
})

test('after midnight', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  const at = (date: string, time: string) => new Date(`${date}T${time}`)
  await page.clock.setFixedTime(at(day(-1), '23:59:00'))
  await open(page)
  await amountField(page).fill('4')
  await page.clock.setFixedTime(at(day(), '00:02:00'))
  await save(page).click()
  await expect(page.getByText('Enregistré')).toBeVisible()
  expect((await entered(page, space))[0].operated_on).toBe(day(-1))
})

test('date shortcuts and arrows', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await page.clock.setFixedTime(new Date('2026-03-31T12:00:00'))
  await open(page)
  const date = page.getByLabel('Date', { exact: true })
  await expect(date).toHaveValue('31.03.2026')
  await date.fill('1804')
  await date.blur()
  await expect(date).toHaveValue('18.04.2026')
  await date.press('ArrowUp')
  await expect(date).toHaveValue('19.04.2026')
  await date.press('Shift+ArrowDown')
  await expect(date).toHaveValue('19.03.2026')
  await date.fill('45')
  await amountField(page).fill('1')
  await save(page).click()
  await expect(page.getByText('Cette date n’est pas lisible.')).toBeVisible()
})

test('known payee under ten seconds', async ({ page, server, authenticator: _ }) => {
  const { space, commun, c } = await books(page, server)
  await operation(page, space, commun, '-20', 'CHF', { payee: 'Boulangerie', category: c['Alimentation'] })
  await open(page)
  // Four actions: the amount, to the payee, its name, save.
  await page.keyboard.type('14,80')
  await page.keyboard.press('Tab')
  await page.keyboard.type('Boulangerie')
  await expect(category(page, 'Alimentation')).toBeChecked()
  await page.keyboard.press('Enter')
  await expect(page.getByText('Enregistré : −14,80')).toBeVisible()
  const op = (await entered(page, space)).find((o) => o.amount.amount === '-14.80')!
  expect([op.account_id, op.splits[0].category_id]).toEqual([commun, c['Alimentation']])

  // Then another one, or back.
  await button(page, 'Saisir une autre').click()
  await expect(amountField(page)).toHaveValue('')
  await page.getByRole('button', { name: 'Annuler' }).click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
})

test('editing', async ({ page, server, authenticator: _ }) => {
  const { space, courant, commun, c } = await books(page, server)
  const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Kiosque', category: c['Santé'], date: day(-3) })
  await page.goto(`/operations/${op.id}/edit`)
  await expect(title(page, 'Modifier l’opération')).toBeVisible()
  await expect(amountField(page)).toHaveValue('20,00')
  await expect(payee(page)).toHaveValue('Kiosque')
  await expect(category(page, 'Santé')).toBeChecked()
  await amountField(page).fill('25')
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Note').fill('Journal')
  await save(page).click()
  await expect(page.getByText('Enregistré : −25,00')).toBeVisible()
  const [after] = await entered(page, space)
  expect([after.amount.amount, after.note, after.payee, after.operated_on, after.splits[0].category_id]).toEqual([
    '-25.00', 'Journal', 'Kiosque', day(-3), c['Santé'],
  ])

  // A side of a transfer keeps its accounts.
  const money = { amount: '10', currency: 'CHF' }
  const out = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    id: crypto.randomUUID(), out_id: out, in_id: crypto.randomUUID(), from: courant, to: commun, sent: money, received: money, date: day(),
  })
  await page.goto(`/operations/${out}/edit`)
  await expect(page.getByText('Virement vers Commun')).toBeVisible()
  await expect(page.locator('.cats')).toHaveCount(0)
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Note').fill('Courses')
  await save(page).click()
  await expect(page.getByText('Enregistré', { exact: false })).toBeVisible()
  expect((await entered(page, space)).find((o) => o.id === out)!.note).toBe('Courses')
})

test('accessibility', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie', category: c['Alimentation'] })
  await open(page)
  await accessible(page, 'entry')
  await amountField(page).fill('48 EUR')
  await page.getByText('Plus de détails').click()
  await accessible(page, 'entry with an error and details')
  await button(page, 'Autres').click()
  await accessible(page, 'categories')
  await page.keyboard.press('Escape')
  await button(page, 'Répartir Une seule catégorie').click()
  await accessible(page, 'split')
  for (const target of await page.locator('.entry :is(button, input:not([type=radio]), select, summary)').all()) {
    const box = await target.boundingBox()
    if (box) expect(box.height, await target.evaluate((e) => e.outerHTML.slice(0, 120))).toBeGreaterThanOrEqual(43.5)
  }
  await amountField(page).fill('5')
  await payee(page).fill('Nouveau')
  await button(page, 'Une seule catégorie').click()
  await save(page).click()
  await expect(page.getByRole('heading', { name: 'Un logo pour « Nouveau » ?' })).toBeVisible()
  await accessible(page, 'after saving')
})

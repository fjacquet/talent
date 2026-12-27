import type { Browser, Page } from '@playwright/test'
import { account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Op = { id: string; version: number; amount: { amount: string }; note?: string; splits: { category_id?: string }[] }
const get = (page: Page, space: string, id: string) => call<Op>(page, 'GET', `/spaces/${space}/operations/${id}`)
const patch = (page: Page, space: string, id: string, data: object) => call<Op>(page, 'PATCH', `/spaces/${space}/operations/${id}`, data)
const dialog = (page: Page) => page.getByRole('dialog')
const chf = (amount: string) => ({ amount, currency: 'CHF' })
const amountField = (page: Page) => page.getByLabel('Montant', { exact: true })
const note = (page: Page) => page.getByLabel('Note', { exact: true })
const group = (page: Page, name: string) => dialog(page).getByRole('group', { name, exact: true })
const choose = (page: Page, name: string, who: string) => group(page, name).locator('label').filter({ hasText: who }).click()
const toast = (page: Page) => page.locator('.toast')

async function books(page: Page, server: Server, browser: Browser) {
  await start(page, server)
  const space = await spaceId(page)
  const commun = (await account(page, space, 'Commun', 'CHF', '1000')).id
  const c = await categories(page, space)
  const noe = await member(page, server, browser)
  await share(page, space, commun, noe.id)
  return { space, commun, c, noe }
}

async function edit(page: Page, id: string) {
  await page.goto(`/operations/${id}/edit`)
  await expect(title(page, 'Modifier l’opération')).toBeVisible()
  await page.getByText('Plus de détails').click()
}

test('two devices', async ({ page, server, browser, authenticator: _ }) => {
  const { space, commun, c, noe } = await books(page, server, browser)
  const op = await operation(page, space, commun, '-90', 'CHF', { payee: 'Services du Lac', category: c['Énergie et eau'] })

  // The same change made on both: done, without a question.
  await edit(page, op.id)
  await patch(noe.page, space, op.id, { version: 1, note: 'Acompte' })
  await note(page).fill('Acompte')
  await button(page, 'Enregistrer').click()
  await expect(toast(page)).toContainText('Enregistré')
  await expect(dialog(page)).toHaveCount(0)

  await edit(page, op.id)
  await patch(noe.page, space, op.id, { version: 2, amount: chf('-94.70'), note: 'Acompte du 4e trimestre' })
  await amountField(page).fill('97,40')
  await page.locator('.cats label').filter({ hasText: 'Logement' }).click()
  await note(page).fill('Acompte et frais de rappel')
  await button(page, 'Enregistrer').click()

  await expect(dialog(page)).toHaveAccessibleName('Noé a modifié cette opération pendant que vous la modifiiez')
  await expect(group(page, 'Montant et catégorie')).toContainText(/Enregistrée par Noé\s*−94,70\sCHF.*Énergie/)
  await expect(group(page, 'Montant et catégorie')).toContainText(/Votre version\s*−97,40\sCHF.*Logement/)
  await expect(group(page, 'Note')).toContainText('Acompte du 4e trimestre')
  await expect(group(page, 'Note')).toContainText('Acompte et frais de rappel')
  await expect(dialog(page)).toContainText('Identique dans les deux')
  await expect(dialog(page)).toContainText('Services du Lac')
  await expect(dialog(page)).toContainText('Commun')
  await expect(dialog(page)).toContainText('2 choix à faire')
  await expect(button(page, 'Enregistrer mon choix')).toBeDisabled()

  // Escape closes the question and keeps what was typed.
  await page.keyboard.press('Escape')
  await expect(amountField(page)).toHaveValue('97,40')
  await expect(note(page)).toHaveValue('Acompte et frais de rappel')
  await button(page, 'Enregistrer').click()

  await choose(page, 'Montant et catégorie', 'Enregistrée par Noé')
  await choose(page, 'Note', 'Votre version')
  await button(page, 'Enregistrer mon choix').click()
  await expect(dialog(page)).toHaveCount(0)
  await expect(toast(page)).toContainText('Enregistré')
  const now = await get(page, space, op.id)
  expect([now.amount.amount, now.note, now.splits[0].category_id]).toEqual(['-94.70', 'Acompte et frais de rappel', c['Énergie et eau']])
  await noe.context.close()
})

test('what only one of the two changed is kept without a question', async ({ page, server, browser, authenticator: _ }) => {
  const { space, commun, noe } = await books(page, server, browser)
  const op = await operation(page, space, commun, '-90', 'CHF', { payee: 'Services' })
  await edit(page, op.id)
  await patch(noe.page, space, op.id, { version: 1, amount: chf('-95') })
  await note(page).fill('à moi')
  await button(page, 'Enregistrer').click()
  await expect(toast(page)).toContainText('Enregistré')
  const now = await get(page, space, op.id)
  expect([now.amount.amount, now.note]).toEqual(['-95.00', 'à moi'])
  await noe.context.close()
})

test('deleted or out of reach meanwhile', async ({ page, server, browser, authenticator: _ }) => {
  const { space, commun, noe } = await books(page, server, browser)
  const op = await operation(page, space, commun, '-12', 'CHF', { payee: 'Kiosque' })
  await edit(page, op.id)
  await call(noe.page, 'DELETE', `/spaces/${space}/operations/${op.id}`, { version: 1 })
  await note(page).fill('gardée')
  await button(page, 'Enregistrer').click()
  await expect(dialog(page)).toHaveAccessibleName('Cette opération a été supprimée pendant que vous la modifiiez')
  await button(page, 'Revenir à ma saisie').click()
  await expect(note(page)).toHaveValue('gardée')
  await button(page, 'Enregistrer').click()
  await button(page, 'Enregistrer comme nouvelle opération').click()
  await expect(toast(page)).toContainText('Enregistré')
  const [saved] = (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations
  expect([saved.note, saved.amount.amount, saved.id === op.id]).toEqual(['gardée', '-12.00', false])

  // Somebody else loses the right while typing: the form stays.
  await edit(noe.page, saved.id)
  await note(noe.page).fill('de Noé')
  await share(page, space, commun, noe.id, 'none')
  await button(noe.page, 'Enregistrer').click()
  await expect(dialog(noe.page)).toHaveAccessibleName('Vous n’avez plus accès à cette opération')
  await button(noe.page, 'Revenir à ma saisie').click()
  await expect(note(noe.page)).toHaveValue('de Noé')
  await noe.context.close()
})

test('transfer conflict', async ({ page, server, browser, authenticator: _ }) => {
  const { space, commun, noe } = await books(page, server, browser)
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
  await share(page, space, epargne, noe.id)
  const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
  await call(page, 'POST', `/spaces/${space}/transfers`, { ...ids, from: commun, to: epargne, sent: chf('50'), received: chf('50'), date: day() })

  await page.goto(`/operations/${ids.out_id}/edit`)
  await expect(page.getByLabel('Montant envoyé')).toHaveValue('50,00')
  await call(noe.page, 'PATCH', `/spaces/${space}/transfers/${ids.id}`, { out_version: 1, in_version: 1, sent: chf('60'), received: chf('60') })
  await page.getByLabel('Montant envoyé').fill('70')
  await button(page, 'Enregistrer').click()
  await expect(dialog(page)).toContainText(/Enregistrée par Noé.*60,00\sCHF/)
  await expect(dialog(page)).toContainText(/Votre version.*70,00\sCHF/)
  await choose(page, 'Montants', 'Votre version')
  await button(page, 'Enregistrer mon choix').click()
  await expect(dialog(page)).toHaveCount(0)
  await expect(toast(page)).toContainText('Enregistré')
  expect((await get(page, space, ids.out_id)).amount.amount).toBe('-70.00')
  expect((await get(page, space, ids.in_id)).amount.amount).toBe('70.00')
  await noe.context.close()
})

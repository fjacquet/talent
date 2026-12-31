import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, entered, operation, spaceId, start } from './app'
import { button, expect, test, title, toScreen } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const c = await categories(page, space)
  for (const [payee, amount] of [['Peintre', '-800'], ['Carrelage', '-400'], ['Boulanger', '-5']]) {
    await operation(page, space, courant, amount, 'CHF', { payee })
  }
  return { space, c }
}

const box = (page: Page, name: string) => page.getByRole('checkbox', { name: new RegExp(name) })
const bar = (page: Page) => page.getByRole('region', { name: 'Opérations choisies' })

test('a project is made and filled with operations already there, in one action', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await toScreen(page, '/projects')
  await expect(title(page, 'Projets')).toBeVisible()
  await button(page, 'Nouveau projet').click()
  await page.getByLabel('Nom').fill('Salle de bains')
  await page.getByLabel('Montant prévu').fill('1000')
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Salle de bains')).toBeVisible()
  await page.getByRole('link', { name: 'Ajouter des opérations' }).click()
  await box(page, 'Peintre').check()
  await box(page, 'Carrelage').check()
  await expect(bar(page)).toContainText('2 choisies')
  await accessible(page, 'choix')
  await page.setViewportSize({ width: 390, height: 844 })
  await bar(page).getByRole('button', { name: 'Projet' }).click()
  await page.getByRole('dialog').getByLabel('Projet').selectOption({ label: 'Salle de bains' })
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('2 opérations changées.')).toBeVisible()
  await expect(bar(page)).toHaveCount(0)
  expect((await entered(page, space)).filter((o) => o.project_id)).toHaveLength(2)

  await toScreen(page, '/projects')
  await expect(page.getByRole('link', { name: /Salle de bains/ })).toContainText('Dépassé de 200,00')
  await page.getByRole('link', { name: /Salle de bains/ }).click()
  await expect(page.getByRole('link', { name: /Peintre/ })).toBeVisible()
  await expect(page.getByRole('link', { name: /Boulanger/ })).toHaveCount(0)
  await accessible(page, 'projet')
  await page.setViewportSize({ width: 390, height: 844 })

  // Its operations stay when it goes.
  await page.getByRole('button', { name: 'Autres actions' }).click()
  await button(page, 'Supprimer').click()
  await button(page, 'Supprimer le projet').click()
  await expect(page.getByText('Aucun projet pour l’instant.')).toBeVisible()
  expect((await entered(page, space)).filter((o) => o.project_id)).toHaveLength(0)
  expect(await entered(page, space)).toHaveLength(3)
})

test('all that a filter shows gets a category at once, and one undo takes it back', async ({ page, server, authenticator: _ }) => {
  const { space, c } = await books(page, server)
  await page.setViewportSize({ width: 1280, height: 900 })
  await toScreen(page, '/operations')
  await button(page, 'Sélectionner').click()
  await bar(page).getByRole('button', { name: 'Tout cocher' }).click()
  await expect(bar(page)).toContainText('3 choisies')
  // A filter starts the choice anew: nothing out of sight is changed.
  await page.getByLabel('Chercher un tiers, une note ou un montant').fill('Boulanger')
  await expect(bar(page)).toContainText('0 choisie')
  await bar(page).getByRole('button', { name: 'Tout cocher' }).click()
  await expect(bar(page)).toContainText('1 choisie')
  await bar(page).getByRole('button', { name: 'Catégorie' }).click()
  await page.getByRole('dialog').getByLabel('Catégorie').selectOption({ label: 'Courses' })
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('1 opération changée.')).toBeVisible()
  const filed = async () => (await entered(page, space)).filter((o) => o.splits[0].category_id === c['Courses']).map((o) => o.payee)
  expect(await filed()).toEqual(['Boulanger'])
  await page.getByRole('status').getByRole('button', { name: 'Défaire' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect.poll(filed).toEqual([])
})

test('names known since the import file what has no category yet, and what is filed otherwise when asked', async ({ page, server, authenticator: _ }) => {
  const { space, c } = await books(page, server)
  const courant = (await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts[0].id
  await operation(page, space, courant, '-60', 'CHF', { payee: 'Plombier', category: c['Courses'] })
  for (const label of ['Carrelage', 'Plombier']) {
    await call(page, 'PUT', `/spaces/${space}/known-labels`, { kind: 'name', sense: 'expense', label, category_id: c['Logement'] })
  }
  await page.setViewportSize({ width: 1280, height: 900 })
  await toScreen(page, '/operations')
  await button(page, 'Sélectionner').click()
  await box(page, 'Carrelage').check()
  await box(page, 'Plombier').check()
  await bar(page).getByRole('button', { name: 'Catégorie' }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Catégorie').selectOption({ label: 'Selon les noms connus' })
  await expect(form).toContainText('1 opération sans catégorie sera classée. 0 inconnue reste telle quelle.')
  await expect(form).toContainText('Plombier : de Courses à Logement, 1 opération')
  await expect(form.getByRole('link', { name: 'Voir les noms à trancher' })).toBeVisible()
  await accessible(page, 'noms connus')
  const refile = form.getByRole('checkbox', { name: 'Changer aussi celle classée autrement (1)' })
  await expect(refile).not.toBeChecked()
  await refile.check()
  await form.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('2 opérations changées.')).toBeVisible()
  const filed = (await entered(page, space)).filter((o) => o.splits[0].category_id === c['Logement']).map((o) => o.payee)
  expect(filed.sort()).toEqual(['Carrelage', 'Plombier'])
})

test('ticked expenses become transfers to another account, and one undo takes them back', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await account(page, space, 'Pilier', 'CHF', '0')
  await page.setViewportSize({ width: 1280, height: 900 })
  await toScreen(page, '/operations')
  await button(page, 'Sélectionner').click()
  await box(page, 'Boulanger').check()
  await expect(bar(page)).toContainText('1 choisie')
  await bar(page).getByRole('button', { name: 'Faire un virement' }).click()
  await page.getByRole('dialog').getByLabel('Autre compte').selectOption({ label: 'Pilier' })
  await accessible(page, 'virement de plusieurs')
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText('1 opération changée.')).toBeVisible()
  const moved = async () => (await entered(page, space)).filter((o) => o.transfer).length
  expect(await moved()).toBe(2)
  await page.getByRole('status').getByRole('button', { name: 'Défaire' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Défaire' }).click()
  await expect.poll(moved).toBe(0)
})

test('an expense is entered in a project, and taken out on its page', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await call(page, 'POST', `/spaces/${space}/projects`, { name: 'Voyage', amount: { amount: '2000', currency: 'CHF' } })
  await toScreen(page, '/operations/new')
  await page.getByLabel('Montant', { exact: true }).fill('60')
  await page.getByLabel('Chez qui ?').fill('Train')
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Projet').selectOption({ label: 'Voyage' })
  await button(page, 'Enregistrer').click()
  const train = async () => (await entered(page, space)).find((o) => o.payee === 'Train')
  await expect.poll(async () => (await train())?.project_id).toBeTruthy()
  await toScreen(page, `/operations/${(await train())!.id}`)
  await expect(page.getByRole('link', { name: 'Voyage' })).toBeVisible()
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Projet').selectOption({ label: 'Aucun projet' })
  await expect.poll(async () => (await train())?.project_id).toBeUndefined()
})

test('a budget says what is fixed, and the forecast how long the money lasts', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '30000')).id
  const c = await categories(page, space)
  const month = (back: number) => {
    const d = new Date(Date.UTC(Number(day(0).slice(0, 4)), Number(day(0).slice(5, 7)) - 1 - back, 1))
    return d.toISOString().slice(0, 10)
  }
  for (let back = 7; back > 0; back--) {
    await operation(page, space, courant, '-2000', 'CHF', { payee: 'Loyer', category: c['Logement'], date: month(back) })
    await operation(page, space, courant, back > 3 ? '-400' : '-500', 'CHF', { payee: 'Marché', category: c['Courses'], date: month(back) })
  }
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Foyer', currency: 'CHF', account_ids: [courant],
    lines: [
      { category_id: c['Logement'], side: 'spent', amount: { amount: '2000', currency: 'CHF' }, every: 1, unit: 'month', starts_on: '2026-01-01' },
      { category_id: c['Courses'], side: 'spent', amount: { amount: '500', currency: 'CHF' }, every: 1, unit: 'month', starts_on: '2026-01-01' },
      { category_id: c['Salaire'], side: 'received', amount: { amount: '5000', currency: 'CHF' }, every: 1, unit: 'month', starts_on: '2026-01-01' },
    ],
  })
  await toScreen(page, '/budgets')
  const committed = page.locator('.committed')
  await expect(committed).toContainText(/Fixe\s*40\s*%/)
  await expect(committed).toContainText(/À ajuster\s*10\s*%/)
  await expect(committed).toContainText(/Reste\s*50\s*%/)
  await accessible(page, 'budget')

  // 30 000 less seven months: 12 900 at hand, 2 442.86 a month, then 2 000.
  await toScreen(page, '/reports/forecast')
  const runway = page.locator('.runway')
  await expect(runway).toContainText('5 mois')
  await runway.getByRole('slider').fill('0')
  await expect(runway).toContainText('6 mois')
  await accessible(page, 'prévision')

  await toScreen(page, '/reports')
  await expect(page.locator('.rising')).toContainText('Courses')
  await expect(page.locator('.rising')).toContainText('+100,00')
  await expect(page.locator('.rising')).not.toContainText('Logement')

  // No longer fixed, the rent is adjustable everywhere.
  await toScreen(page, '/settings/categories')
  await page.getByRole('button', { name: /Logement/ }).first().click()
  await page.getByLabel(/Dépense fixe/).uncheck()
  await button(page, 'Enregistrer').click()
  await toScreen(page, '/budgets')
  await expect(committed).toContainText(/À ajuster\s*50\s*%/)
})

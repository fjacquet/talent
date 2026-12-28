// Merging categories and payees from the settings, and taking it back.
import { accessible, account, call, categories, day, drawnPng, operation, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS

test('payees: search, rename, merge, undo; categories: merge', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const byName = await categories(page, space)
  const [first] = Object.keys(byName)
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Coop', category: byName[first] })
  const other = await operation(page, space, courant, '-30', 'CHF', { payee: 'COOP-2231 MONTREUX', category: byName[first] })
  await operation(page, space, courant, '-8', 'CHF', { payee: 'Boulangerie Exemple' })
  await call(page, 'PUT', `/spaces/${space}/payees/${other.payee_id}/logo`, { image: drawnPng(64, 64, [30, 110, 80]).toString('base64') })
  const check = async (screen: string) => {
    await accessible(page, screen)
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme: 'light' })
    if (shots) await page.screenshot({ path: `${shots}/${screen}.png`, fullPage: true })
  }
  const dialog = page.getByRole('dialog')
  const payees = async () => (await call<{ payees: { name: string }[] }>(page, 'GET', `/spaces/${space}/payees/all`)).payees.map((p) => p.name)

  await page.goto('/settings')
  await page.getByRole('link', { name: 'Tiers', exact: true }).click()
  await expect(title(page, 'Tiers')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Noms semblables' })).toBeVisible()
  await check('payees')
  const search = page.getByRole('searchbox', { name: 'Chercher un tiers' })
  await search.fill('boulang')
  await expect(page.locator('.link-row')).toHaveCount(1)
  await search.fill('')

  await page.getByRole('button', { name: /Boulangerie/ }).click()
  await check('payee')
  await dialog.getByLabel('Nom', { exact: true }).fill('Boulangerie du Coin')
  await dialog.getByRole('button', { name: 'Enregistrer', exact: true }).click()
  await expect(dialog).toHaveCount(0)

  await page.getByRole('button', { name: /MONTREUX/ }).click()
  await dialog.getByRole('button', { name: 'Fusionner avec…' }).click()
  await dialog.getByLabel('Dans').selectOption({ label: 'Coop' })
  await expect(dialog.getByText('1 opération visible, et peut-être d’autres, non visibles.')).toBeVisible()
  await check('merge-payee')
  await dialog.getByRole('button', { name: 'Fusionner', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  expect(await payees()).toEqual(['Boulangerie du Coin', 'Coop'])
  await check('payees-merged')

  await page.getByRole('button', { name: 'Défaire' }).click()
  await expect(dialog.getByText('Fusion du tiers « COOP-2231 MONTREUX » dans « Coop ».')).toBeVisible()
  await check('undo-merge')
  await dialog.getByRole('button', { name: 'Défaire' }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(payees).toHaveLength(3)

  await page.goto('/settings/categories')
  const count = async () => Object.keys(await categories(page, space)).length
  const before = await count()
  await page.getByRole('button', { name: new RegExp(`^${first}`) }).first().click()
  await dialog.getByRole('button', { name: 'Fusionner avec…' }).click()
  await dialog.getByLabel('Dans').selectOption({ index: 1 })
  await expect(dialog.getByText('peut-être d’autres, non visibles', { exact: false })).toBeVisible()
  await check('merge-category')
  await dialog.getByRole('button', { name: 'Fusionner', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  expect(await count()).toBe(before - 1)
})

test('the undo of a merge names a starting category as the screen does', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '0')
  // As a family made in English holds them.
  const made = (name: string) => call(page, 'POST', `/spaces/${space}/categories`, { name, sense: 'expense' })
  const list = await categories(page, space)
  const from = list['Courses'] ?? (await made('Groceries')).id
  if (list['Courses']) await call(page, 'PATCH', `/spaces/${space}/categories/${from}`, { name: 'Groceries' })
  const into = (await made('Divers à part')).id
  await call(page, 'POST', `/spaces/${space}/categories/${from}/merge`, { into })
  await page.goto('/settings')
  // The shortcut answers once the page is there.
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible()
  await page.locator('body').press('z')
  await expect(page.getByRole('dialog').getByText('Fusion de la catégorie « Courses » dans « Divers à part ».')).toBeVisible()
})

test('a merge of categories says what becomes of budget lines', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '0')).id
  const made = async (name: string) => (await call(page, 'POST', `/spaces/${space}/categories`, { name, sense: 'expense' })).id
  const [from, into] = [await made('Pain'), await made('Épicerie')]
  const line = (category_id: string, unit: string) => ({
    category_id,
    side: 'spent',
    amount: { amount: '100', currency: 'CHF' },
    every: 1,
    unit,
    starts_on: day(),
  })
  for (const [name, unit] of [['Ménage', 'month'], ['Année', 'year']]) {
    await call(page, 'POST', `/spaces/${space}/budgets`, {
      name,
      currency: 'CHF',
      account_ids: [courant],
      lines: [line(from, 'month'), line(into, unit)],
    })
  }
  await page.goto('/settings/categories')
  await page.getByRole('button', { name: /^Pain/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Fusionner avec…' }).click()
  await dialog.getByLabel('Dans').selectOption({ label: 'Épicerie' })
  await expect(dialog.getByText('Budget « Ménage » : les montants des deux lignes sont additionnés.')).toBeVisible()
  await expect(dialog.getByText('Budget « Année » : la ligne « Épicerie » reste telle quelle, celle de « Pain » est retirée.')).toBeVisible()
  await accessible(page, 'merge with budget lines')
})

// The page « À faire »: its five steps, the screens that its buttons open, and the way back.
import { accessible, account, call, categories, day, operation, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

test('nothing to do: the page says so and the home page says nothing', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await page.goto('/todo')
  await expect(page.getByRole('heading', { name: 'Vous êtes à jour' })).toBeVisible()
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Votre famille est créée' })).toBeVisible()
  await expect(page.getByRole('link', { name: /à faire/ })).toHaveCount(0)
})

test('the five steps, each button opening its screen and coming back with what is left', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  await call(page, 'PATCH', `/spaces/${space}/accounts/${courant}`, { iban })
  const c = await categories(page, space)

  // A file of forty days ago, on an account that moves each month: stale, and one of its lines detached.
  const before = Array.from({ length: 10 }, (_, i): [number, string, string] => [41 + 30 * (i + 1), '-20.00', 'Boutique'])
  const file = camt('releve', iban, [...before.reverse(), [41, '-20.00', 'Boutique'], [40, '-35.00', 'Atelier']])
  await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64') })
  const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
  await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
  const { operations } = await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations`)
  await call(page, 'POST', `/spaces/${space}/operations/${operations[0].id}/detach`, { version: operations[0].version })

  // Something to check in the last whole month.
  await operation(page, space, courant, '-10', 'CHF', { category: c['Loisirs'], payee: 'Kiosque', date: day(-new Date().getDate()) })

  // A rent never confirmed, and a budget line over.
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(), account_id: courant, amount: { amount: '-1200', currency: 'CHF' }, payee: 'Loyer', every: 1, unit: 'year', start: day(-20),
  })
  await operation(page, space, courant, '-200', 'CHF', { category: c['Restaurants'], payee: 'Brasserie' })
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant],
    lines: [{ category_id: c['Restaurants'], side: 'spent', amount: { amount: '160', currency: 'CHF' }, every: 1, unit: 'month', starts_on: day(), ends_on: null, carry: false }],
  })

  // A transfer planned and never confirmed: two sides, one thing to do.
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0')).id
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(), account_id: courant, to_account_id: epargne, amount: { amount: '100', currency: 'CHF' }, received: { amount: '100', currency: 'CHF' }, every: 1, unit: 'year', start: day(-10),
  })

  await page.goto('/')
  const way = page.getByRole('link', { name: '7 choses à faire' })
  await way.click()
  await expect(title(page, 'À faire')).toBeVisible()
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Importer', 'Classer', 'Vérifier', 'Confirmer', 'Budget'])
  const step = (name: string) => page.getByRole('list', { name })
  await expect(step('Importer')).toContainText(/rien depuis 40\sjours/)
  await expect(step('Classer')).toContainText('12 opérations sans catégorie')
  await expect(step('Vérifier')).toContainText('n’est pas contrôlé')
  await expect(step('Vérifier')).toContainText('1 ligne de banque à relier')
  await expect(step('Confirmer').getByRole('listitem')).toHaveCount(2)
  await expect(step('Confirmer')).toContainText('Loyer · en retard depuis le')
  await expect(step('Confirmer')).toContainText('de Courant vers Épargne · en retard depuis le')
  await expect(step('Budget')).toContainText(/au-dessus de\s40,00\sCHF/)
  await accessible(page, 'todo')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: `${process.env.SHOTS ?? 'test-results'}/todo-390.png`, fullPage: true })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.screenshot({ path: `${process.env.SHOTS ?? 'test-results'}/todo-390-dark.png`, fullPage: true })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.screenshot({ path: `${process.env.SHOTS ?? 'test-results'}/todo-1280.png`, fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })

  // Each button, by the keyboard, then back.
  // By the screen's own link, or by the browser.
  const back = async (own = true) => {
    if (own) await page.getByRole('main').getByRole('link', { name: 'À faire' }).click()
    else await page.goBack()
    await expect(title(page, 'À faire')).toBeVisible()
  }
  const press = async (list: string, name: RegExp) => {
    const link = step(list).getByRole('link', { name })
    await link.focus()
    await page.keyboard.press('Enter')
  }
  await press('Importer', /^Importer/)
  await expect(page).toHaveURL(new RegExp(`/import\\?account=${courant}$`))
  await expect(page.locator('.hero .eyebrow')).toHaveText('Courant')
  await back()
  await press('Classer', /^Classer/)
  await expect(page).toHaveURL(/only=uncategorised/)
  await expect(page.getByRole('region', { name: 'Sélection' })).toContainText('12 opérations')
  await back()
  await press('Vérifier', /^Contrôler/)
  await expect(page).toHaveURL(new RegExp(`/accounts/${courant}/statements`))
  await back()
  await press('Vérifier', /^Relier/)
  await expect(page.getByRole('list', { name: /à relier/i }).getByRole('listitem')).toHaveCount(1)
  await back(false)
  await press('Budget', /^Ajuster/)
  await expect(page).toHaveURL(/\/budgets\//)
  await back()
  await step('Importer').getByRole('link', { name: 'Courant', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/accounts/${courant}$`))
  await back()
  await step('Importer').getByRole('link', { name: 'Courant', exact: true }).click()
  await back(false)

  // What is done leaves the page: the transfer confirmed by one side is confirmed for both.
  for (const name of [/^Voir : Loyer/, /^Voir : de Courant/]) {
    await press('Confirmer', name)
    await page.getByRole('button', { name: 'Confirmer', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Confirmer', exact: true })).toHaveCount(0)
    await back()
  }
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Importer', 'Classer', 'Vérifier', 'Budget'])
})

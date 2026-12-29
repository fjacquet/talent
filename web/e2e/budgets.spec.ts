// A budget made from past months, what its lines count, an excluded line, what the home says of it,
// sharing, and a savings goal.
import { accessible, account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title, toScreen } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
/** A day of the month `back` months ago. */
const monthsAgo = (back: number) => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - back, 1).toLocaleDateString('sv')
}
const shots = process.env.TALENT_SHOTS

test('budget and goal, from the past months to the operations of a line', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  await account(page, space, 'Épargne', 'CHF', '1200', 'savings')
  const c = await categories(page, space)
  for (const back of [1, 2, 3]) {
    await operation(page, space, courant, '-100', 'CHF', { category: c['Alimentation'], date: monthsAgo(back), payee: 'Marché' })
    await operation(page, space, courant, '-60', 'CHF', { category: c['Restaurants'], date: monthsAgo(back) })
  }
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], date: day(), payee: 'Marché' })
  await operation(page, space, courant, '-70', 'CHF', { category: c['Restaurants'], date: day(), payee: 'Brasserie' })
  await operation(page, space, courant, '-15', 'CHF', { category: c['Sport'], date: day() })
  // As the phone shows it: accessible() leaves the width of a computer.
  const shot = async (name: string, width = 390) => {
    await page.setViewportSize({ width, height: 844 })
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true })
  }

  // From the home screen's link, beside the tab of the menu.
  await page.goto('/')
  await page.getByRole('main').getByRole('link', { name: 'Créer un budget' }).click()
  await page.getByLabel('Nom').fill('Ménage')
  await page.getByRole('checkbox', { name: 'Épargne' }).uncheck()
  await button(page, 'Proposer d’après les mois passés').click()
  await expect(page.getByRole('status').filter({ hasText: '3 derniers mois' })).toBeVisible()
  await expect(page.getByRole('group', { name: 'Ligne 1' }).getByLabel('Montant')).toHaveValue('100,00')
  await accessible(page, 'new budget')
  await shot('new-budget')
  await button(page, 'Créer le budget').click()

  const budget = page.getByRole('region', { name: 'Ménage' })
  const line = (name: string) => budget.getByRole('link', { name: new RegExp(`^${name}`) })
  await expect(line('Alimentation')).toContainText(amount('90,00 CHF / 100,00 CHF'))
  await expect(line('Restaurants')).toContainText('Dépassé de')
  await expect(line('Hors budget')).toContainText(amount('15,00 CHF'))
  await accessible(page, 'budgets')
  // The list of the phone: a computer has a table, in budget-table.spec.ts.
  await page.setViewportSize({ width: 390, height: 844 })

  // A line opens what it counts.
  await line('Alimentation').click()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(page.locator('.summary')).toContainText('1 opération')
  await expect(page.locator('.summary')).toContainText(amount('−90,00 CHF'))
  await expect(page.getByRole('button', { name: 'Retirer le filtre : Ligne de budget' })).toBeVisible()

  // Out of reports and budgets, from the detail of the operation.
  await page.getByRole('link', { name: /Marché/ }).first().click()
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Période de budget').selectOption({ label: 'Hors des rapports et des budgets' })
  await expect(page.getByRole('list', { name: 'Catégorie' })).toContainText('Hors rapports et budgets')
  await accessible(page, 'operation options')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/budgets')
  await expect(line('Alimentation')).toContainText(amount('0,00 CHF / 100,00 CHF'))

  // Without a goal yet, the page has the link too: the one of the menu comes first.
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Nouvel objectif' }).first().click()
  await page.getByLabel('Nom').fill('Vacances')
  await page.getByLabel(/^Montant à atteindre/).fill('3000')
  const due = new Date()
  await page.getByLabel('Pour le').fill(new Date(due.getFullYear(), due.getMonth() + 6, due.getDate()).toLocaleDateString('sv'))
  await accessible(page, 'new goal')
  await button(page, 'Enregistrer').click()
  await expect(page.getByRole('list', { name: 'Objectifs d’épargne' }).getByRole('link', { name: /^Vacances/ })).toContainText(amount('300,00 CHF par mois, sur 6 mois'))
  await shot('budgets')

  // The home screen says it too.
  await page.goto('/')
  await expect(page.getByRole('region', { name: 'Mon budget' })).toContainText(/Restaurants : au-dessus de/)
  await accessible(page, 'home with a line over')
  await shot('home')

  // Shared with who reads the account, and gone with the right.
  const other = await member(page, server, browser)
  await share(page, space, courant, other.id, 'read')
  await page.goto('/budgets')
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Modifier', exact: true }).click()
  await page.getByRole('checkbox', { name: 'Noé' }).click()
  await expect(page.getByRole('checkbox', { name: 'Noé' })).toBeChecked()
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
  await accessible(page, 'budget')
  await shot('budget-edit')
  await other.page.goto('/budgets')
  await expect(other.page.getByRole('region', { name: 'Ménage' })).toBeVisible()
  await share(page, space, courant, other.id, 'balance')
  await other.page.reload()
  await expect(other.page.getByText('Aucun budget.')).toBeVisible()
  await other.context.close()

  // On a computer, its own entry.
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/')
  await toScreen(page, '/budgets')
  await expect(title(page, 'Budgets')).toBeVisible()
  await shot('budgets-wide', 1280)
  await page.emulateMedia({ colorScheme: 'dark' })
  await shot('budgets-dark')
})

test('the budget answers first, then asks for the month', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const livret = (await account(page, space, 'Livret', 'CHF', '10000', 'savings')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-10', 'CHF', { category: c['Alimentation'] })
  await operation(page, space, courant, '-95', 'CHF', { category: c['Restaurants'] })
  await operation(page, space, courant, '-60', 'CHF', { category: c['Sport'] })
  const line = (category_id: string) => ({ category_id, side: 'spent', amount: { amount: '100', currency: 'CHF' }, every: 1, unit: 'month', starts_on: day(), ends_on: null, carry: false })
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line(c['Alimentation']), line(c['Restaurants']), line(c['Sport'])],
  })
  const provision = (name: string, due_on: string) =>
    call(page, 'POST', `/spaces/${space}/goals`, { name, account_id: livret, target: { amount: '1200', currency: 'CHF' }, due_on, every_months: 12 })
  await provision('Assurance', day(200))
  await provision('Impôts', day())

  await page.goto('/budgets')
  const main = page.getByRole('main')
  await expect(main.locator('.budget-answer')).toContainText('Dans le budget')
  await expect(main.locator('.budget-answer')).toContainText(amount('165,00 CHF dépensés sur 300,00 CHF'))
  await expect(main.locator('.budget-answer')).toContainText(amount('reste 135,00 CHF'))
  const todo = page.getByRole('region', { name: 'À faire ce mois' })
  await expect(todo.getByRole('button', { name: /^Mettre de côté .* : Assurance/ })).toBeVisible()
  // « Payée » once the bill is due, not before.
  await expect(todo.getByRole('button', { name: 'Payée : Impôts' })).toBeVisible()
  await expect(todo.getByRole('button', { name: 'Payée : Assurance' })).toHaveCount(0)
  // The tightest first.
  const names = page.getByRole('region', { name: 'Ménage' }).locator('li .name')
  await expect(names).toHaveText(['Restaurants', 'Sport', 'Alimentation'])
  const top = async (l: import('@playwright/test').Locator) => (await l.boundingBox())!.y
  expect(await top(todo)).toBeLessThan(await top(names.first()))
  // What is rare waits in the menu.
  await expect(main.getByRole('link', { name: 'Nouveau budget' })).toBeHidden()
  await button(page, 'Autres actions').click()
  await expect(page.getByRole('link', { name: 'Nouveau budget' })).toBeVisible()
  await page.keyboard.press('Escape')
  await accessible(page, 'budget answer')
  await page.emulateMedia({ colorScheme: 'dark' })
  await accessible(page, 'budget answer, dark')
})

// What is still to come stands beside what is spent, and the days of a period that is not the month are said.
test('a budget says what is still planned, on its lines and in their lists', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], payee: 'Marché' })
  await operation(page, space, courant, '-1500', 'CHF', { category: c['Alimentation'], date: day(10), payee: 'Traiteur' })
  await operation(page, space, courant, '-15', 'CHF', { category: c['Sport'], payee: 'Piscine' })
  await operation(page, space, courant, '-20', 'CHF', { category: c['Sport'], date: day(10), payee: 'Stade' })
  // A period from today, so that what is planned in ten days falls in it whatever the date.
  const line = { category_id: c['Alimentation'], side: 'spent', amount: { amount: '1600', currency: 'CHF' }, every: 1, unit: 'month', starts_on: day(), ends_on: null, carry: false }
  await call(page, 'POST', `/spaces/${space}/budgets`, { name: 'Ménage', currency: 'CHF', account_ids: [courant], lines: [line] })

  await page.goto('/budgets')
  const budget = page.getByRole('region', { name: 'Ménage' })
  const food = budget.getByRole('link', { name: /^Alimentation/ })
  const outside = budget.getByRole('link', { name: /^Hors budget/ })
  await expect(food).toContainText(amount('encore prévu 1 500,00 CHF'))
  await expect(outside).toContainText(amount('15,00 CHF'))
  await expect(outside).toContainText(amount('encore prévu 20,00 CHF'))
  // Its dates, unless the period is the month.
  if (!day().endsWith('-01')) await expect(outside).toContainText(/\d{2}\.\d{2}\.\d{4} – \d{2}\.\d{2}\.\d{4}/)
  await accessible(page, 'budgets with planned')
  await page.setViewportSize({ width: 390, height: 844 })
  if (shots) {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.screenshot({ path: `${shots}/budgets-planned.png`, fullPage: true })
  }

  await food.click()
  const planned = page.getByRole('region', { name: 'Encore prévu' })
  await expect(planned).toContainText('Traiteur')
  await expect(planned).not.toContainText('Stade')
  await expect(planned.locator('.values')).toHaveText(amount('−1’500,00 CHF'))
  const spent = page.getByRole('region', { name: 'Total de la sélection' })
  await expect(spent).toContainText('1 opération')
  await expect(spent).toContainText(amount('−90,00 CHF'))
  await accessible(page, 'planned of a line')
  await page.setViewportSize({ width: 390, height: 844 })
  if (shots) {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.screenshot({ path: `${shots}/planned-list.png`, fullPage: true })
  }

  await page.goto('/budgets')
  await outside.click()
  await expect(planned).toContainText('Stade')
  await expect(planned.locator('.values')).toHaveText(amount('−20,00 CHF'))
  await expect(spent).toContainText(amount('−15,00 CHF'))
})

test('what changed on another device is not written over', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const c = await categories(page, space)
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant],
    lines: [{ category_id: c['Alimentation'], side: 'spent', amount: { amount: '100', currency: 'CHF' }, every: 1, unit: 'month', starts_on: day(), ends_on: null, carry: false }],
  })
  type Held = { id: string; lines: { id: string; amount: { amount: string }; carry: boolean }[] }
  const held = async () => (await call<{ budgets: Held[] }>(page, 'GET', `/spaces/${space}/budgets?date=${day()}`)).budgets[0]
  const { id, lines } = await held()
  await page.goto(`/budgets/${id}`)
  const line = page.getByRole('group', { name: 'Alimentation' })
  await expect(line.getByLabel('Montant')).toHaveValue('100,00')

  await call(page, 'PATCH', `/spaces/${space}/budgets/${id}/lines/${lines[0].id}`, { amount: { amount: '150', currency: 'CHF' }, scope: 'all', date: day() })
  // Not read again yet: the carry-over alone is sent, and the new amount then shows.
  await line.getByText('Plus de détails').click()
  await line.getByLabel('Reporter').check()
  await line.getByRole('button', { name: /^Enregistrer/ }).click()
  await expect(line.getByLabel('Montant')).toHaveValue('150,00')
  await line.getByRole('button', { name: /^Enregistrer/ }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
  expect((await held()).lines[0]).toMatchObject({ amount: { amount: '150.00' }, carry: true })
})

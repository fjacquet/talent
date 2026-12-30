// A budget on a computer: the table, the amounts typed with the keyboard alone, and nothing written over.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 1280, height: 900 }, serviceWorkers: 'block' })

const shots = process.env.TALENT_SHOTS
const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
/** The fifth day of the month `back` months ago, or today. */
const monthsAgo = (back: number) => {
  const d = new Date()
  return back ? new Date(d.getFullYear(), d.getMonth() - back, 5).toLocaleDateString('sv') : day()
}
const firstOf = (back: number) => `${monthsAgo(back).slice(0, 8)}01`

type Line = { id: string; category_id?: string; amount: { amount: string } }
type Seen = { id: string; lines: Line[] }

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '20000')).id
  const c = await categories(page, space)
  for (const [back, value] of [[3, '-612'], [2, '-580'], [1, '-655'], [0, '-420']] as const) {
    await operation(page, space, courant, value, 'CHF', { category: c['Alimentation'], date: monthsAgo(back) })
  }
  await operation(page, space, courant, '-1850', 'CHF', { category: c['Logement'], date: day() })
  await operation(page, space, courant, '-240', 'CHF', { category: c['Loisirs'], date: day() })
  await operation(page, space, courant, '-35', 'CHF', { category: c['Sport'], date: day() })
  // Only a day to come is written as planned, and it stays so when brought back to today, in this month even on its last day.
  const planned = await operation(page, space, courant, '-180', 'CHF', { category: c['Alimentation'], date: day(2) })
  await call(page, 'PATCH', `/spaces/${space}/operations/${planned.id}`, { version: planned.version, operated_on: day() })
  const line = (category_id: string, value: string, more: object = {}) => ({
    category_id, side: 'spent', amount: { amount: value, currency: 'CHF' }, every: 1, unit: 'month', starts_on: firstOf(3), ends_on: null, carry: false, ...more,
  })
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant],
    lines: [line(c['Alimentation'], '700'), line(c['Logement'], '1850'), line(c['Loisirs'], '200'), line(c['Santé'] ?? c['Cadeaux'], '1200', { unit: 'year', starts_on: `${day().slice(0, 4)}-01-01` })],
  })
  const read = async () => (await call<{ budgets: Seen[] }>(page, 'GET', `/spaces/${space}/budgets`)).budgets[0]
  const of = async (name: string) => (await read()).lines.find((l) => l.category_id === c[name])!.amount.amount
  return { space, courant, c, read, of }
}

test('the table: figures, amounts by the keyboard alone, a change from elsewhere, a line added and removed', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, c, read, of } = await books(page, server)
  await page.goto('/budgets')
  const table = page.getByRole('table', { name: /^Ménage/ })
  const row = (name: string) => table.getByRole('row').filter({ has: page.getByRole('rowheader', { name: new RegExp(`^${name}`) }) })
  const cell = (name: string) => table.getByRole('textbox', { name: `Montant, ${name}` })
  // Three months before, spent, planned, amount, left.
  await expect(row('Alimentation').getByRole('cell')).toContainText([amount('612,00'), amount('580,00'), amount('655,00'), amount('420,00'), amount('180,00')])
  await expect(cell('Alimentation')).toHaveValue('700,00')
  await expect(row('Alimentation').getByRole('cell').nth(6)).toHaveText(amount('100,00'))
  await expect(row('Loisirs').getByRole('cell').nth(6)).toHaveText(amount('−40,00'))
  // The monthly lines alone are added up.
  await expect(row('Total').getByRole('cell')).toContainText([amount('612,00'), amount('580,00'), amount('655,00'), amount('2 510,00'), amount('180,00'), amount('2 750,00'), amount('60,00')])
  await expect(table.getByRole('columnheader', { name: 'Autres périodes et revenus' })).toBeVisible()
  await expect(row('Hors budget').getByRole('cell').nth(3)).toHaveText(amount('35,00'))
  await accessible(page, 'budget table')
  for (const width of [900, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), `${width}`).toBeLessThanOrEqual(0)
    expect(await page.locator('.budget-table').evaluate((e) => e.scrollWidth - e.clientWidth), `table ${width}`).toBeLessThanOrEqual(0)
  }
  if (shots) {
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme })
      await page.screenshot({ path: `${shots}/budget-table-1280-${colorScheme}.png`, fullPage: true })
    }
    await page.emulateMedia({ colorScheme: 'light' })
  }

  // Enter saves and goes down, Shift+Enter up, Escape gives up; a cell left unchanged writes nothing.
  let writes = 0
  page.on('request', (r) => r.method() === 'PATCH' && writes++)
  await cell('Alimentation').focus()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowUp')
  await page.keyboard.type('750')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré.' })).toBeVisible()
  await expect(row('Alimentation').getByRole('cell').nth(6)).toHaveText(amount('150,00'))
  expect(await of('Alimentation')).toBe('750.00')
  expect(writes).toBe(1)
  await page.keyboard.type('999')
  await page.keyboard.press('Escape')
  await page.keyboard.press('Shift+Enter')
  await expect(cell('Alimentation')).toBeFocused()
  expect(writes).toBe(1)

  // What cannot be read stays, and says why.
  await page.keyboard.type('douze')
  await page.keyboard.press('Tab')
  await expect(cell('Alimentation')).toHaveValue('douze')
  await expect(cell('Alimentation')).toHaveAttribute('aria-invalid', 'true')
  await cell('Alimentation').press('Escape')
  await expect(cell('Alimentation')).toHaveValue('750,00')

  await button(page, 'Annuler').click()
  await expect(cell('Alimentation')).toHaveValue('700,00')
  expect(await of('Alimentation')).toBe('700.00')

  // Changed from elsewhere: nothing is written over it, and the cell says the new amount.
  const seen = await read()
  const line = seen.lines.find((l) => l.category_id === c['Alimentation'])!
  await cell('Alimentation').focus()
  await page.keyboard.type('800')
  await call(page, 'PATCH', `/spaces/${space}/budgets/${seen.id}/lines/${line.id}`, { amount: { amount: '720', currency: 'CHF' }, date: day() })
  await page.keyboard.press('Enter')
  await expect(row('Alimentation')).toContainText('Modifié entre-temps')
  await expect(cell('Alimentation')).toHaveValue('720,00')
  expect(await of('Alimentation')).toBe('720.00')

  await button(page, 'Ajouter une ligne').click()
  const form = page.getByRole('form', { name: 'Ajouter une ligne' })
  await form.getByLabel('Catégorie').selectOption(c['Sport'])
  await form.getByLabel('Montant').fill('60')
  await form.getByLabel('Montant').press('Enter')
  await expect(cell('Sport')).toHaveValue('60,00')
  await expect(row('Hors budget').getByRole('cell').nth(3)).toHaveText(amount('0,00'))
  await table.getByRole('button', { name: 'Retirer la ligne : Sport' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Supprimer' }).click()
  await expect(cell('Sport')).toHaveCount(0)

  // A spent figure opens its operations.
  await row('Alimentation').getByRole('link', { name: amount('420,00') }).click()
  await expect(page.locator('.summary').first()).toContainText(amount('−420,00 CHF'))
})

test('a later amount is said before it is replaced, and « Annuler » gives every amount back', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, c, read } = await books(page, server)
  const seen = await read()
  const line = seen.lines.find((l) => l.category_id === c['Alimentation'])!
  const inTwoMonths = `${monthsAgo(-2).slice(0, 8)}01`
  const set = (value: string, date: string) =>
    call(page, 'PATCH', `/spaces/${space}/budgets/${seen.id}/lines/${line.id}`, { amount: { amount: value, currency: 'CHF' }, date })
  await set('750', inTwoMonths)
  /** What the line allows today and in two months. */
  const amounts = async () =>
    Promise.all(
      [day(), inTwoMonths].map(async (date) => {
        const { budgets } = await call<{ budgets: Seen[] }>(page, 'GET', `/spaces/${space}/budgets?date=${date}`)
        return budgets[0].lines.find((l) => l.id === line.id)!.amount.amount
      }),
    )

  await page.goto('/budgets')
  const row = page.getByRole('row').filter({ has: page.getByRole('rowheader', { name: /^Alimentation/ }) })
  const cell = page.getByRole('textbox', { name: 'Montant, Alimentation' })
  await expect(row).not.toContainText('remplace')
  await cell.fill('800')
  await expect(row).toContainText(/remplace aussi 750,00 dès \p{L}+/u)
  await cell.press('Enter')
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré.' })).toBeVisible()
  expect(await amounts()).toEqual(['800.00', '800.00'])
  await button(page, 'Annuler').click()
  await expect(cell).toHaveValue('700,00')
  expect(await amounts()).toEqual(['700.00', '750.00'])

  // Somebody else moves a later amount between the change and « Annuler »: nothing is written.
  await cell.fill('800')
  await cell.press('Enter')
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré.' })).toBeVisible()
  await set('900', inTwoMonths)
  await button(page, 'Annuler').click()
  await expect(row).toContainText('Modifié entre-temps')
  expect(await amounts()).toEqual(['800.00', '900.00'])
})

test('a budget shared by somebody else is read, its cells do not open', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  const { space, courant, read } = await books(page, server)
  const other = await member(page, server, browser)
  await share(page, space, courant, other.id, 'read')
  await call(page, 'PUT', `/spaces/${space}/budgets/${(await read()).id}/shares`, { user_ids: [other.id] })
  await other.page.goto('/budgets')
  const table = other.page.getByRole('table', { name: /^Ménage/ })
  await expect(table.getByRole('rowheader', { name: 'Alimentation' })).toBeVisible()
  await expect(table.getByRole('textbox')).toHaveCount(0)
  await expect(table.getByRole('button')).toHaveCount(0)
  await expect(button(other.page, 'Ajouter une ligne')).toHaveCount(0)
  await other.context.close()
})

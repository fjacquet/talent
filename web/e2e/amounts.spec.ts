// One word, one figure: what one may spend includes what is carried, and what is left takes off the planned.
import { account, call, categories, day, operation, spaceId, start } from './app'
import { expect, test } from './fixtures'

test.use({ locale: 'fr-CH' })

const amount = (text: string) => new RegExp(text.replace(/[+.]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))

/** Two months back, on a day that every month has: two periods are over and nothing was spent in them. */
const start2 = () => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - 2, Math.min(d.getDate(), 28)).toLocaleDateString('sv')
}

test('what is carried and what is planned read the same on the table, the home page and the phone', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const c = await categories(page, space)
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage', currency: 'CHF', account_ids: [courant],
    lines: [{ category_id: c['Sport'], side: 'spent', amount: { amount: '100.00', currency: 'CHF' }, every: 1, unit: 'month', starts_on: start2(), carry: true }],
  })
  await operation(page, space, courant, '-40', 'CHF', { category: c['Sport'], date: day(3) })

  await page.goto('/budgets')
  const table = page.getByRole('table', { name: /^Ménage/ })
  const total = table.getByRole('row', { name: /^Total/ })
  await expect(table.getByRole('textbox', { name: 'Montant, Sport' })).toHaveValue('100,00')
  await expect(table.getByRole('row', { name: /^Sport/ })).toContainText(amount('+200,00 reportés'))
  await expect(total).toContainText(amount('+200,00 reportés'))
  await expect(total).toContainText(amount('260,00'))

  await page.goto('/')
  await expect(page.getByRole('region', { name: 'Mon budget' })).toContainText(amount('sur 300,00 CHF'))
  await expect(page.getByRole('region', { name: 'Mon budget' }).getByRole('row', { name: /^Sport/ })).toContainText(amount('100,00+200,00 reportés'))

  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/budgets')
  await expect(page.getByRole('region', { name: 'Ménage' }).getByRole('link', { name: /^Sport/ })).toContainText(amount('Reste 260,00 CHF, prévu compris'))
})

test('the securities of a small computer screen fit without scrolling sideways', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const invest = (await account(page, space, 'Titres', 'CHF', '10000', 'invest')).id
  const holding = (await call(page, 'POST', `/spaces/${space}/holdings`, {
    id: crypto.randomUUID(), account_id: invest, name: 'Fonds Monde Exemple à long nom', symbol: 'EXM', nature: 'security', currency: 'CHF',
  })).id
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: day(), kind: 'buy', quantity: '12345.125', amount: { amount: '8123456.00', currency: 'CHF' },
  })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: day(), price: '712.4000' })
  await page.setViewportSize({ width: 1024, height: 800 })
  await page.goto('/portfolio')
  const table = page.locator('.positions-table')
  await expect(table.getByRole('rowheader')).toContainText(/Coût moyen.*Coût restant/)
  await expect(table.getByRole('columnheader', { name: 'Coût moyen' })).toBeHidden()
  expect(await table.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0)
  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(table.getByRole('columnheader', { name: 'Coût moyen' })).toBeVisible()
  await expect(table.getByRole('rowheader')).not.toContainText('Coût moyen', { useInnerText: true })
})

test('an amount of fifteen digits breaks no screen', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  // Before it by name, so that its card on the home page is in the right column, at the edge of the screen.
  await account(page, space, 'Compte épargne', 'CHF', '10', 'savings')
  const courant = (await account(page, space, 'Courant', 'CHF', '0')).id
  await operation(page, space, courant, '-999999999999999.99', 'CHF')

  await page.setViewportSize({ width: 1280, height: 800 })
  await page.goto('/')
  const name = page.locator('.sidebar .shortcuts a', { hasText: 'Courant' }).locator('.name')
  await expect(name).toHaveCount(1)
  expect((await name.boundingBox())!.width).toBeGreaterThanOrEqual(48)
  // The balance is what gives way: cut at the edge of its line, not beyond it.
  const beyond = await name.evaluate((e) => {
    const balance = e.nextElementSibling!
    return balance.getBoundingClientRect().right - e.closest('a')!.getBoundingClientRect().right
  })
  expect(beyond).toBeLessThanOrEqual(0)
  expect(await name.evaluate((e) => getComputedStyle(e.nextElementSibling!).textOverflow)).toBe('ellipsis')

  await page.setViewportSize({ width: 390, height: 844 })
  for (const path of ['/', '/accounts', `/accounts/${courant}`, '/operations']) {
    await page.goto(path)
    await expect(page.getByRole('main').getByText(/999.999.999.999.999/).first()).toBeVisible()
    await page.waitForLoadState('networkidle')
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), path).toBeLessThanOrEqual(0)
    // Nor out of its card.
    const out = await page.getByRole('main').locator('.card a .money, .account a .money').evaluateAll((all) =>
      all.filter((e) => e.getBoundingClientRect().right > e.closest('a')!.getBoundingClientRect().right + 1).map((e) => e.textContent),
    )
    expect([path, out]).toEqual([path, []])
  }

  // A row of the accounts stays in its card, and leaves the name room.
  await page.goto('/accounts')
  const row = page.getByRole('main').locator('.account-link', { hasText: 'Courant' })
  expect(await row.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0)
  expect((await row.locator('.name').boundingBox())!.width).toBeGreaterThanOrEqual(48)
})

test('the menu shows an ordinary large balance whole, with its currency', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '0')).id
  await operation(page, space, courant, '-1234567', 'CHF')
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.goto('/')
  const balance = page.locator('.sidebar .shortcuts a', { hasText: 'Courant' }).locator('.name + *')
  await expect(balance).toContainText(amount('−1 234 567 CHF'))
  expect(await balance.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0)
})

// The forecast under the net worth: what is planned and the habits, told apart from the real balance.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

// Set to a folder to keep captures of the card.
const shots = process.env.TALENT_SHOTS

async function capture(page: Page, name: string) {
  if (!shots) return
  for (const language of ['fr', 'en']) {
    await page.evaluate((chosen) => localStorage.setItem('talent.language', chosen), language)
    await page.reload()
    await page.locator('section.forecast select, .forecast-card').first().waitFor()
    const select = page.locator('section.forecast > .field select')
    if (await select.count()) await select.selectOption({ label: 'Courant (CHF)' })
    await shoot(page, `${name}-${language}`)
  }
  await page.evaluate(() => localStorage.setItem('talent.language', 'fr'))
  await page.reload()
}

async function shoot(page: Page, name: string) {
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 900 })
      await page.locator('section.forecast').screenshot({ path: `${shots}/${name}-${width}-${colorScheme}.png` })
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize({ width: 390, height: 844 })
}

/** The day n of the month that is so many months before this one. */
const before = (months: number, n: number) => {
  const d = new Date()
  d.setMonth(d.getMonth() - months, n)
  return d.toLocaleDateString('sv')
}
const forecast = (page: Page) => page.locator('.forecast-card')

test('without history only what is to come, and it is said', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-30', 'CHF', { payee: 'Marché' })
  await page.goto('/reports/forecast')
  await expect(forecast(page)).toContainText('Pas encore d’habitudes')
  await expect(forecast(page).locator('dd').first()).toContainText('970')
  await expect(forecast(page)).toContainText('Rien de plus bas prévu qu’aujourd’hui.')
  await expect(forecast(page)).not.toContainText('environ')
  await capture(page, 'without-history')
})

test('planned and habits, the minimum, by the keyboard', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '11000')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '100')).id
  const food = (await categories(page, space))['Alimentation']
  for (let month = 1; month <= 6; month++) {
    await operation(page, space, courant, '-600', 'CHF', { payee: 'Marché', category: food, date: before(month, 1) })
    await operation(page, space, courant, '-450', 'CHF', { payee: 'Marché', category: food, date: before(month, 15) })
    await operation(page, space, courant, '1200', 'CHF', { payee: 'Employeur', date: before(month, 25) })
  }
  const car = await operation(page, space, courant, '-9000', 'CHF', { payee: 'Garage', date: before(2, 10) })
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount: { amount: '-20', currency: 'CHF' },
    payee: 'Club',
    every: 1,
    unit: 'month',
    start: day(60),
  })
  server.sql('UPDATE talent.schedule SET stopped_at = now()')
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount: { amount: '-500', currency: 'CHF' },
    payee: 'Régie',
    every: 1,
    unit: 'month',
    start: day(5),
  })
  await call(page, 'PUT', `/spaces/${space}/accounts/${courant}/minimum`, { minimum: { amount: '2500', currency: 'CHF' } })

  await page.goto('/reports/forecast')
  // The title once, what is left first, then the lowest point, « et si » and the curve before the calculation.
  await expect(page.getByRole('heading', { name: 'Prévision' })).toHaveCount(1)
  await expect(forecast(page)).toBeVisible()
  const y = async (selector: string) => (await page.locator(selector).first().boundingBox())!.y
  const order = []
  for (const selector of ['.home-leeway', '.forecast-card h2', '.forecast-card .what-if', '.forecast-card [role="img"]', '.forecast-figures']) order.push(await y(selector))
  expect(order).toEqual([...order].sort((a, b) => a - b))
  const account_ = page.locator('section.forecast').getByRole('combobox', { name: 'Compte' })
  await account_.selectOption({ label: 'Courant (CHF)' })
  await expect(forecast(page)).toContainText('Prévu : opérations et séries à venir')
  await expect(forecast(page)).toContainText('Prévu : dépenses habituelles')
  await expect(forecast(page)).toContainText('des 6 derniers mois entiers')
  await expect(forecast(page)).toContainText('Prévu sous le minimum dès le')
  await expect(forecast(page)).toContainText('Au plus bas prévu')
  await expect(forecast(page)).toContainText('Montants arrondis : leur somme peut différer.')
  await expect(forecast(page).locator('dd').last()).toContainText('environ')
  await expect(forecast(page)).toContainText('1 série à l’arrêt n’est pas comptée')
  await expect(forecast(page)).toContainText('Laissé de côté comme exceptionnel')
  await expect(forecast(page).getByRole('link', { name: /9\s?.?000/ })).toHaveAttribute('href', `/operations/${car.id}`)
  await forecast(page).getByText('Tableau des chiffres').click()
  await expect(forecast(page).getByRole('row').nth(1)).toContainText(/2.900,00/)
  await expect(forecast(page).getByRole('row').last()).toContainText('environ')
  await expect(forecast(page).getByRole('img', { name: /Courbe prévue de Courant/ })).toBeVisible()
  // Any day to come is said as the estimate it is, on the line too; today is exact.
  await expect(forecast(page).locator('.curve .now')).toContainText(/^environ\s/)
  await expect(forecast(page).locator('.curve-change')).toContainText(/^environ\s/)
  await expect(forecast(page).getByRole('slider')).toHaveAttribute('aria-valuetext', /^Prévu : .+, environ /)
  await capture(page, 'with-history')

  await page.getByRole('radio', { name: '3 mois', exact: true }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('radio', { name: '6 mois', exact: true })).toBeChecked()
  await account_.selectOption({ label: 'Euros (EUR)' })
  await expect(forecast(page)).toContainText('Pas encore d’habitudes')
  await account_.selectOption({ label: 'Courant (CHF)' })
  await accessible(page, 'forecast')

  // A balance alone has no forecast.
  const noe = await member(page, server, browser)
  await share(page, space, courant, noe.id, 'balance')
  await share(page, space, euros, noe.id)
  await noe.page.goto('/reports/forecast')
  await expect(forecast(noe.page).getByRole('heading', { name: 'Euros (EUR)' })).toBeVisible()
  await expect(noe.page.locator('section.forecast')).not.toContainText('Courant')
  await noe.context.close()
})

test('a small estimate keeps its cents, and a purchase paid back leaves no stray separator', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const food = (await categories(page, space))['Alimentation']
  for (let month = 1; month <= 6; month++) {
    await operation(page, space, courant, '-1.40', 'CHF', { payee: 'Banque', category: food, date: before(month, 1) })
  }
  await operation(page, space, courant, '-9000', 'CHF', { payee: 'Garage', category: food, date: before(2, 10) })
  await operation(page, space, courant, '9000', 'CHF', { payee: 'Garage', category: food, date: before(2, 12) })
  await page.goto('/reports/forecast')
  await expect(forecast(page).locator('dd').nth(2)).toContainText(/environ\s−4,\d\d/)
  await expect(forecast(page)).toContainText(/Laissé de côté comme exceptionnel :\s?\d/)
})

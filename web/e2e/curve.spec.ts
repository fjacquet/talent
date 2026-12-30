// Reading a curve: any day of it by mouse, finger or keyboard, without getting in the way of the page.
import type { Page } from '@playwright/test'
import { accessible, account, call, day, operation, spaceId, start } from './app'
import { expect, test, title, toScreen } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 }, serviceWorkers: 'block' })

// Set to a folder to keep pictures of the curves at both widths, light and dark.
const shots = process.env.TALENT_SHOTS
async function shot(page: Page, name: string, card = '.history-card') {
  if (!shots) return
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 844 })
      await page.locator(card).first().screenshot({ path: `${shots}/${name}-${width}-${colorScheme}.png` })
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize({ width: 390, height: 844 })
}

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toLocaleDateString('sv')

test('any day of the net worth, by mouse, keyboard and finger', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-300', 'CHF', { date: ago(250) })
  await operation(page, space, id, '2000', 'CHF', { date: ago(100) })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  const curve = card.getByRole('img', { name: /Courbe du patrimoine en CHF/ })
  const range = card.getByRole('slider')
  const chosen = card.locator('.curve-day')
  const now = card.locator('.now')
  // The last day at first.
  await expect(now).toContainText(/2.700,00\sCHF/)
  await expect(card.locator('.curve-change')).toContainText(/\+1.700,00\sCHF depuis le/)
  const lastDay = (await chosen.textContent())!
  const days = Number(await range.getAttribute('max'))
  expect([365, 366]).toContain(days)
  // The table is written when it is opened.
  await expect(card.locator('tbody tr')).toHaveCount(0)
  await shot(page, 'net-worth')

  await curve.scrollIntoViewIfNeeded()
  const box = (await curve.boundingBox())!
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2)
  await expect(now).toContainText(/700,00\sCHF/)
  await expect(chosen).not.toHaveText(lastDay)

  await range.focus()
  const rank = async () => Number(await range.inputValue())
  await page.keyboard.press('Home')
  expect(await rank()).toBe(0)
  await expect(now).toContainText(/1.000,00\sCHF/)
  await expect(range).toHaveAttribute('aria-valuetext', new RegExp(`^${await chosen.textContent()}, 1.000,00\\sCHF$`))
  await page.keyboard.press('PageUp')
  expect(await rank()).toBe(10)
  await page.keyboard.press('ArrowLeft')
  expect(await rank()).toBe(9)
  await page.keyboard.press('End')
  expect(await rank()).toBe(days)

  // A finger: up or down scrolls the page and chooses nothing, sideways chooses.
  // Short enough that there is something to scroll.
  await page.setViewportSize({ width: 390, height: 500 })
  const touch = await page.context().newCDPSession(page)
  await touch.send('Emulation.setTouchEmulationEnabled', { enabled: true })
  await page.evaluate(() => window.scrollTo(0, 0))
  await curve.scrollIntoViewIfNeeded()
  // Finger events one by one: the ready-made gesture of the browser does not scroll on the machines of GitHub.
  const swipe = async (xDistance: number, yDistance: number) => {
    const at = (await curve.boundingBox())!
    const x = at.x + at.width / 4
    const y = at.y + at.height / 2
    await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] })
    for (let step = 1; step <= 10; step++) {
      await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: x + (xDistance * step) / 10, y: y + (yDistance * step) / 10 }] })
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(done)))
    }
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  }
  const scrolled = () => page.evaluate(() => window.scrollY)
  const before = await scrolled()
  const room = await page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight - window.scrollY)
  // Towards whichever end of the page has room.
  await swipe(0, room > 100 ? -150 : 150)
  await expect.poll(async () => Math.abs((await scrolled()) - before)).toBeGreaterThan(50)
  expect(await rank()).toBe(days)
  await swipe(150, 0)
  await expect.poll(rank).toBeLessThan(days)
  const slid = await rank()
  // It stays where the finger left it, until the period changes.
  const at = (await curve.boundingBox())!
  await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: at.x + 8, y: at.y + at.height / 2 }] })
  await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  await expect.poll(rank).toBeLessThan(slid)
  await page.getByRole('radio', { name: '1 mois' }).check()
  await expect(now).toContainText(/2.700,00\sCHF/)
  await expect(chosen).toHaveText(lastDay)
  await page.getByRole('radio', { name: '1 an' }).check()
  await expect(chosen).toHaveText(lastDay)

  // Two fingers, as to zoom, choose nothing.
  await page.getByRole('radio', { name: '1 an' }).check()
  await curve.scrollIntoViewIfNeeded()
  const on = (await curve.boundingBox())!
  const fingers = (type: 'touchStart' | 'touchMove', ...xs: number[]) =>
    touch.send('Input.dispatchTouchEvent', { type, touchPoints: xs.map((x, id) => ({ id, x: on.x + x * on.width, y: on.y + on.height / 2 })) })
  await fingers('touchStart', 0.3)
  await fingers('touchStart', 0.3, 0.7)
  for (const apart of [0.01, 0.05, 0.1, 0.2]) await fingers('touchMove', 0.3 - apart, 0.7 + apart)
  await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  await expect(chosen).toHaveText(lastDay)
  expect(await curve.evaluate((e) => getComputedStyle(e).touchAction)).toBe('pan-y pinch-zoom')

  await accessible(page, 'reports with a curve')
})

test('a clear curve: a thin line at any width, a scale, and its highest and lowest written on it', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, id, '-300', 'CHF', { date: ago(250) })
  await operation(page, space, id, '2000', 'CHF', { date: ago(100) })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  const curve = card.getByRole('img')
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 844 })
    // One unit of the drawing for each pixel: a line of 2 is 2 pixels wide.
    await expect
      .poll(() => curve.evaluate((e: SVGSVGElement) => Math.abs(e.viewBox.baseVal.width - e.getBoundingClientRect().width)))
      .toBeLessThan(1)
    await expect(curve.locator('polyline').first()).toHaveCSS('stroke-width', '2px')
    expect(await curve.locator('text.tick').count()).toBeGreaterThanOrEqual(3)
    expect(await curve.locator('text.month').count()).toBeGreaterThanOrEqual(2)
    await expect(curve.locator('text.peak')).toHaveText([/^Au plus haut 2.700,00\sCHF$/, /^Au plus bas 700,00\sCHF$/])
    // Nowhere else: neither under the drawing nor over the card.
    await expect(card.getByText(/Au plus (haut|bas)/)).toHaveCount(2)
    await expect(page.getByText(/2.700,00\sCHF/).and(page.locator('.page-head *'))).toHaveCount(0)
    // No text leaves the card, none lies on another.
    const said = await card.evaluate((e) => {
      const frame = e.getBoundingClientRect()
      const boxes = [...e.querySelectorAll('svg text')].map((t) => t.getBoundingClientRect())
      return {
        outside: boxes.filter((b) => b.left < frame.left || b.right > frame.right).length,
        over: boxes.filter((a, i) => boxes.slice(i + 1).some((b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length,
      }
    })
    expect(said).toEqual({ outside: 0, over: 0 })
    await accessible(page, `a clear curve at ${width}`)
  }
})

test('accounts and securities in two layers', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  const invest = (await account(page, space, 'Titres', 'CHF', '0', 'invest')).id
  const holding = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: invest, name: 'Fonds', symbol: 'FDS', nature: 'security', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: ago(200), kind: 'in', quantity: '3', amount: { amount: '300', currency: 'CHF' },
  })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: ago(200), price: '100' })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  const parts = card.locator('.curve-parts')
  const range = card.getByRole('slider')
  await expect(card.locator('.now')).toContainText(/1.300,00\sCHF/)
  await expect(parts).toHaveText(/^Comptes 1.000,00\sCHFTitres 300,00\sCHF$/)
  await expect(range).toHaveAttribute('aria-valuetext', /1.300,00\sCHF, Comptes 1.000,00\sCHF, Titres 300,00\sCHF/)
  await expect(card.locator('polygon.layer')).toHaveCount(2)
  await expect(card.locator('text.peak')).toHaveCount(2)
  await expect(card.locator('text.tick').filter({ hasText: /^0$/ })).toHaveCount(1)
  await shot(page, 'net-worth-layers')
  await range.focus()
  await page.keyboard.press('Home')
  await expect(parts).toHaveText(/^Comptes 1.000,00\sCHFTitres 0,00\sCHF$/)
  await page.getByRole('button', { name: 'Masquer les montants' }).click()
  await expect(parts).not.toContainText('1')
  await expect(range).not.toHaveAttribute('aria-valuetext', /1.000,00/)
  await accessible(page, 'a curve in two layers')
})

test('a currency at zero has no curve and keeps its figures', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await account(page, space, 'Vacances', 'EUR', '0')
  // Made by the API under the page already open on "/": only a reload reads them.
  await page.reload()
  const rows = page.locator('.sit-rows li')
  await expect(rows).toHaveCount(2)
  const euros = rows.filter({ hasText: 'EUR' })
  await expect(euros).toContainText(/0,00\sEUR/)
  await expect(euros.locator('.spark, .year')).toHaveCount(0)
  await expect(rows.filter({ hasText: 'CHF' }).locator('.spark')).toHaveCount(1)
  await toScreen(page, '/check')
  await expect(page.locator('.totals')).toContainText(/0,00\sEUR/)
  await toScreen(page, '/reports/net-worth')
  await expect(page.locator('.history-card')).toHaveCount(1)
  await expect(page.locator('.history-card')).toContainText('CHF')
  await toScreen(page, '/accounts')
  await expect(page.locator('.totals')).toContainText(/0,00\sEUR/)
})

test('no curve under two known days', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Neuf', type: 'current', currency: 'CHF', opening_balance: { amount: '50', currency: 'CHF' }, opening_date: ago(0),
  })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  await expect(card.locator('.now')).toContainText(/50,00\sCHF/)
  await expect(card.getByRole('img')).toHaveCount(0)
  await expect(card.getByRole('slider')).toHaveCount(0)
})

test('a price carried on is read with the day it is of', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Crypto', 'CHF', '50000', 'invest')).id
  const holding = crypto.randomUUID()
  const path = `/spaces/${space}/holdings/${holding}`
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: id, name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: ago(200), kind: 'buy', quantity: '0.1', amount: { amount: '4000', currency: 'CHF' },
  })
  await call(page, 'PUT', `${path}/prices`, { day: ago(100), price: '50000' })
  await page.goto(`/holdings/${holding}`)
  await expect(title(page, 'Bitcoin')).toBeVisible()
  const curve = page.locator('.price-curve')
  await expect(curve.locator('.now')).toContainText(/50.000,00\sCHF/)
  await expect(curve.locator('.curve-known')).toContainText('cours du')
  await expect(curve.locator('.curve-change')).toContainText(/\+10.000,00\sCHF \(\+25\s?%\)/)
  await expect(curve.getByRole('slider')).toHaveAttribute('aria-valuetext', /50.000,00 CHF, cours du/)
  // A price is public: its scale stays with the amounts hidden.
  expect(await curve.locator('text.tick').count()).toBeGreaterThanOrEqual(3)
  await shot(page, 'price', '.price-curve')
  await page.getByRole('button', { name: 'Masquer les montants' }).click()
  expect(await curve.locator('text.tick').count()).toBeGreaterThanOrEqual(3)
  await expect(curve.locator('text.peak')).toHaveCount(2)
  await page.getByRole('button', { name: 'Masquer les montants' }).click()
  await accessible(page, 'position with a curve')
  // A month holds the one price known before it, carried: no line.
  await curve.getByRole('radio', { name: '1 mois' }).check()
  await expect(curve.getByText('Pas assez de cours sur cette période')).toBeVisible()
})

test('days on which no account was open have no row in the table', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const francs = (amount: string) => ({ amount, currency: 'CHF' })
  const points = [{ date: ago(2), balance: francs('1.00') }, { date: ago(1) }, { date: ago(0), balance: francs('2.00') }]
  await page.route(/\/reports\/net-worth\?/, (route) => route.fulfill({ json: { currencies: [{ currency: 'CHF', points }], left_out: 0 } }))
  await page.goto('/reports/net-worth')
  await page.getByText('Tableau des chiffres').click()
  await expect(page.locator('.history-card tbody tr')).toHaveCount(2)
  await expect(page.locator('.history-card tbody')).not.toContainText('Valeur inconnue')
})

test('the net worth says what happened on the day chosen, and asks once the choice stops', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '5000')).id
  const aside = (await account(page, space, 'Hors total', 'CHF', '100')).id
  for (const [amount, payee] of [['-10', 'Kiosque'], ['-20', 'Boulangerie'], ['-30', 'Librairie'], ['-40', 'Primeur']]) {
    await operation(page, space, id, amount, 'CHF', { payee, date: ago(3) })
  }
  await operation(page, space, aside, '-99', 'CHF', { payee: 'Ailleurs', date: ago(3) })
  const { accounts } = await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, {
    accounts: accounts.map((a, position) => ({ account_id: a.id, group: '', position, hidden: false, in_total: a.id !== aside })),
  })
  let asked = 0
  page.on('request', (r) => {
    if (/\/operations\?.*limit=3\b/.test(r.url())) asked++
  })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  const range = card.getByRole('slider')
  await expect(card).toContainText('Rien ce jour-là')

  await range.focus()
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowLeft')
  await expect(card.locator('.op')).toHaveCount(3)
  await expect(card.locator('.op').first()).toContainText(/Kiosque|Boulangerie|Librairie|Primeur/)
  await expect(card.locator('.op').first()).toContainText(/−\d0,00\sCHF/)
  await expect(card).not.toContainText('Ailleurs')
  await shot(page, 'net-worth-that-day')
  await accessible(page, 'net worth with the operations of a day')
  const all = card.getByRole('link', { name: 'Voir les 4 opérations' })
  await expect(all).toHaveAttribute('href', new RegExp(`from=${ago(3)}&to=${ago(3)}`))

  await range.focus()
  await page.keyboard.press('End')
  await expect(card).toContainText('Rien ce jour-là')
  await page.waitForTimeout(400)
  asked = 0
  for (let i = 0; i < 10; i++) await page.keyboard.press('ArrowLeft')
  await expect.poll(() => asked).toBe(1)
  await page.waitForTimeout(600)
  expect(asked).toBe(1)

  await range.focus()
  await page.keyboard.press('End')
  for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowLeft')
  await card.getByRole('link', { name: 'Voir les 4 opérations' }).click()
  await expect(page.locator('.summary .count')).toHaveText('4 opérations')
})

test('a point that covers several days says which', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const year = new Date().getFullYear() - 1
  await operation(page, space, id, '-12', 'CHF', { payee: 'Kiosque', date: `${year}-03-05` })
  await operation(page, space, id, '-7', 'CHF', { payee: 'Marché', date: `${year}-02-20` })
  const points = ['03-02', '03-09', '03-16'].map((d) => ({ date: `${year}-${d}`, balance: { amount: '1.00', currency: 'CHF' } }))
  await page.route(/\/reports\/net-worth\?/, (route) => route.fulfill({ json: { currencies: [{ currency: 'CHF', points }], left_out: 0 } }))
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  await expect(card).toContainText(`Rien du 10 au 16 mars ${year}`)
  await card.getByRole('slider').focus()
  await page.keyboard.press('ArrowLeft')
  await expect(card).toContainText(`Ce qui s’est passé du 3 au 9 mars ${year}`)
  await expect(card.locator('.that-day .op')).toContainText('Kiosque')
  await shot(page, 'net-worth-several-days')
  await accessible(page, 'net worth over several days')
  // The first point of a longer step covers all that came before it.
  await card.getByRole('slider').focus()
  await page.keyboard.press('Home')
  await expect(card).toContainText(`Ce qui s’est passé jusqu’au 2 mars ${year}`)
  await expect(card.locator('.that-day .op')).toContainText('Marché')
  await expect(card.getByRole('link', { name: 'Voir l’opération' })).toHaveAttribute('href', new RegExp(`state=posted&to=${year}-03-02`))
})

test('the forecast says what is planned on the day chosen, and the price what moved', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '3000')).id
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(), account_id: courant, amount: { amount: '-500', currency: 'CHF' }, payee: 'Régie', every: 1, unit: 'month', start: day(5),
  })
  await call(page, 'PUT', `/spaces/${space}/accounts/${courant}/minimum`, { minimum: { amount: '2500', currency: 'CHF' } })
  await page.goto('/reports/forecast')
  const card = page.locator('.forecast-card')
  const range = card.getByRole('slider')
  await expect(card.locator('.curve-level')).toContainText(/Solde minimal 2.500,00\sCHF/)
  await expect(card.locator('.curve-day')).toContainText('Prévu :')
  await range.focus()
  await page.keyboard.press('Home')
  await expect(card.locator('.curve-day')).not.toContainText('Prévu')
  await expect(card.locator('.that-day')).toHaveCount(0)
  // The day before the payment covers the quiet days since today: named, and nothing said of them.
  await page.keyboard.press('ArrowRight')
  await expect(card.locator('.that-day')).toHaveText(/^Du .+ au .+$/)
  await page.keyboard.press('ArrowRight')
  await expect(card.locator('.that-day')).toContainText('Prévu ce jour-là')
  await expect(card.locator('.that-day')).toContainText('Régie')
  await expect(card.getByRole('link', { name: 'Voir l’opération' })).toHaveAttribute('href', /state=planned/)
  await expect(card.locator('polyline')).toHaveCSS('stroke-dasharray', '6px, 5px')
  await shot(page, 'forecast', '.forecast-card')
  await accessible(page, 'forecast with what is planned')

  const invest = (await account(page, space, 'Crypto', 'CHF', '50000', 'invest')).id
  const holding = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: invest, name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: ago(200), kind: 'buy', quantity: '0.1', amount: { amount: '4000', currency: 'CHF' },
  })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: ago(100), price: '50000' })
  await page.goto(`/holdings/${holding}`)
  const curve = page.locator('.price-curve')
  await expect(curve).toContainText('Rien ce jour-là')
  await curve.getByRole('slider').focus()
  await page.keyboard.press('Home')
  await expect(curve.locator('.that-day')).toContainText('Achat')
  await expect(curve.locator('.that-day')).toContainText('+0,1 BTC')
  await shot(page, 'price-that-day', '.price-curve')
  await accessible(page, 'position with the trades of a day')
})

test('a currency whose accounts are all out of the total lists none of their operations', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const counted = (await account(page, space, 'Titres', 'CHF', '1000', 'invest')).id
  const aside = (await account(page, space, 'Dollars', 'USD', '500')).id
  const holding = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: counted, name: 'Fonds', symbol: 'FDS', nature: 'security', currency: 'USD' })
  await call(page, 'POST', `/spaces/${space}/trades`, {
    id: crypto.randomUUID(), holding_id: holding, day: ago(30), kind: 'in', quantity: '2', amount: { amount: '100', currency: 'USD' },
  })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: ago(20), price: '60' })
  await operation(page, space, aside, '-99', 'USD', { payee: 'Ailleurs' })
  const { accounts } = await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, {
    accounts: accounts.map((a, position) => ({ account_id: a.id, group: '', position, hidden: false, in_total: a.id !== aside })),
  })
  let dollars = 0
  page.on('request', (r) => {
    if (/\/operations\?.*limit=3\b/.test(r.url()) && r.url().includes('currency=USD')) dollars++
  })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card').filter({ hasText: 'Patrimoine en USD' })
  await expect(card.locator('.now')).toContainText(/120,00\sUSD/)
  await expect(page.locator('.history-card').filter({ hasText: 'Patrimoine en CHF' })).toContainText('Rien ce jour-là')
  await page.waitForTimeout(600)
  expect(dollars).toBe(0)
  await expect(card.locator('.that-day')).toHaveCount(0)
  await expect(card).not.toContainText('Ailleurs')
})

test('beyond three, the movements of a day unfold in place', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const invest = (await account(page, space, 'Crypto', 'CHF', '50000', 'invest')).id
  const holding = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: invest, name: 'Bitcoin', symbol: 'BTC', nature: 'crypto', currency: 'CHF' })
  for (const quantity of ['0.1', '0.2', '0.3', '0.4']) {
    await call(page, 'POST', `/spaces/${space}/trades`, {
      id: crypto.randomUUID(), holding_id: holding, day: ago(200), kind: 'buy', quantity, amount: { amount: '100', currency: 'CHF' },
    })
  }
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day: ago(100), price: '50000' })
  await page.goto(`/holdings/${holding}`)
  const curve = page.locator('.price-curve')
  await curve.getByRole('slider').focus()
  await page.keyboard.press('Home')
  const block = curve.locator('.that-day')
  await expect(block.locator('li:visible')).toHaveCount(3)
  await block.getByText('Voir les 4 mouvements').click()
  await expect(block.locator('li:visible')).toHaveCount(4)
  await accessible(page, 'movements unfolded')
})

test('the forecast of a currency lists what is late with its own day, and the curve holds still while it waits', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '3000')).id
  const second = (await account(page, space, 'Second', 'CHF', '100')).id
  const aside = (await account(page, space, 'Hors total', 'CHF', '100')).id
  const { accounts } = await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, {
    accounts: accounts.map((a, position) => ({ account_id: a.id, group: '', position, hidden: false, in_total: a.id !== aside })),
  })
  const late = await operation(page, space, courant, '-40', 'CHF', { payee: 'En retard', date: ago(3) })
  // This one alone: the database is shared with the other tests of the worker.
  server.sql(`UPDATE talent.operation SET state = 'planned' WHERE id = '${late.id}'`)
  for (const [account_id, payee] of [[courant, 'Régie'], [second, 'Club'], [aside, 'Ailleurs']]) {
    await call(page, 'POST', `/spaces/${space}/schedules`, {
      id: crypto.randomUUID(), account_id, amount: { amount: '-500', currency: 'CHF' }, payee, every: 1, unit: 'month', start: day(5),
    })
  }
  await page.goto('/reports/forecast')
  const card = page.locator('.forecast-card')
  await expect(card.getByRole('heading', { name: 'Comptes du total en CHF' })).toBeVisible()
  const range = card.getByRole('slider')
  const block = card.locator('.that-day')
  await range.focus()
  await page.keyboard.press('Home')
  await page.keyboard.press('ArrowRight')
  // Listed with tomorrow's, under the day it was due.
  await expect(block).toContainText('En retard')
  await expect(block.locator('h4')).toContainText(
    new Date(Date.now() - 3 * 86_400_000).toLocaleDateString('fr-CH', { day: 'numeric', month: 'long' }),
  )
  await expect(card.getByRole('link', { name: 'Voir l’opération' })).not.toHaveAttribute('href', /from=/)
  // The day before the payments, then theirs.
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('ArrowRight')
  await expect(block).toContainText('Régie')
  await expect(block).toContainText('Club')
  await expect(block).not.toContainText('Ailleurs')
  await expect(card.getByRole('link', { name: 'Voir les 2 opérations' })).toHaveAttribute('href', /among=/)

  let release = () => {}
  const held = new Promise<void>((resolve) => (release = resolve))
  await page.route(/\/operations\?.*limit=3/, async (route) => {
    await held
    await route.continue()
  })
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  const curve = card.getByRole('img')
  const top = (await curve.boundingBox())!.y
  const asked = page.waitForRequest(/\/operations\?.*limit=3/)
  await page.keyboard.press('ArrowRight')
  await expect(block).not.toContainText('Régie')
  await asked
  expect((await curve.boundingBox())!.y).toBe(top)
  release()
})

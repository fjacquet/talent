// What a screen must not do on its own: overwrite what another wrote, go on after being left, send twice,
// or show a part of a figure as the whole.
import type { Page } from '@playwright/test'
import { account, call, categories, day, operation, spaceId, start, stored } from './app'
import { camt, iban } from './bank-files'
import { button, expect, installed, register, openApp, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

const money = (amount: string, currency = 'CHF') => ({ amount, currency })
const comeBack = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
/** Held until the server has answered the reading that coming back asks for. */
async function refetch(page: Page, url: string) {
  const read = page.waitForResponse((r) => r.url().includes(url) && r.request().method() === 'GET')
  await comeBack(page)
  await read
}
/** Every POST to `url` waits, and is counted. */
async function slowly(page: Page, url: string, wait = 1500) {
  const sent: string[] = []
  await page.route(url, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    sent.push(route.request().url())
    await new Promise((resolve) => setTimeout(resolve, wait))
    await route.continue()
  })
  return sent
}

/** Another member's change of the one series. */
async function changeSeries(page: Page, space: string, value: string) {
  const [series] = (await call<{ schedules: any[] }>(page, 'GET', `/spaces/${space}/schedules`)).schedules
  const { id, account_id, to_account_id, stopped, ended, later, ...said } = series
  const amount = money(value)
  await call(page, 'PATCH', `/spaces/${space}/schedules/${id}`, { ...said, amount, splits: [{ ...said.splits[0], amount }] })
}

test('a series changed meanwhile is not overwritten, and what was typed stays', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const op = await operation(page, space, courant, '-50.00', 'CHF', { payee: 'Loyer' })
  await call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), from_operation: op.id, every: 1, unit: 'month' })
  await page.goto('/schedules')
  await page.getByRole('button', { name: 'Loyer' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Montant')).toHaveValue('50,00')

  const series = async () => (await call<{ schedules: any[] }>(page, 'GET', `/spaces/${space}/schedules`)).schedules[0]
  const change = (value: string) => changeSeries(page, space, value)
  await change('-80.00')
  await refetch(page, '/schedules?')

  await dialog.getByLabel('Chez qui ?').fill('Loyer maison')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Modifié entre-temps')
  await expect(dialog.getByLabel('Chez qui ?')).toHaveValue('Loyer maison')
  expect((await series()).amount.amount).toBe('-80.00')
  // Opened again, it is the new one.
  await dialog.getByRole('button', { name: 'Fermer' }).click()
  await page.getByRole('button', { name: 'Loyer' }).click()
  await expect(dialog.getByLabel('Montant')).toHaveValue('80,00')

  // Changed again, and nothing read it meanwhile: the refusal does.
  await change('-90.00')
  await dialog.getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Modifié entre-temps')
  await dialog.getByRole('button', { name: 'Fermer' }).click()
  await page.getByRole('button', { name: 'Loyer' }).click()
  await expect(dialog.getByLabel('Montant')).toHaveValue('90,00')

  // The same for stopping it: refused once, then on the series as it is.
  await change('-95.00')
  await dialog.getByRole('button', { name: 'Arrêter la série' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Modifié entre-temps')
  await dialog.getByRole('button', { name: 'Fermer' }).click()
  await page.getByRole('button', { name: 'Loyer' }).click()
  await expect(dialog.getByLabel('Montant')).toHaveValue('95,00')
  await dialog.getByRole('button', { name: 'Arrêter la série' }).click()
  await expect(dialog).toBeHidden()
})

test('a series opened before it is read again shows what it is now', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const op = await operation(page, space, courant, '-50.00', 'CHF', { payee: 'Loyer' })
  await call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), from_operation: op.id, every: 1, unit: 'month' })
  await page.goto('/schedules')
  await expect(page.getByRole('button', { name: 'Loyer' })).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await changeSeries(page, space, '-80.00')
  await page.route('**/schedules?*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 3000))
    await route.continue()
  })
  await page.goBack()
  await page.getByRole('button', { name: 'Loyer' }).click()
  // The press is answered at once, before the series is read.
  await expect(page.getByRole('dialog').getByRole('status')).toBeVisible({ timeout: 1500 })
  await expect(page.getByRole('dialog').getByLabel('Montant')).toHaveValue('80,00')
})

test('a series stopped elsewhere is said to be gone, not left loading or closed without a word', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const op = await operation(page, space, courant, '-50.00', 'CHF', { payee: 'Loyer' })
  await call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), from_operation: op.id, every: 1, unit: 'month' })
  await page.goto('/schedules')
  await expect(page.getByRole('button', { name: 'Loyer' })).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  const [series] = (await call<{ schedules: any[] }>(page, 'GET', `/spaces/${space}/schedules`)).schedules
  await call(page, 'DELETE', `/spaces/${space}/schedules/${series.id}`, { version: series.version })
  await page.route('**/schedules?*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1500))
    await route.continue()
  })
  await page.goBack()
  await page.getByRole('button', { name: 'Loyer' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Cela a été supprimé')
  await dialog.getByRole('button', { name: 'Fermer' }).click()
  await expect(dialog).toHaveCount(0)
})

test('a series that cannot be read again offers to try, not its old values', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const op = await operation(page, space, courant, '-50.00', 'CHF', { payee: 'Loyer' })
  await call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), from_operation: op.id, every: 1, unit: 'month' })
  await page.goto('/schedules')
  await expect(page.getByRole('button', { name: 'Loyer' })).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await changeSeries(page, space, '-80.00')
  await page.route('**/schedules?*', (route) => route.fulfill({ status: 500, body: '' }))
  await page.goBack()
  await page.getByRole('button', { name: 'Loyer' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('button', { name: 'Réessayer' })).toBeVisible({ timeout: 15_000 })
  await expect(dialog.getByLabel('Montant')).toHaveCount(0)
  await page.unroute('**/schedules?*')
  await dialog.getByRole('button', { name: 'Réessayer' }).click()
  await expect(dialog.getByLabel('Montant')).toHaveValue('80,00')
})

async function securities(page: Page, names: string[], nature = 'security') {
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtage', 'USD', '5000', 'invest')).id
  const holdings: string[] = []
  for (const name of names) {
    holdings.push((await call(page, 'POST', `/spaces/${space}/holdings`, { id: crypto.randomUUID(), account_id: id, name, symbol: name, nature, currency: 'USD' })).id)
  }
  return { space, id, holdings }
}

test('a movement changed meanwhile does not replace what is typed', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const { space, id, holdings } = await securities(page, ['SEXA'])
  const body = { id: crypto.randomUUID(), holding_id: holdings[0], day: day(), kind: 'in', quantity: '2', amount: money('100', 'USD') }
  const made = (await call<{ trades: { id: string; version: number }[] }>(page, 'POST', `/spaces/${space}/trades`, body)).trades[0]
  await page.goto(`/accounts/${id}/trade/${made.id}?holding=${holdings[0]}`)
  await page.getByLabel('Quantité').fill('3')

  await call(page, 'PUT', `/spaces/${space}/trades/${made.id}`, { ...body, id: made.id, version: made.version, quantity: '5' })
  await refetch(page, `/holdings/${holdings[0]}`)
  await expect(page.getByLabel('Quantité')).toHaveValue('3')
  // Refused, and read again.
  const again = page.waitForResponse((r) => r.url().includes(`/holdings/${holdings[0]}`) && r.request().method() === 'GET', { timeout: 5000 })
  await button(page, 'Enregistrer').click()
  await again
  await expect(page.getByRole('alert')).toContainText('Modifié entre-temps')
  await expect(page.getByLabel('Quantité')).toHaveValue('3')
  // Left and opened again, without a reload: the new one, and it can be saved.
  await page.getByRole('link', { name: 'Annuler' }).click()
  await expect(title(page, 'SEXA')).toBeVisible()
  await page.goBack()
  await expect(page.getByLabel('Quantité')).toHaveValue('5')
  await button(page, 'Enregistrer').click()
  await expect(page).toHaveURL(/\/holdings\//)
})

test('a movement deleted meanwhile keeps what was typed, and says why it is not saved', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const { space, id, holdings } = await securities(page, ['SEXA'])
  const body = { id: crypto.randomUUID(), holding_id: holdings[0], day: day(), kind: 'in', quantity: '2', amount: money('100', 'USD') }
  const made = (await call<{ trades: { id: string; version: number }[] }>(page, 'POST', `/spaces/${space}/trades`, body)).trades[0]
  await page.goto(`/accounts/${id}/trade/${made.id}?holding=${holdings[0]}`)
  await page.getByLabel('Quantité').fill('3')

  await call(page, 'DELETE', `/spaces/${space}/trades/${made.id}`, { version: made.version })
  const again = page.waitForResponse((r) => r.url().includes(`/holdings/${holdings[0]}`) && r.request().method() === 'GET')
  await button(page, 'Enregistrer').click()
  await again
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByLabel('Quantité')).toHaveValue('3')
  await expect(page).toHaveURL(new RegExp(`/trade/${made.id}`))
})

test('a position answered without a curve, as an older server does, still shows', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const { holdings } = await securities(page, ['SEXA'])
  await page.route(`**/holdings/${holdings[0]}`, async (route) => {
    const response = await route.fetch()
    const { curve: _, ...older } = await response.json()
    await route.fulfill({ response, json: older })
  })
  await page.goto(`/holdings/${holdings[0]}`)
  await expect(title(page, 'SEXA')).toBeVisible()
})

test('the reports name a starting category in the language of the interface', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-50.00', 'CHF', { category: c['Courses'] })
  // One that the family renamed keeps the name it was given.
  await call(page, 'PATCH', `/spaces/${space}/categories/${c['Restaurants']}`, { name: 'Cantine' })
  await operation(page, space, courant, '-20.00', 'CHF', { category: c['Restaurants'] })
  await page.evaluate(() => localStorage.setItem('talent.language', 'en'))
  await page.goto('/reports')
  await expect(page.locator('.report-rows')).toContainText('Groceries')
  await expect(page.locator('.report-rows')).toContainText('Cantine')
  await expect(page.getByRole('button', { name: /^Groceries/ })).toBeVisible()
  await page.locator('.report-refine summary').click()
  await page.getByLabel('Compare with').selectOption('previous')
  await expect(page.getByRole('rowheader', { name: 'Groceries' })).toBeVisible()
})

test('a movement opened from its operation is read anew, and a failed reading says so', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const { space, holdings } = await securities(page, ['SEXA'])
  const body = { id: crypto.randomUUID(), holding_id: holdings[0], day: day(), kind: 'buy', quantity: '2', amount: money('100', 'USD') }
  const made = (await call<{ trades: { id: string; version: number }[] }>(page, 'POST', `/spaces/${space}/trades`, body)).trades[0]
  // The holding is read, and left: what follows stays in the same page.
  await page.goto(`/holdings/${holdings[0]}`)
  await expect(title(page, 'SEXA')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Opérations' }).click()
  await page.getByRole('link', { name: /Achat · SEXA/ }).click()
  await call(page, 'PUT', `/spaces/${space}/trades/${made.id}`, { ...body, id: made.id, version: made.version, quantity: '5' })

  await page.route((url) => url.pathname.endsWith(`/api/v1/spaces/${space}/holdings/${holdings[0]}`), (route) =>
    route.fulfill({ status: 500, contentType: 'application/problem+json', body: '{"code":"internal"}' }), { times: 1 })
  await page.getByRole('link', { name: 'Voir le mouvement' }).click()
  // Not the old one as if it were current, and no endless wait.
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByLabel('Quantité')).toHaveCount(0)
  await page.locator('.card').getByRole('button', { name: 'Réessayer' }).last().click()
  await expect(page.getByLabel('Quantité')).toHaveValue('5')
})

test('the target of a swap is reset with the holding', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const { space, id, holdings } = await securities(page, ['JAA', 'JBB'], 'crypto')
  // Something to give.
  await call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: holdings[1], day: day(), kind: 'in', quantity: '2', amount: money('10', 'USD') })
  await page.goto(`/accounts/${id}/trade?holding=${holdings[0]}`)
  await page.getByLabel('Mouvement').selectOption('swap')
  await page.getByLabel('Contre').selectOption(holdings[1])
  await page.locator('form select').first().selectOption(holdings[1])
  await page.getByLabel('Mouvement').selectOption('swap')
  await expect(page.getByLabel('Contre')).toHaveValue(holdings[0])
  await page.getByLabel('Quantité cédée').fill('1')
  await page.getByLabel('Quantité reçue').fill('1')
  await page.getByLabel(/^Valeur/).fill('10')
  const answered = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/trades'))
  await button(page, 'Enregistrer').click()
  // Entered: B for B is refused.
  expect((await answered).status()).toBe(201)
})

test('leaving the import stops after the file being written, and stays away', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban,
    opening_balance: money('1000'), opening_date: '2020-01-01',
  })
  const written = async () => (await call<{ operations: { payee?: string }[] }>(page, 'GET', `/spaces/${space}/operations`)).operations.length
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([camt('1-un.xml', iban, [[20, '-10.00', 'Un']]), camt('2-deux.xml', iban, [[2, '-20.00', 'Deux']])])
  await expect(title(page, 'Vérifier')).toBeVisible()
  const commits = await slowly(page, '**/imports/**/commit', 2000)
  await page.getByRole('button', { name: /sans doute$/ }).click()
  await expect.poll(() => commits.length).toBe(1)
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect.poll(written).toBe(1)
  await page.waitForTimeout(2000)
  expect(await written()).toBe(1)
  await expect(page).toHaveURL(/\/accounts$/)
})

test('leaving while the one file is written stays away', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban,
    opening_balance: money('1000'), opening_date: '2020-01-01',
  })
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([camt('1-un.xml', iban, [[20, '-10.00', 'Un']])])
  await expect(title(page, 'Vérifier')).toBeVisible()
  const commits = await slowly(page, '**/imports/**/commit')
  const done = page.waitForResponse((r) => r.url().endsWith('/commit'))
  await page.locator('.commit button').click()
  await expect.poll(() => commits.length).toBe(1)
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await done
  await page.waitForTimeout(1000)
  await expect(page).toHaveURL(/\/accounts$/)
})

test('Enter pressed twice saves a report once, and again after a failure', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie' })
  await page.goto('/reports')
  await button(page, 'Enregistrer le rapport').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Nom').fill('Courses')
  // The first answer is a failure: the next Enter must still send.
  await page.route('**/reports/saved', (route) => route.fulfill({ status: 500, contentType: 'application/problem+json', body: '{"code":"internal"}' }), { times: 1 })
  await dialog.getByLabel('Nom').press('Enter')
  await expect(dialog.getByRole('alert')).toBeVisible()
  const sent = await slowly(page, '**/reports/saved')
  await dialog.getByLabel('Nom').press('Enter')
  await dialog.getByLabel('Nom').press('Enter')
  await expect(dialog).toBeHidden()
  expect(sent).toHaveLength(1)
})

test('Enter pressed twice spends a recovery code once', async ({ page, server, authenticator }) => {
  const [code] = await register(page, server)
  await openApp(page)
  await page.context().clearCookies()
  await page.goto('/')
  await authenticator.replace()
  await button(page, 'Utiliser un code de secours').click()
  await page.getByLabel('Code de secours').fill(code)
  const sent = await slowly(page, '**/auth/recovery')
  await page.getByLabel('Code de secours').press('Enter')
  await page.getByLabel('Code de secours').press('Enter')
  await expect(title(page, 'Ajoutez une clé d’accès')).toBeVisible()
  expect(sent).toHaveLength(1)
})

test('without network, a total that the copy cannot make whole says from which day it is', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie' })
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  // The copy is there, not only its place.
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Boulangerie')
  await page.goto('/operations')
  const total = page.getByRole('region', { name: 'Total de la sélection' })
  await expect(total).toContainText('20,00')
  await expect(total).not.toContainText('Complet depuis')
  await context.setOffline(true)
  const complete = total.getByText(/^Complet depuis le \d\d\.\d\d\.\d{4}/)
  // No start: the books go further back than the copy.
  await page.reload()
  await expect(complete).toBeVisible()
  await page.goto('/operations?from=2000-01-01')
  await expect(complete).toBeVisible()
  // A range inside the copy is whole.
  await page.goto(`/operations?from=${day(-30)}`)
  await expect(total).toContainText('20,00')
  await expect(total).not.toContainText('Complet depuis')
})

test('without network, the month of the home page says it when the copy starts inside it', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  // A copy too large to hold the whole month.
  await page.route('**/copy', async (route) => {
    const answer = await route.fetch()
    if (answer.status() !== 200) return route.fulfill({ response: answer })
    await route.fulfill({ response: answer, json: { ...(await answer.json()), from: day() } })
  })
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  // The copy that has the account, not the one of before.
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Courant')
  await context.setOffline(true)
  await page.reload()
  await expect(page.locator('.home-month')).toContainText('Complet depuis')
  await page.unrouteAll({ behavior: 'ignoreErrors' })
})

test('a dialog keeps its scrolling, and forced colours keep the edges', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant')
  await page.goto('/operations')
  await button(page, 'Filtres').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toHaveCSS('overscroll-behavior-y', 'contain')
  await page.emulateMedia({ forcedColors: 'active' })
  await expect(dialog.getByRole('button', { name: 'Terminé' })).toHaveCSS('outline-style', 'solid')
  await page.goto('/reports')
  await expect(page.locator('.segments input:checked + span').first()).toHaveCSS('outline-style', 'solid')
})

test('a removed key is said to the device, with those that remain', async ({ page, server, authenticator }) => {
  await page.addInitScript(() => {
    const said: unknown[] = ((window as any).said = [])
    Object.assign(PublicKeyCredential, {
      signalAllAcceptedCredentials: async (options: unknown) => {
        said.push(options)
        throw new DOMException('', 'SecurityError')
      },
    })
  })
  await start(page, server)
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  const keys = page.getByRole('list', { name: 'Clés d’accès' }).getByRole('listitem')
  await expect(keys).toHaveCount(1)
  await authenticator.replace()
  await button(page, 'Ajouter une clé').click()
  await expect(keys).toHaveCount(2)
  await keys.first().getByRole('button', { name: /^Retirer/ }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Retirer la clé' }).click()
  await expect(keys).toHaveCount(1)
  // Its failure is never shown.
  await expect(page.getByRole('alert')).toHaveCount(0)
  const { id } = await call(page, 'GET', '/me')
  const { credentials } = await call<{ credentials: { id: string }[] }>(page, 'GET', '/me/credentials')
  expect(await page.evaluate(() => (window as any).said)).toEqual([
    { rpId: 'localhost', userId: Buffer.from(id.replaceAll('-', ''), 'hex').toString('base64url'), allAcceptedCredentialIds: credentials.map((c) => c.id) },
  ])
})

import type { Page } from '@playwright/test'
import { accessible, account, call, categories, day, drawnPng, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

const nav = (page: Page, name: string) => page.getByRole('navigation').getByRole('link', { name })
/** To the accounts inside the app, as a link would: the bar of a phone has none, and a reload would cut a save short. */
const toAccounts = (page: Page) =>
  page.evaluate(() => {
    history.pushState(null, '', '/accounts')
    dispatchEvent(new PopStateEvent('popstate'))
  })
/** Amounts as read: any kind of space is a space. */
const amount = (text: string) => new RegExp(text.replace(/[+]/g, '\\$&').replace(/ /g, '\\s'))
const card = (page: Page, name: string) => page.locator('.account').filter({ hasText: name })
const totals = (page: Page) => page.locator('.totals .money')

async function fillAccount(page: Page, name: string, balance: string, currency = 'CHF') {
  await page.getByLabel('Nom', { exact: true }).fill(name)
  await page.getByLabel('Devise').selectOption(currency)
  await page.getByLabel('Solde au départ').fill(balance)
  await button(page, 'Créer le compte').click()
}

test('first account', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await expect(page.getByText('Votre famille est créée')).toBeVisible()
  await page.getByRole('link', { name: 'Créer un compte' }).click()
  await expect(title(page, 'Nouveau compte')).toBeVisible()
  await expect(page.getByLabel('Devise')).toHaveValue('CHF')
  await fillAccount(page, 'Compte courant', '250')
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(card(page, 'Compte courant')).toContainText(amount('250,00 CHF'))
  await nav(page, 'Accueil').click()
  await expect(card(page, 'Compte courant')).toContainText(amount('250,00 CHF'))
  await expect(page.getByText('Aucune opération pour l’instant')).toBeVisible()
})

test('totals per currency', async ({ page, server, authenticator: _ }) => {
  // On a computer the column lists the accounts, and the home page does not again.
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await account(page, space, 'Espèces', 'CHF', '50.5', 'cash')
  await account(page, space, 'Euros', 'EUR', '300')
  const car = await account(page, space, 'Voiture', 'CHF', '14000', 'asset')
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, { accounts: [{ account_id: car.id, in_total: false }] })
  await page.goto('/check')

  await expect(totals(page)).toHaveText([amount('1 050,50 CHF'), amount('300,00 EUR')])
  await expect(card(page, 'Voiture')).toContainText('hors total')
  await page.goto('/accounts')
  await expect(totals(page)).toHaveText([amount('1 050,50 CHF'), amount('300,00 EUR')])
  await expect(card(page, 'Voiture')).toContainText('hors total')
})

test('on a phone the balances come before the buttons', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  await toAccounts(page)
  // An empty family: both ways in are in the page.
  const main = page.getByRole('main')
  await expect(main.getByRole('link', { name: 'Nouveau compte' })).toBeVisible()
  await expect(main.getByRole('link', { name: 'Importer' })).toBeVisible()

  const id = (await account(page, await spaceId(page), 'Courant', 'CHF', '1000')).id
  await page.reload()
  await expect(card(page, 'Courant')).toBeVisible()
  await expect(totals(page)).toHaveText([amount('1 000,00 CHF')])
  for (const name of ['Nouveau compte', 'Importer', 'Rapports', 'Ma bourse']) await expect(main.getByRole('link', { name })).toBeHidden()
  await button(page, 'Autres actions').click()
  await expect(page.getByRole('link', { name: 'Nouveau compte' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Importer' })).toBeVisible()
  await accessible(page, 'accounts on a phone')

  // The check of accessibility leaves the width of a computer.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/accounts/${id}`)
  const enter = page.getByRole('link', { name: 'Saisir une opération' })
  const fold = page.getByRole('heading', { name: 'Évolution du solde' })
  const top = async (of: typeof enter) => (await of.boundingBox())!.y
  expect(await top(page.locator('.hero-figure'))).toBeLessThan(await top(enter))
  expect(await top(enter)).toBeLessThan(await top(fold))
  const curve = page.getByRole('img', { name: /Courbe du solde/ })
  await expect(curve).toHaveCount(0)
  await fold.click()
  await expect(curve).toBeVisible()
  await expect(page.getByRole('link', { name: 'Modifier le compte' })).toBeHidden()
  await button(page, 'Autres actions').click()
  await expect(page.getByRole('link', { name: 'Modifier le compte' })).toBeVisible()
  await accessible(page, 'account on a phone')
})

test('month summary', async ({ page, server, authenticator: _ }) => {
  // The month is on the home page of a computer.
  await page.setViewportSize({ width: 1280, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  const chf = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const eur = (await account(page, space, 'Euros', 'EUR', '300')).id
  const c = await categories(page, space)
  await operation(page, space, chf, '-40.20', 'CHF', { payee: 'Marché du Pont', category: c['Alimentation'] })
  await operation(page, space, chf, '-1.80', 'CHF', { payee: 'Boulangerie', category: c['Alimentation'] })
  await operation(page, space, eur, '-9.60', 'EUR', { payee: 'Café des Tilleuls', category: c['Loisirs'] })
  await operation(page, space, chf, '6200', 'CHF', { payee: 'Atelier Nord', category: c['Salaire'] })
  await operation(page, space, chf, '-999', 'CHF', { payee: 'Avant', date: day(-40) })
  await operation(page, space, chf, '-777', 'CHF', { payee: 'Plus tard', date: day(40) })
  await page.reload()

  const month = new Intl.DateTimeFormat('fr', { month: 'long' }).format(new Date())
  const hero = page.locator('.home-month')
  await expect(hero).toContainText(`Dépensé en ${month}`)
  await expect(hero.locator('.spent .money')).toHaveText([amount('42,00 CHF'), amount('9,60 EUR')])
  await expect(hero.locator('.recv .money')).toHaveText([amount('6 200,00 CHF')])
  // The last operations: the newest first, none planned for later.
  const rows = page.locator('.op')
  await expect(rows).toHaveCount(5)
  await expect(page.getByRole('heading', { name: 'Aujourd’hui' })).toBeVisible()
  await expect(rows.filter({ hasText: 'Marché du Pont' })).toContainText('Alimentation · Courant')
  await expect(page.getByText('Plus tard')).toHaveCount(0)
})

test('opening balance', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await nav(page, 'Comptes').click()
  await page.getByRole('link', { name: 'Nouveau compte' }).click()
  await fillAccount(page, 'Courant', '12 EUR')
  const refusal = page.getByText('Saisissez seulement un montant, sans la devise.')
  await expect(refusal).toBeVisible()
  // Said in the colour of errors, like every other.
  expect(await refusal.evaluate((e) => getComputedStyle(e).color)).toBe('rgb(157, 35, 24)')
  await expect(page.getByLabel('Solde au départ')).toHaveValue('12 EUR')
  for (const [typed, reason] of [
    ['1,234.50', 'Un seul signe décimal'],
    ['999999999999999*10', 'trop grand'],
    ['1/0', 'division par zéro'],
  ]) {
    await page.getByLabel('Solde au départ').fill(typed)
    await button(page, 'Créer le compte').click()
    await expect(page.getByText(reason)).toBeVisible()
  }
  await page.getByLabel('Solde au départ').fill('1’234,50')
  await button(page, 'Créer le compte').click()
  await expect(card(page, 'Courant')).toContainText(amount('1 234,50 CHF'))

  await page.getByRole('link', { name: 'Nouveau compte' }).click()
  await fillAccount(page, 'Yens', '1200,5', 'JPY')
  await expect(page.getByText('JPY n’a pas de décimales.')).toBeVisible()
  await page.getByLabel('Solde au départ').fill('1200')
  await button(page, 'Créer le compte').click()
  await expect(card(page, 'Yens')).toContainText(amount('1 200 JPY'))

  await page.getByRole('link', { name: 'Nouveau compte' }).click()
  await page.getByLabel('Type').selectOption('card')
  await fillAccount(page, 'Carte', "-386,20")
  await expect(card(page, 'Carte')).toContainText(amount('−386,20 CHF'))
})

test('edit, arrange, hide', async ({ page, server, authenticator: _ }) => {
  // On a computer the column lists the accounts, and the home page does not again.
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Alpha', 'CHF', '10')
  await account(page, space, 'Beta', 'CHF', '20')
  await page.reload()
  await toAccounts(page)

  const names = page.locator('.account .name')
  await expect(names).toHaveText(['Alpha', 'Beta'])
  await button(page, 'Autres actions').click()
  await button(page, 'Changer l’ordre').click()
  // By keyboard, and the focus stays on the button even once it has nowhere left to go.
  await button(page, 'Monter Beta').focus()
  await page.keyboard.press('Enter')
  await expect(names).toHaveText(['Beta', 'Alpha'])
  await expect(button(page, 'Monter Beta')).toBeFocused()
  await page.reload()
  await expect(names).toHaveText(['Beta', 'Alpha'])

  await card(page, 'Alpha').getByRole('link').click()
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await page.getByLabel('Nom', { exact: true }).fill('Commun')
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Commun')).toBeVisible()
  await page.getByLabel('Groupe').fill('Au quotidien')
  await page.getByLabel('Compter dans le total').uncheck()
  await button(page, 'Enregistrer mon classement').click()
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
  await toAccounts(page)
  await expect(page.getByRole('heading', { name: 'Au quotidien' })).toBeVisible()
  await expect(card(page, 'Commun')).toContainText('hors total')
  await expect(totals(page)).toHaveText([amount('20,00 CHF')])

  await card(page, 'Commun').getByRole('link').click()
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await page.getByLabel('Masquer de l’accueil').check()
  await button(page, 'Enregistrer mon classement').click()
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
  await nav(page, 'Accueil').click()
  await expect(card(page, 'Beta')).toBeVisible()
  await expect(card(page, 'Commun')).toHaveCount(0)
  await toAccounts(page)
  await expect(page.getByRole('heading', { name: 'Masqués' })).toBeVisible()
  await expect(card(page, 'Commun')).toBeVisible()
})

const comeBack = (page: Page) => page.evaluate(() => void window.dispatchEvent(new Event('visibilitychange')))

test('a change from elsewhere shows, what is typed stays', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const { id } = await account(page, space, 'Courant', 'CHF', '10')
  await page.reload()
  await nav(page, 'Comptes').click()
  await card(page, 'Courant').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await page.getByLabel('Note', { exact: true }).fill('tapée ici')

  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { name: 'Ailleurs', note: 'écrite ailleurs' })
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, { accounts: [{ account_id: id, group: 'Maison' }] })
  await comeBack(page)
  await expect(page.getByLabel('Nom', { exact: true })).toHaveValue('Ailleurs')
  await expect(page.getByLabel('Groupe')).toHaveValue('Maison')
  await expect(page.getByLabel('Note', { exact: true })).toHaveValue('tapée ici')

  const sent = page.waitForResponse((r) => r.request().method() === 'PATCH')
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { name: 'Encore ailleurs' })
  await button(page, 'Enregistrer').click()
  await sent
  // The name changed elsewhere since it was shown is not written over.
  await expect(title(page, 'Encore ailleurs')).toBeVisible()
  await expect(page.getByLabel('Note', { exact: true })).toHaveValue('tapée ici')
})

test('remove the account number', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const { id } = await account(page, space, 'Courant')
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { iban: '12-3456-7' })
  await page.reload()
  await nav(page, 'Comptes').click()
  await card(page, 'Courant').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await page.getByLabel('Retirer le numéro enregistré').check()
  await button(page, 'Enregistrer').click()
  await expect(page.getByLabel('Retirer le numéro enregistré')).toHaveCount(0)
  const list = await call<{ accounts: { iban_last4?: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  expect(list.accounts[0].iban_last4).toBeUndefined()
})

// Without a service worker, so that the test can lose a request.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })

  test('figures too large, figures out of date', async ({ page, server, authenticator: _ }) => {
    await start(page, server)
    const space = await spaceId(page)
    const max = '999999999999999'
    const { id } = await account(page, space, 'Courant', 'CHF', max)
    const op = await operation(page, space, id, max, 'CHF')
    await call(page, 'POST', `/spaces/${space}/operations/${op.id}/clear`, { version: op.version })
    await page.reload()
    await nav(page, 'Comptes').click()
    await card(page, 'Courant').getByRole('link').click()
    await page.getByRole('link', { name: 'Modifier le compte' }).click()
    await expect(page.locator('.hero')).toContainText(/Pointé\s+Montant en CHF trop grand/)

    const stale = page.getByText('ne sont peut-être plus à jour')
    await expect(stale).toHaveCount(0)
    await page.route('**/api/v1/spaces/*/accounts', (route) => route.abort())
    // Again until it takes: the first return may join a request that was already under way.
    await expect(async () => {
      await comeBack(page)
      await expect(stale).toBeVisible({ timeout: 1000 })
    }).toPass()
    await expect(title(page, 'Courant')).toBeVisible()
    await page.unroute('**/api/v1/spaces/*/accounts')
    // The page also asks again by itself: the button may be gone before it is pressed.
    await button(page, 'Réessayer').click({ timeout: 2000 }).catch(() => {})
    await expect(stale).toHaveCount(0)
  })
})

test('the home page follows the day', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const { id } = await account(page, space, 'Courant')
  await operation(page, space, id, '-5', 'CHF', { payee: 'Marché' })
  const late = new Date()
  late.setHours(23, 59, 0, 0)
  await page.clock.install({ time: late })
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Aujourd’hui' })).toBeVisible()
  await page.clock.fastForward('02:00')
  await expect(page.getByRole('heading', { name: /^Hier/ })).toBeVisible()
})

test('close and reopen', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Livret', 'CHF', '35')
  await page.reload()
  await nav(page, 'Comptes').click()
  await card(page, 'Livret').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()

  await button(page, 'Clôturer').click()
  const dialog = page.getByRole('dialog', { name: 'Clôturer « Livret » ?' })
  await expect(dialog).toContainText(amount('Ce compte a encore 35,00 CHF'))
  await expect(dialog.getByRole('link', { name: 'Faire un virement' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Garder le compte' }).click()

  await page.getByLabel('Solde au départ').fill('0')
  await button(page, 'Enregistrer').click()
  await expect(page.locator('.hero')).toContainText(amount('0,00 CHF'))
  await button(page, 'Clôturer').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Clôturer le compte' }).click()
  await expect(page.getByText('Ce compte est clôturé. Son historique reste.')).toBeVisible()
  await nav(page, 'Comptes').click()
  await expect(page.getByRole('heading', { name: 'Clôturés' })).toBeVisible()

  await card(page, 'Livret').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await button(page, 'Rouvrir').click()
  await expect(button(page, 'Clôturer')).toBeVisible()
  await nav(page, 'Comptes').click()
  await expect(page.getByRole('heading', { name: 'Clôturés' })).toHaveCount(0)
})

test('delete', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const used = await account(page, space, 'Utilisé')
  await account(page, space, 'Vide')
  await operation(page, space, used.id, '-5', 'CHF')
  await page.reload()
  await nav(page, 'Comptes').click()

  await card(page, 'Utilisé').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await button(page, 'Supprimer').click()
  const confirm = page.getByRole('dialog').getByRole('button', { name: 'Supprimer le compte' })
  await confirm.click()
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('Clôturez-le plutôt')
  await page.keyboard.press('Escape')

  await nav(page, 'Comptes').click()
  await card(page, 'Vide').getByRole('link').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await button(page, 'Supprimer').click()
  await expect(page.getByRole('dialog', { name: 'Supprimer « Vide » ?' })).toBeVisible()
  await confirm.click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(card(page, 'Vide')).toHaveCount(0)
  await expect(card(page, 'Utilisé')).toBeVisible()
})

// Without a service worker, so that the test sees and answers every request.
test.describe(() => {
test.use({ serviceWorkers: 'block' })
  test('bank logo', async ({ page, server, authenticator: _ }) => {
    // On a computer the column lists the accounts, and the home page does not again.
    await page.setViewportSize({ width: 390, height: 844 })
    const violations: string[] = []
    page.on('console', (message) => /Content Security Policy|violates the following/i.test(message.text()) && violations.push(message.text()))
    // The browser does not show a test the body of these requests: it is read in the page.
    await page.addInitScript(() => {
      const send = window.fetch
      window.fetch = (input, init) => {
        if (input instanceof Request && input.method === 'PUT') {
          void input.clone().text().then((body) => Object.assign(window, { sent: body }))
        }
        return send(input, init)
      }
    })
    await start(page, server)
    const space = await spaceId(page)
    const id = (await account(page, space, 'Courant')).id
    await page.reload()
    await toAccounts(page)
    await card(page, 'Courant').getByRole('link').click()
    await button(page, 'Autres actions').click()
    await page.getByRole('link', { name: 'Modifier le compte' }).click()
    const shown = page.locator('.logo-picker img')
    const width = () => shown.evaluate((img: HTMLImageElement) => [img.naturalWidth, img.naturalHeight])

    // Nothing is found on a name that never resolves: one's own picture then, reduced here.
    await expect(page.getByLabel('Choisir une image')).toHaveCount(0)
    await page.getByLabel('Site de la banque').fill('banque.invalid')
    await button(page, 'Chercher le logo').click()
    await expect(page.getByRole('alert')).toContainText('Aucun logo n’a été trouvé')
    await page.getByLabel('Choisir une image').setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: drawnPng(900, 600, [20, 90, 200]) })
    await expect(shown).toHaveAttribute('src', new RegExp(`^/api/v1/spaces/${space}/logos/`))
    const body = await page.evaluate(() => (window as unknown as { sent: string }).sent)
    const png = Buffer.from(JSON.parse(body).image, 'base64')
    expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([192, 128])
    await expect.poll(width).toEqual([192, 128])

    await button(page, 'Retirer le logo').click()
    await expect(shown).toHaveCount(0)

    // A found logo: the search is answered here, with a picture that the server really holds.
    const path = `/spaces/${space}/accounts/${id}/logo`
    await page.route(`**/api/v1${path}`, async (route) => {
      const stored = await call<{ logo: string }>(page, 'PUT', path, { image: drawnPng(64, 64, [200, 40, 40]).toString('base64') })
      await route.fulfill({ json: { ...stored, site: 'banque.invalid' } })
    })
    await page.getByLabel('Site de la banque').fill('banque.invalid')
    await button(page, 'Chercher le logo').click()
    await expect.poll(width).toEqual([64, 64])
    expect(await page.evaluate(() => (window as unknown as { sent: string }).sent)).toBe('{"site":"banque.invalid"}')
    await nav(page, 'Accueil').click()
    await expect(card(page, 'Courant').locator('img')).toBeVisible()
    expect(violations).toEqual([])
  })

  test('one logo change at a time', async ({ page, server, authenticator: _ }) => {
    await start(page, server)
    const space = await spaceId(page)
    const { id } = await account(page, space, 'Courant')
    await call(page, 'PUT', `/spaces/${space}/accounts/${id}/logo`, { image: drawnPng(32, 32, [1, 2, 3]).toString('base64') })
    await page.reload()
    await toAccounts(page)
    await card(page, 'Courant').getByRole('link').click()
    await page.getByRole('link', { name: 'Modifier le compte' }).click()
    // A first search that finds nothing offers the file.
    await page.getByLabel('Site de la banque').fill('banque.invalid')
    await button(page, 'Chercher le logo').click()
    await expect(page.getByLabel('Choisir une image')).toBeEnabled()
    // A second one that is still under way: nothing else may start.
    let answer = () => {}
    const held = new Promise<void>((resolve) => (answer = resolve))
    await page.route(`**/accounts/${id}/logo`, async (route) => {
      await held
      await route.continue()
    })
    await button(page, 'Chercher le logo').click()
    await expect(page.getByLabel('Choisir une image')).toBeDisabled()
    await expect(button(page, 'Retirer le logo')).toBeDisabled()
    answer()
  })
})

/** An invented IBAN with its check digits right. */
function iban(country: string, rest: string) {
  const digits = [...`${rest}${country}00`].map((c) => parseInt(c, 36)).join('')
  return country + String(98n - (BigInt(digits) % 97n)).padStart(2, '0') + rest
}
const postFinance = iban('CH', '09000000000000001')

test.describe(() => {
  // So that the test answers the logo search itself, and nothing goes out.
  test.use({ serviceWorkers: 'block' })

  async function openForm(page: Page, server: Parameters<typeof start>[1]) {
    const asked: string[] = []
    await page.route('**/api/v1/spaces/*/accounts/*/logo', (route) => {
      asked.push(route.request().postData() ?? '')
      return route.fulfill({ status: 422, contentType: 'application/problem+json', json: { code: 'logo_not_found' } })
    })
    await start(page, server)
    await toAccounts(page)
    await page.getByRole('link', { name: 'Nouveau compte' }).click()
    return asked
  }
  const name = (page: Page) => page.getByLabel('Nom', { exact: true })
  const currency = (page: Page) => page.getByLabel('Devise')
  const site = (page: Page) => page.getByLabel('Site de la banque')
  const choose = (page: Page) => button(page, 'Pas d’IBAN : choisir la banque')

  test('a pasted IBAN fills the rest, and a logo not found blocks nothing', async ({ page, server, authenticator: _ }) => {
    const asked = await openForm(page, server)
    await page.getByLabel('IBAN').fill(postFinance.replace(/(.{4})/g, '$1 '))
    await expect(name(page)).toHaveValue('PostFinance AG')
    await expect(currency(page)).toHaveValue('CHF')
    await expect(site(page)).toHaveValue('postfinance.ch')
    await accessible(page, 'new account, recognised')
    // Another one takes the proposal with it, as long as nothing was typed.
    await page.getByLabel('IBAN').fill(iban('FR', '28233000000000000000001'))
    await expect(name(page)).toHaveValue('Revolut Bank UAB')
    await expect(currency(page)).toHaveValue('EUR')
    await page.getByLabel('Solde au départ').fill('12')
    await button(page, 'Créer le compte').click()
    await expect(card(page, 'Revolut Bank UAB')).toContainText(amount('12,00 EUR'))
    await expect(page.getByText('Aucun logo n’a été trouvé')).toBeVisible()
    expect(asked).toHaveLength(1)
  })

  test('what was typed stays', async ({ page, server, authenticator: _ }) => {
    const asked = await openForm(page, server)
    await name(page).fill('Mon compte')
    await currency(page).selectOption('GBP')
    await page.getByLabel('IBAN').fill(postFinance)
    await expect(site(page)).toHaveValue('postfinance.ch')
    await expect(name(page)).toHaveValue('Mon compte')
    await expect(currency(page)).toHaveValue('GBP')
    // Without a site, no logo is asked for.
    await site(page).fill('')
    await page.getByLabel('Solde au départ').fill('0')
    await button(page, 'Créer le compte').click()
    await expect(card(page, 'Mon compte')).toBeVisible()
    expect(asked).toEqual([])
  })

  test('an unknown bank, then no IBAN', async ({ page, server, authenticator: _ }) => {
    await openForm(page, server)
    await page.getByLabel('IBAN').fill(iban('CH', '00001000000000001'))
    await expect(page.getByText('Banque non reconnue')).toBeVisible()
    await expect(name(page)).toHaveValue('')
    await expect(currency(page)).toHaveValue('CHF')
    await page.getByLabel('IBAN').fill('')

    await choose(page).click()
    const dialog = page.getByRole('dialog', { name: 'Choisir la banque' })
    await dialog.getByLabel('Chercher').fill('societe generale s.a')
    await expect(dialog.getByRole('listitem')).toHaveCount(1)
    await dialog.getByLabel('Chercher').fill('zzzz')
    await expect(dialog).toContainText('Aucune banque ne correspond')
    await dialog.getByLabel('Chercher').fill('wells')
    await accessible(page, 'choosing a bank')
    await dialog.getByRole('button', { name: /Wells Fargo/ }).press('Enter')
    await expect(dialog).toHaveCount(0)
    await expect(name(page)).toHaveValue('Wells Fargo')
    await expect(currency(page)).toHaveValue('USD')
    await expect(site(page)).toHaveValue('wellsfargo.com')
  })

  test('without the list of banks the form works as before', async ({ page, server, authenticator: _ }) => {
    await page.route('**/banks.csv', (route) => route.abort())
    await openForm(page, server)
    await page.getByLabel('IBAN').fill(postFinance)
    await expect(currency(page)).toHaveValue('CHF')
    await expect(choose(page)).toHaveCount(0)
    await fillAccount(page, 'Courant', '5')
    await expect(card(page, 'Courant')).toContainText(amount('5,00 CHF'))
  })
})

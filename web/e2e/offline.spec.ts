// Reading and adding without network (tests 9, 27 and 30): nothing entered is lost or counted twice, and
// what a device keeps is shown to nobody else.
import type { Page } from '@playwright/test'
import { accessible, account, call, member, operation, share, spaceId, start, stored } from './app'
import { button, expect, installed, keepNothing, openApp, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })
// The device keeps data in the installed app only; in a tab, see tab.spec.ts.
test.beforeEach(({ context }) => installed(context))

const shots = process.env.TALENT_SHOTS
const shot = async (page: Page, name: string) => shots && (await page.screenshot({ path: `${shots}/${name}.png` }))

type Op = { id: string; amount: { amount: string }; payee?: string }
const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations

/** All the operations of the family, whoever may see them. */
const written = (server: Parameters<typeof start>[1], space: string) =>
  Number(server.sql(`SELECT count(*) FROM talent.operation WHERE space_id = '${space}'`))

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie' })
  await ready(page)
  return { space, courant }
}

/** The app as it is after an opening with network: the shell and the copy are on the device. */
async function ready(page: Page) {
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Boulangerie')
}

async function enter(page: Page, amount: string, payee: string) {
  await page.getByRole('navigation').getByRole('link', { name: 'Nouvelle opération' }).click()
  await page.getByLabel('Montant', { exact: true }).fill(amount)
  await page.getByLabel('Chez qui ?').fill(payee)
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Nouvelle opération')).toHaveCount(0)
}

const banner = (page: Page) => page.locator('.network')
const waiting = (page: Page) => page.locator('.waiting li')
const nav = (page: Page, name: string) => page.getByRole('navigation').getByRole('link', { name })
// The bar of a phone leads to « Vérifier », and from there to the lists.
const list = async (page: Page, name: 'opérations' | 'comptes') => {
  await nav(page, 'Vérifier').click()
  await page.getByRole('link', { name: `Tout voir : les ${name}` }).click()
}
// Chromium's emulation forgets, after a reload, that it was offline: it sends no event of its own.
const back = async (page: Page) => {
  await page.context().setOffline(false)
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
}

test('checking works without network', async ({ page, server, context, browser, authenticator: _ }) => {
  const { space } = await books(page, server)
  // An account of another, of which one sees the balance alone.
  const noe = await member(page, server, browser)
  const theirs = (await account(noe.page, space, 'Tirelire', 'CHF', '300')).id
  await share(noe.page, space, theirs, (await call<{ id: string }>(page, 'GET', '/me')).id, 'balance')
  await page.reload()
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Tirelire')
  await context.setOffline(true)
  await page.reload()
  await nav(page, 'Vérifier').click()
  const main = page.getByRole('main')
  await expect(page.locator('.hero .totals')).toContainText(/1.280,00\sCHF/)
  await expect(main.getByRole('link', { name: /Tirelire/ })).toContainText(/300,00\sCHF/)
  await expect(main.getByRole('link', { name: /Courant/ }).first()).toContainText(/980,00\sCHF/)
  await expect(main.locator('.op')).toContainText('Boulangerie')
  await expect(main.locator('.home-market')).toHaveCount(0)
  await expect(main.getByRole('link', { name: 'Chercher' })).toBeVisible()
  await accessible(page, 'check without network')
  await noe.context.close()
})

test('read and add without network, sent once each, and seen elsewhere', async ({ page, server, context, browser, authenticator: _ }) => {
  const { space } = await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect(banner(page)).toContainText(/Sans réseau · copie du \d+ \S+ à \d\d/)
  // The shortcuts of the column have the balances of the copy.
  const shortcut = async (balance: RegExp) => {
    await page.setViewportSize({ width: 1280, height: 844 })
    await expect(page.locator('.sidebar .shortcuts a', { hasText: 'Courant' })).toContainText(balance)
    await page.setViewportSize({ width: 390, height: 844 })
  }
  await shortcut(/980,00/)
  // The home page: the total from the copy, and nothing that only the server computes.
  await expect(page.locator('.situation')).toContainText(/980,00\sCHF/)
  await expect(page.locator('.situation')).not.toContainText('depuis')
  await expect(page.locator('.spark')).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Mon budget' })).toHaveCount(0)

  await enter(page, '12,50', 'Kiosque')
  await expect(page.getByText('Gardé sur cet appareil.')).toBeVisible()
  await enter(page, '7', 'Marché')
  await expect(waiting(page)).toHaveCount(2)
  await expect(banner(page)).toContainText('2 ajouts partiront')
  await nav(page, 'Vérifier').click()
  await expect(page.getByRole('main')).toContainText(/estimé\s+960,50/)
  await nav(page, 'Accueil').click()
  await shortcut(/estimé\s+960,50/)
  await shot(page, '1-home-offline')

  // Still there after the application is closed and opened again, without network.
  await page.reload()
  await expect(waiting(page)).toHaveCount(2)
  await list(page, 'opérations')
  await expect(waiting(page)).toHaveCount(2)
  await expect(page.locator('.op')).toHaveCount(1)
  await accessible(page, 'queue offline')
  await page.setViewportSize({ width: 390, height: 844 })
  await shot(page, '2-operations-offline')
  await page.locator('.op a').click()
  await expect(button(page, 'Modifier')).toBeDisabled()
  await expect(page.getByText('Cela demande le réseau.').first()).toBeVisible()
  await list(page, 'comptes')
  await expect(page.getByRole('main')).toContainText(/estimé\s+960,50/)
  await nav(page, 'Accueil').click()

  await back(page)
  await expect(waiting(page)).toHaveCount(0)
  await expect(banner(page)).not.toContainText('Sans réseau')
  await expect.poll(async () => (await entered(page, space)).map((o) => o.amount.amount).sort()).toEqual(['-12.50', '-20.00', '-7.00'])
  await expect.poll(() => stored(page, 'queue')).toEqual([])
  // Sent, then in the copy: without network again it is all there.
  await context.setOffline(true)
  await page.reload()
  await nav(page, 'Vérifier').click()
  await expect(page.getByRole('main')).toContainText('Kiosque')
  await expect(page.getByRole('main')).toContainText('Marché')
  await expect(waiting(page)).toHaveCount(0)

  const second = await browser.newContext({ baseURL: server.origin, storageState: await context.storageState(), locale: 'fr-CH' })
  const other = await second.newPage()
  await other.goto('/operations')
  await expect(other.locator('.op')).toHaveCount(3)
  await second.close()
})

// Without a service worker, so that the test can lose an answer.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })

  test('an answer lost after the writing, and two tabs, count once', async ({ page, server, context, authenticator: _ }) => {
    await start(page, server)
    const space = await spaceId(page)
    await account(page, space, 'Courant', 'CHF', '1000')
    await page.goto('/')
    let sent = 0
    let lose = true
    await context.route('**/operations', async (route) => {
      if (route.request().method() !== 'POST') return route.continue()
      sent++
      if (!lose) return route.continue()
      // Written, and the answer lost.
      await route.fetch()
      await route.abort()
    })
    await enter(page, '9', 'Kiosque')
    await expect(page.getByText('Gardé sur cet appareil.')).toBeVisible()
    expect(await stored(page, 'queue')).toHaveLength(1)

    const other = await context.newPage()
    await other.goto('/')
    await expect(title(other, 'Famille Exemple')).toBeVisible()
    lose = false
    const before = sent
    await Promise.all([page, other].map((tab) => tab.evaluate(() => window.dispatchEvent(new Event('online')))))
    await expect.poll(() => stored(page, 'queue')).toEqual([])
    // One tab sent it, once.
    expect(sent - before).toBe(1)
    expect((await entered(page, space)).map((o) => o.amount.amount)).toEqual(['-9.00'])
  })
})

test('a right taken away: the refusal shows what was typed, and is corrected', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const noe = await member(page, server, browser)
  await installed(noe.context)
  await share(page, space, courant, noe.id)
  await account(noe.page, space, 'Espèces', 'CHF', '50', 'cash')
  await account(noe.page, space, 'Voyage', 'EUR', '50', 'cash')
  await noe.page.evaluate(() => localStorage.clear())
  await ready(noe.page)

  await noe.context.setOffline(true)
  await noe.page.reload()
  await enter(noe.page, '4', 'Fontaine')
  const chosen = ((await stored(noe.page, 'queue'))[0].input as { account_id: string }).account_id
  // Whichever was proposed, the right on the shared account goes and the entry is on it.
  if (chosen !== courant) {
    await waiting(noe.page).getByRole('link', { name: /Modifier/ }).click()
    await noe.page.getByRole('button', { name: /Compte/ }).click().catch(() => {})
    await noe.page.getByLabel('Compte').selectOption(courant)
    await button(noe.page, 'Enregistrer').click()
    await expect(title(noe.page, 'Modifier l’opération')).toHaveCount(0)
  }
  await share(page, space, courant, noe.id, 'none')

  await back(noe.page)
  await expect(waiting(noe.page)).toContainText('Refusé.')
  await expect(waiting(noe.page)).toContainText('compte non accessible')
  await expect(waiting(noe.page)).toContainText('Fontaine')
  await expect(waiting(noe.page)).not.toContainText('Courant')
  await accessible(noe.page, 'refused entry')
  await noe.page.setViewportSize({ width: 390, height: 844 })
  await shot(noe.page, '3-refused')

  // No account is taken in its place: none is chosen, and nothing is saved before one is.
  await waiting(noe.page).getByRole('link', { name: /Modifier/ }).click()
  await expect(noe.page.getByLabel('Montant', { exact: true })).toHaveValue('4,00')
  await expect(noe.page.getByLabel('Compte')).toHaveValue('')
  await expect(noe.page.getByText('Choisissez un compte.')).toBeVisible()
  await expect(button(noe.page, 'Enregistrer')).toBeDisabled()
  await noe.page.getByLabel('Compte').selectOption({ label: 'Voyage (EUR)' })
  await expect(noe.page.getByText('La devise change : CHF devient EUR.')).toBeVisible()
  await button(noe.page, 'Enregistrer').click()
  await expect(noe.page.getByText('Enregistré : −4,00')).toBeVisible()
  await expect.poll(() => stored(noe.page, 'queue')).toEqual([])
  expect(written(server, space)).toBe(2)
  await noe.context.close()
})

test('another person on the same device sees nothing of the first', async ({ page, server, context, authenticator: _ }) => {
  const { space } = await books(page, server)
  const { url } = await call<{ url: string }>(page, 'POST', `/spaces/${space}/invitations`)
  await context.setOffline(true)
  await page.reload()
  await enter(page, '33,30', 'Secret')

  // Back, but what is sent does not arrive: the entry still waits at the sign-out.
  await context.route('**/api/v1/spaces/*/operations', (route) => (route.request().method() === 'POST' ? route.abort() : route.continue()))
  await back(page)
  await expect(banner(page)).not.toContainText('Sans réseau')
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await button(page, 'Se déconnecter').click()
  const dialog = page.getByRole('dialog', { name: '1 ajout n’est pas envoyé' })
  await expect(dialog).toBeVisible()
  await accessible(page, 'sign out with entries waiting')
  await page.setViewportSize({ width: 390, height: 844 })
  await shot(page, '4-sign-out')
  expect(await stored(page, 'queue')).toEqual([expect.not.objectContaining({ sent: true })])
  await button(page, 'Garder sur cet appareil et me déconnecter').click()
  await expect(title(page, 'Budget familial')).toBeVisible()
  expect(await stored(page, 'copy')).toEqual([])
  expect(await stored(page, 'queue')).toHaveLength(1)

  await context.unroute('**/api/v1/spaces/*/operations')
  await page.goto(url)
  await page.getByLabel('Votre prénom').fill('Noé')
  await button(page, 'Créer ma clé d’accès').click()
  await openApp(page)
  await expect(page.getByText('Des ajouts d’une autre personne attendent sur cet appareil.')).toBeVisible()
  await expect(waiting(page)).toHaveCount(0)
  for (const path of ['/', '/check', '/operations', '/accounts']) {
    await page.goto(path)
    await expect(page.getByRole('main')).not.toContainText(/Secret|Boulangerie|Courant|33,30/)
  }
  await expect.poll(async () => (await stored(page, 'copy')).length).toBe(1)
  expect(JSON.stringify(await stored(page, 'copy'))).not.toMatch(/Secret|Boulangerie|Courant/)
  // And not sent under their name.
  expect(await stored(page, 'queue')).toHaveLength(1)
  expect(written(server, space)).toBe(1)
})

test('a session that ended erases the copy, and keeps what waits', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await enter(page, '2', 'Kiosque')
  server.sql('DELETE FROM talent.session')
  await back(page)
  await expect(page.getByRole('dialog', { name: 'Reconnectez-vous' })).toBeVisible()
  await expect.poll(() => stored(page, 'copy')).toEqual([])
  expect(await stored(page, 'queue')).toHaveLength(1)
})

test('after thirty days without contact the copy is not shown, and the queue stays', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await enter(page, '3', 'Kiosque')
  await page.clock.setFixedTime(Date.now() + 29 * 24 * 3600_000)
  await page.reload()
  await nav(page, 'Vérifier').click()
  await expect(page.getByRole('main')).toContainText('Boulangerie')
  await page.clock.setFixedTime(Date.now() + 31 * 24 * 3600_000)
  await page.reload()
  await expect(title(page, 'Budget familial')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Hors ligne' })).toBeVisible()
  await expect(page.locator('body')).not.toContainText(/Boulangerie|Courant/)
  await expect.poll(() => stored(page, 'copy')).toEqual([])
  expect(await stored(page, 'queue')).toHaveLength(1)
})

test('a server restored to an earlier day: the copy follows it, the queue stays', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await enter(page, '5', 'Kiosque')
  // As a restore does: what was there is not there any more.
  server.sql('SET session_replication_role = replica; DELETE FROM talent.split; DELETE FROM talent.operation; DELETE FROM talent.change_log')
  await context.route('**/api/v1/spaces/*/operations', (route) => (route.request().method() === 'POST' ? route.abort() : route.continue()))
  await back(page)
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).not.toContain('Boulangerie')
  await expect(waiting(page)).toContainText('Kiosque')
  expect(await stored(page, 'queue')).toHaveLength(1)
})

test('where nothing can be kept, the app says so and works with the network', async ({ page, server, authenticator: _ }) => {
  await keepNothing(page)
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await page.goto('/')
  await expect(page.getByText('Rien ne peut être gardé sur cet appareil')).toBeVisible()
  await enter(page, '8', '')
  await expect(page.getByText('Enregistré : −8,00')).toBeVisible()
  expect((await entered(page, space)).length).toBe(1)
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await expect(page.getByText('Rien ne peut être gardé sur cet appareil')).toBeVisible()
})

/** Holds every entry that is sent until told to let it arrive or to lose it. */
async function holdSending(context: import('@playwright/test').BrowserContext) {
  let done!: (arrives: boolean) => void
  const verdict = new Promise<boolean>((resolve) => (done = resolve))
  await context.route('**/api/v1/spaces/*/operations', async (route) => {
    if (route.request().method() !== 'POST') return route.continue()
    return (await verdict) ? route.continue() : route.abort()
  })
  return done
}

test('an entry on its way can be neither changed nor erased', async ({ page, server, context, authenticator: _ }) => {
  const { space } = await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await enter(page, '9', 'Kiosque')
  const answer = await holdSending(context)
  await back(page)
  await expect(waiting(page)).toContainText('Envoi en cours')
  await expect(waiting(page).getByRole('button')).toHaveCount(0)
  await expect(waiting(page).getByRole('link')).toHaveCount(0)
  const [{ id }] = await stored(page, 'queue')
  const other = await context.newPage()
  await other.goto(`/operations/new?queued=${id}`)
  await expect(other.getByRole('status').filter({ hasText: 'Envoi en cours' })).toBeVisible()
  await expect(other.getByLabel('Montant', { exact: true })).toHaveCount(0)
  answer(true)
  // Lets go as soon as the answer comes: nothing left to correct.
  await expect(title(other, 'Toutes les opérations')).toBeVisible()
  await expect.poll(() => written(server, space)).toBe(2)
})

test('closing the form after the session ended gives the entry up', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await nav(page, 'Nouvelle opération').click()
  await page.getByLabel('Montant', { exact: true }).fill('6')
  await page.context().clearCookies()
  await button(page, 'Enregistrer').click()
  await expect(page.getByRole('dialog', { name: 'Reconnectez-vous' })).toBeVisible()
  expect(await stored(page, 'queue')).toHaveLength(1)
  await button(page, 'Se connecter avec ma clé d’accès').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button(page, 'Annuler').click()
  await expect.poll(() => stored(page, 'queue')).toEqual([])
  expect(written(server, space)).toBe(1)
})

test('what was deleted is gone from the copy too', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  await list(page, 'opérations')
  await page.locator('.op a').click()
  await button(page, 'Supprimer').click()
  await page.getByRole('dialog').getByRole('button', { name: /Supprimer/ }).click()
  await expect.poll(async () => JSON.stringify((await stored(page, 'copy'))[0].data).includes('"Boulangerie","payee_id"')).toBe(false)
  await context.setOffline(true)
  await page.reload()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(page.locator('.op')).toHaveCount(0)
})

test('an answer lost after the writing is not counted a second time', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  await context.route('**/api/v1/spaces/*/operations', async (route) => {
    if (route.request().method() !== 'POST') return route.continue()
    await route.fetch()
    await route.abort()
  })
  await enter(page, '30', 'Kiosque')
  await page.reload()
  // The balance of the server holds it: nothing is estimated on top, and it is not said to wait.
  await nav(page, 'Vérifier').click()
  await expect(page.getByRole('main')).toContainText('950,00')
  await expect(page.getByRole('main')).not.toContainText('estimé')
  await expect(waiting(page)).toHaveCount(0)
  // A sending may still be on its way: it ends with this test, without failing the next.
  await context.unrouteAll({ behavior: 'ignoreErrors' })
})

// Without a service worker, so that the page of one person can send under the session of another.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })

  test('a page of one person, left open, writes nothing under the session of another', async ({ page, server, context, browser, authenticator: _ }) => {
    // No service worker here: the books are not read without network.
    await start(page, server)
    const space = await spaceId(page)
    const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
    const noe = await member(page, server, browser)
    await installed(noe.context)
    await share(page, space, courant, noe.id)
    await page.goto('/')
    await context.route('**/api/v1/spaces/*/operations', (route) => (route.request().method() === 'POST' ? route.abort() : route.continue()))
    await enter(page, '11', 'Kiosque')
    await context.unroute('**/api/v1/spaces/*/operations')
    // The cookie changes, and this page is not told.
    await context.addCookies(await noe.context.cookies())
    const refused = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith('/operations'))
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    expect((await refused).status()).toBe(409)
    expect(written(server, space)).toBe(0)
    // The page finds out and shows the other person: the entry has not moved.
    await expect.poll(() => stored(page, 'queue').then((q) => q.length, () => -1)).toBe(1)
    await noe.context.close()
  })
})

test('removed from the family: its copy goes at once, and what was typed stays', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const noe = await member(page, server, browser)
  await installed(noe.context)
  await share(page, space, courant, noe.id)
  await ready(noe.page)
  server.sql(`SET session_replication_role = replica; DELETE FROM talent.account_access WHERE user_id = '${noe.id}'; DELETE FROM talent.membership WHERE user_id = '${noe.id}'`)
  await noe.page.evaluate(() => window.dispatchEvent(new Event('online')))
  await expect.poll(() => stored(noe.page, 'copy')).toEqual([])
  await expect(title(noe.page, 'Aucune famille')).toBeVisible()
  await noe.context.close()
})

test('erase and sign out without network: out at once, and on the server at the next contact', async ({ page, server, context, authenticator: _ }) => {
  await books(page, server)
  const { id } = await call(page, 'GET', '/me')
  const sessions = () => Number(server.sql(`SELECT count(*) FROM talent.session WHERE user_id = '${id}'`))
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await expect(button(page, 'Ajouter une clé')).toBeEnabled()
  await context.setOffline(true)
  await page.evaluate(() => window.dispatchEvent(new Event('offline')))
  // What needs the server is off, with the reason.
  await expect(page.getByRole('button', { name: 'Ajouter une clé' })).toBeDisabled()
  await list(page, 'opérations')
  await button(page, 'Autres actions').click()
  await expect(button(page, 'Défaire')).toBeDisabled()
  await list(page, 'comptes')
  await button(page, 'Autres actions').click()
  await expect(button(page, 'Nouveau compte')).toBeDisabled()
  await expect(button(page, 'Importer')).toBeDisabled()
  await page.keyboard.press('Escape')
  await enter(page, '1', 'Kiosque')
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await button(page, 'Se déconnecter').click()
  await button(page, 'Effacer et me déconnecter').click()
  // Signed out here: no book, no entry.
  await expect(page.getByRole('heading', { name: 'Hors ligne' })).toBeVisible()
  expect(await stored(page, 'copy')).toEqual([])
  expect(await stored(page, 'queue')).toEqual([])
  expect(sessions()).toBe(1)
  await context.setOffline(false)
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
  await expect(button(page, 'Se connecter avec ma clé d’accès')).toBeVisible()
  expect(sessions()).toBe(0)
})

test('without network « + » on an account of securities starts on money', async ({ page, server, context, authenticator: _ }) => {
  const { space } = await books(page, server)
  const broker = (await account(page, space, 'Cryptos', 'CHF', '100', 'invest')).id
  await page.reload()
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Cryptos')
  await context.setOffline(true)
  await page.goto(`/operations/new?account=${broker}`)
  await expect(page.getByRole('radio', { name: 'Argent' })).toBeChecked()
  await expect(page.getByLabel('Montant', { exact: true })).toBeVisible()
})

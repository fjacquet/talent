// Reading and adding without network (tests 9, 27 and 30): nothing entered is lost or counted twice, and
// what a device keeps is shown to nobody else.
import type { Page } from '@playwright/test'
import { accessible, account, call, member, operation, share, spaceId, start } from './app'
import { button, expect, keepNothing, openApp, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS
const shot = async (page: Page, name: string) => shots && (await page.screenshot({ path: `${shots}/${name}.png` }))

type Op = { id: string; amount: { amount: string }; payee?: string }
const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations

/** What the device keeps, as it is. */
const stored = (page: Page, store: 'copy' | 'queue') =>
  page.evaluate(
    (store) =>
      new Promise<Record<string, unknown>[]>((resolve, reject) => {
        const open = indexedDB.open('talent', 1)
        open.onerror = () => reject(open.error)
        open.onsuccess = () => {
          const all = open.result.transaction(store).objectStore(store).getAll()
          all.onsuccess = () => {
            open.result.close()
            resolve(all.result.filter((e) => e.key !== 'erased'))
          }
        }
      }),
    store,
  )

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
// Chromium's emulation forgets, after a reload, that it was offline: it sends no event of its own.
const back = async (page: Page) => {
  await page.context().setOffline(false)
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
}

test('read and add without network, sent once each, and seen elsewhere', async ({ page, server, context, browser, authenticator: _ }) => {
  const { space } = await books(page, server)
  await context.setOffline(true)
  await page.reload()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect(banner(page)).toContainText(/Sans réseau · copie du \d+ \S+ à \d\d/)
  await expect(page.getByRole('main')).toContainText('Boulangerie')

  await enter(page, '12,50', 'Kiosque')
  await expect(page.getByText('Gardé sur cet appareil.')).toBeVisible()
  await enter(page, '7', 'Marché')
  await expect(waiting(page)).toHaveCount(2)
  await expect(banner(page)).toContainText('2 ajouts partiront')
  await expect(page.locator('.account-grid')).toContainText(/estimé\s+960,50/)
  await shot(page, '1-home-offline')

  // Still there after the application is closed and opened again, without network.
  await page.reload()
  await expect(waiting(page)).toHaveCount(2)
  await nav(page, 'Opérations').click()
  await expect(waiting(page)).toHaveCount(2)
  await expect(page.locator('.op')).toHaveCount(1)
  await accessible(page, 'queue offline')
  await shot(page, '2-operations-offline')
  await page.locator('.op a').click()
  await expect(button(page, 'Modifier')).toBeDisabled()
  await expect(page.getByText('Cela demande le réseau.').first()).toBeVisible()
  await nav(page, 'Comptes').click()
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
  await share(page, space, courant, noe.id)
  await account(noe.page, space, 'Espèces', 'CHF', '50', 'cash')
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

  await waiting(noe.page).getByRole('link', { name: /Modifier/ }).click()
  await expect(noe.page.getByLabel('Montant', { exact: true })).toHaveValue('4,00')
  await button(noe.page, 'Enregistrer').click()
  await expect(noe.page.getByText('Enregistré : −4,00')).toBeVisible()
  await expect.poll(() => stored(noe.page, 'queue')).toEqual([])
  expect((await entered(noe.page, space)).map((o) => o.amount.amount)).toEqual(['-4.00'])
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
  await nav(page, 'Réglages').click()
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
  for (const screen of ['Accueil', 'Opérations', 'Comptes']) {
    await nav(page, screen).click()
    await expect(page.getByRole('main')).not.toContainText(/Secret|Boulangerie|Courant|33,30/)
  }
  await expect.poll(async () => (await stored(page, 'copy')).length).toBe(1)
  expect(JSON.stringify(await stored(page, 'copy'))).not.toMatch(/Secret|Boulangerie|Courant/)
  // And not sent under their name.
  expect(await stored(page, 'queue')).toHaveLength(1)
  expect((await entered(page, space)).length).toBe(0)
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
  await expect(page.getByRole('main')).toContainText('Boulangerie')
  await page.clock.setFixedTime(Date.now() + 31 * 24 * 3600_000)
  await page.reload()
  await expect(title(page, 'Budget familial')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Hors ligne' })).toBeVisible()
  await expect(page.locator('body')).not.toContainText(/Boulangerie|Courant/)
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
  await nav(page, 'Réglages').click()
  await expect(page.getByText('Rien ne peut être gardé sur cet appareil')).toBeVisible()
})

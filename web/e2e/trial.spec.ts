import { expect, test, type Page } from '@playwright/test'

test.use({ locale: 'fr-CH' })

// The values are read by their label, as the person doing the trial reads them.
const value = (page: Page, label: string) => page.locator(`dt:text-is("${label}") + dd`)

async function add(page: Page, text: string) {
  await page.getByLabel('Texte du nouvel ajout').fill(text)
  await page.getByRole('button', { name: 'Ajouter' }).click()
}

// A real date followed by the moment it was read: "no cookie received" must not pass for one.
const readDate = /^\d{1,2} \S+ \d{4}.*, lu le \d/

// What an app that iOS kept in memory does when it comes back: it asks again, without a reload.
async function askAgain(page: Page) {
  const answer = page.waitForResponse('**/essai/api/etat')
  await page.evaluate(() => dispatchEvent(new Event('online')))
  await answer
}

async function open(page: Page) {
  await page.goto('/essai')
  await expect(value(page, 'Dernier contact avec le serveur')).toHaveText(/\d/)
}

test('queues offline then sends once', async ({ page, context }) => {
  await open(page)
  await page.evaluate(() => navigator.serviceWorker.ready)
  await context.setOffline(true)
  await add(page, 'un')
  await add(page, 'deux')
  await expect(value(page, 'En attente')).toHaveText('2')

  await page.reload()
  await expect(page.getByRole('heading', { level: 1, name: 'Essai iPhone' })).toBeVisible()
  await expect(value(page, 'En attente')).toHaveText('2')
  await expect(page.getByRole('status').filter({ hasText: 'Hors ligne' })).toBeVisible()

  await context.setOffline(false)
  await expect(value(page, 'En attente')).toHaveText('0')
  await expect(value(page, 'Envoyés par ce téléphone')).toHaveText('2')
  await expect(value(page, 'Reçus par le serveur')).toHaveText('2')
  await page.reload()
  await expect(value(page, 'Date du cookie')).toHaveText(readDate)
})

test('reports a cookie lost after a good reading, and keeps reporting it', async ({ page, context }) => {
  await open(page)
  await page.reload()
  await expect(value(page, 'Date du cookie')).toHaveText(readDate)

  await context.clearCookies()
  await askAgain(page)
  await expect(value(page, 'Date du cookie')).toContainText('aucun cookie reçu')
  // The server has just set a new one: its date must not hide the loss.
  await askAgain(page)
  await expect(value(page, 'Date du cookie')).toContainText('aucun cookie reçu')
})

test.describe('unwell server', () => {
  test.use({ serviceWorkers: 'block' })

  test('keeps showing the local data on a 404', async ({ page }) => {
    await page.route('**/essai/api/**', (route) => route.fulfill({ status: 404, body: '404 page not found' }))
    await page.goto('/essai')
    await expect(page.getByRole('status').filter({ hasText: 'pas actif' })).toBeVisible()
    await expect(value(page, 'En attente')).toHaveText('0')
    await expect(value(page, 'Envoyés par ce téléphone')).toHaveText('0')
  })

  test('does not call a bad answer offline', async ({ page }) => {
    await page.route('**/essai/api/**', (route) => route.fulfill({ status: 502, body: '<h1>Bad gateway</h1>' }))
    await page.goto('/essai')
    await expect(page.getByRole('status').filter({ hasText: 'répond mal' })).toBeVisible()
    await expect(page.getByText('Hors ligne')).toHaveCount(0)
  })
})

test('shows unknown rather than zero when storage fails', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(window, 'indexedDB', { get: () => undefined }))
  await page.goto('/essai')
  await expect(page.getByRole('status').filter({ hasText: 'stockage' })).toBeVisible()
  for (const label of ['En attente', 'Envoyés par ce téléphone', 'Clé d’accès créée le']) {
    await expect(value(page, label)).toHaveText('inconnu')
  }
})

test.describe('lost response', () => {
  // A request the worker lets through cannot be intercepted reliably.
  test.use({ serviceWorkers: 'block' })

  test('keeps the item when the response is lost', async ({ page }) => {
    await open(page)
    let lost = 0
    await page.route('**/essai/api/ajouts', async (route) => {
      expect((await route.fetch()).status()).toBe(200)
      lost++
      await route.abort()
    })
    await add(page, 'perdu')
    await expect.poll(() => lost).toBe(1)
    await expect(value(page, 'En attente')).toHaveText('1')

    await page.unroute('**/essai/api/ajouts')
    await page.reload()
    await expect(value(page, 'En attente')).toHaveText('0')
    await expect(value(page, 'Envoyés par ce téléphone')).toHaveText('1')
    await expect(value(page, 'Reçus par le serveur')).toHaveText('1')
  })
})

test('creates a passkey, then uses it after a reload', async ({ page, context }) => {
  const cdp = await context.newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  })
  await open(page)
  await page.getByRole('button', { name: 'Créer la clé' }).click()
  await expect(value(page, 'Clé d’accès créée le')).not.toHaveText('jamais')
  await page.reload()
  await page.getByRole('button', { name: 'Utiliser la clé' }).click()
  await expect(value(page, 'Dernier usage réussi de la clé')).not.toHaveText('jamais')
  await expect(page.getByRole('status').filter({ hasText: 'La clé fonctionne' })).toBeVisible()

  // A stray tap must not replace the key under test.
  await page.getByRole('button', { name: 'Créer la clé' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'La clé existe déjà' })).toBeVisible()
  await page.getByRole('button', { name: 'Remplacer la clé' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'La clé est créée' })).toBeVisible()
})

test('copies a summary in both languages', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await open(page)
  await page.getByRole('button', { name: 'Copier le résumé' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Résumé copié' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('En attente : 0')

  await page.getByLabel('Langue').selectOption('en')
  await expect(page.getByRole('heading', { level: 1, name: 'iPhone trial' })).toBeVisible()
})

test('opens the trial from the installed icon, which starts on the home page', async ({ page, context }) => {
  // iOS keeps the start address of the manifest found in the HTML, whatever a script changes afterwards.
  await page.addInitScript(() => Object.defineProperty(navigator, 'standalone', { value: true }))
  await page.goto('/')
  await expect(value(page, 'Mode')).toHaveText('application installée')
  await expect(value(page, 'Dernier contact avec le serveur')).toHaveText(/\d/)

  await page.evaluate(() => navigator.serviceWorker.ready)
  await context.setOffline(true)
  await page.reload()
  await expect(page.getByRole('heading', { level: 1, name: 'Essai iPhone' })).toBeVisible()
})

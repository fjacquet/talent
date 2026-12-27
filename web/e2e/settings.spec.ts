import type { Page } from '@playwright/test'
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { button, expect, test, title, virtualAuthenticator } from './fixtures'

test.use({ locale: 'fr-CH' })

async function settings(page: Page) {
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await expect(title(page, 'Réglages')).toBeVisible()
}
const rows = (page: Page, section: string) => page.getByRole('list', { name: section }).getByRole('listitem')
const dialog = (page: Page) => page.getByRole('dialog')

test('sessions', async ({ page, server, authenticator: _, browser }) => {
  await page.goto(server.talent('invite-space'))
  await page.getByLabel('Votre prénom').fill('Alix')
  await page.getByLabel('Nom de votre famille').fill('Famille Exemple')
  await button(page, 'Créer ma clé d’accès').click()
  const code = await page.locator('.codes li').first().innerText()
  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  await button(page, 'Ouvrir Talent').click()

  const context = await browser.newContext({ baseURL: server.origin, extraHTTPHeaders: { 'X-Forwarded-For': '10.9.9.9' } })
  const other = await context.newPage()
  await call(other, 'POST', '/auth/recovery', { code })

  await settings(page)
  await expect(rows(page, 'Appareils connectés')).toHaveCount(2)
  await expect(rows(page, 'Appareils connectés').filter({ hasText: 'Cet appareil' })).toContainText('actif aujourd’hui')
  await page.getByRole('button', { name: /^Déconnecter/ }).click()
  await expect(rows(page, 'Appareils connectés')).toHaveCount(1)
  expect((await other.request.get('/api/v1/me')).status()).toBe(401)
  await context.close()
})

test('passkeys', async ({ page, server, authenticator }) => {
  await start(page, server)
  await settings(page)
  const keys = rows(page, 'Clés d’accès')
  await expect(keys).toHaveCount(1)
  await expect(keys.getByRole('button')).toHaveCount(0)
  await expect(page.getByText('C’est votre seule clé')).toBeVisible()

  await authenticator.replace()
  await button(page, 'Ajouter une clé').click()
  await expect(keys).toHaveCount(2)
  await keys.first().getByRole('button', { name: /^Retirer/ }).click()
  await dialog(page).getByRole('button', { name: 'Retirer la clé' }).click()
  await expect(keys).toHaveCount(1)
  await expect(keys.getByRole('button')).toHaveCount(0)
})

test('recovery codes', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  server.sql("UPDATE talent.session SET verified_at = now() - interval '1 hour'")
  await settings(page)
  const asked: string[] = []
  page.on('request', (request) => asked.push(new URL(request.url()).pathname))
  await button(page, 'Nouveaux codes').click()
  await expect(dialog(page)).toContainText('Les anciens codes ne fonctionneront plus.')
  await dialog(page).getByRole('button', { name: 'Créer de nouveaux codes' }).click()
  await expect(title(page, 'Vos dix codes de secours')).toBeVisible()
  await expect(page.locator('.codes li')).toHaveCount(10)
  expect(asked).toContain('/api/v1/auth/reauth/finish')
  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  await button(page, 'Terminé').click()
  await expect(page.getByText('10 sur 10 encore utilisables')).toBeVisible()
})

test('new codes stay until they are kept', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await settings(page)
  await button(page, 'Nouveaux codes').click()
  await dialog(page).getByRole('button', { name: 'Créer de nouveaux codes' }).click()
  await expect(title(page, 'Vos dix codes de secours')).toBeFocused()
  await expect(page.getByRole('navigation')).toHaveCount(0)
  // The browser's back button does not take them away either.
  await page.goBack()
  await expect(page.locator('.codes li')).toHaveCount(10)
  expect(await page.evaluate(() => !dispatchEvent(new Event('beforeunload', { cancelable: true })))).toBe(true)
  await page.emulateMedia({ media: 'print' })
  await expect(page.locator('.codes li').first()).toBeVisible()
  await page.emulateMedia({ media: 'screen' })
  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  await button(page, 'Terminé').click()
  await expect(page.getByRole('navigation')).toBeVisible()
  await expect(page.getByText('ne fonctionnent peut-être plus')).toHaveCount(0)
})

// Without a service worker, so that the test can lose the answers.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })

  test('new codes whose answer is lost', async ({ page, server, authenticator: _ }) => {
    await start(page, server)
    await settings(page)
    // The server does it, the answer never arrives.
    await page.route('**/api/v1/me/recovery-codes', async (route) => {
      await route.fetch()
      await route.abort()
    })
    await button(page, 'Nouveaux codes').click()
    await dialog(page).getByRole('button', { name: 'Créer de nouveaux codes' }).click()
    const warning = page.getByRole('alert').filter({ hasText: 'ne fonctionnent peut-être plus' })
    await expect(warning).toBeVisible()
    await expect(dialog(page)).toHaveCount(0)
    await page.reload()
    await expect(warning).toBeVisible()
    await page.unroute('**/api/v1/me/recovery-codes')
    await button(page, 'Nouveaux codes').click()
    await dialog(page).getByRole('button', { name: 'Créer de nouveaux codes' }).click()
    await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
    await button(page, 'Terminé').click()
    await expect(page.getByText('10 sur 10')).toBeVisible()
    await expect(warning).toHaveCount(0)
  })
})

test('language and theme', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await settings(page)
  await page.getByRole('radio', { name: 'Sombre' }).check({ force: true })
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  await page.getByLabel('Langue').selectOption('en')
  await expect(title(page, 'Settings')).toBeVisible()
  await page.reload()
  await expect(title(page, 'Settings')).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
})

test('categories', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant')).id
  const before = await categories(page, space)
  const { id: spent } = await operation(page, space, id, '-5', 'CHF', { category: before['Cadeaux'] })
  await settings(page)
  await page.getByRole('link', { name: 'Catégories' }).click()
  await expect(title(page, 'Catégories')).toBeVisible()

  // A subcategory takes the colour of its mother unless one says otherwise.
  await button(page, 'Nouvelle catégorie').click()
  await dialog(page).getByLabel('Nom').fill('Marché')
  await expect(dialog(page).getByRole('radio', { name: 'Gris' })).toBeChecked()
  await dialog(page).getByLabel('Dans').selectOption({ label: 'Alimentation' })
  await expect(dialog(page).getByRole('radio', { name: 'Vert', exact: true })).toBeChecked()
  await dialog(page).getByRole('radio', { name: 'Cadeau' }).check({ force: true })
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog(page)).toHaveCount(0)
  const row = page.getByRole('button', { name: /Marché/ })
  await expect(row.locator('.disc')).toHaveClass(/disc-green/)

  await row.click()
  await dialog(page).getByRole('radio', { name: 'Rose' }).check({ force: true })
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(row.locator('.disc')).toHaveClass(/disc-pink/)

  await page.getByRole('button', { name: /^Cadeaux/ }).click()
  await dialog(page).getByRole('button', { name: 'Supprimer' }).click()
  await dialog(page).getByLabel('Remplacer par').selectOption({ label: 'Sans catégorie' })
  await dialog(page).getByRole('button', { name: 'Supprimer la catégorie' }).click()
  await expect(dialog(page)).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Cadeaux/ })).toHaveCount(0)
  const now = await call<{ splits: { category_id?: string }[] }>(page, 'GET', `/spaces/${space}/operations/${spent}`)
  expect(now.splits[0].category_id).toBeUndefined()
})

test('licence of the icons', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await settings(page)
  await page.getByText('Icônes Lucide, licence ISC').click()
  await expect(page.getByText('Permission to use, copy, modify')).toBeVisible()
})

for (const [language, en] of [['fr', false], ['en', true]] as const) {
  test.describe(language, () => {
    test.use({ locale: en ? 'en-GB' : 'fr-CH' })

    test(`accessibility (${language})`, async ({ page, server }) => {
      test.slow()
      await virtualAuthenticator(page)
      const t = (fr: string, english: string) => (en ? english : fr)
      await page.goto(server.talent('invite-space'))
      await page.getByLabel(t('Votre prénom', 'Your first name')).fill('Alix')
      await page.getByLabel(t('Nom de votre famille', 'Your family’s name')).fill('Famille Exemple')
      await button(page, t('Créer ma clé d’accès', 'Create my passkey')).click()
      await page.getByLabel(t('J’ai mis ces codes en lieu sûr', 'I have put these codes somewhere safe')).check({ force: true })
      await button(page, t('Ouvrir Talent', 'Open Talent')).click()
      await page.getByRole('navigation').getByRole('link', { name: t('Réglages', 'Settings') }).click()
      await expect(page.getByRole('list', { name: t('Clés d’accès', 'Passkeys') }).getByRole('listitem')).toHaveCount(1)
      await page.getByText(t('Icônes Lucide, licence ISC', 'Lucide icons, ISC licence')).click()
      await accessible(page, 'settings')
      await button(page, t('Nouveaux codes', 'New codes')).click()
      await accessible(page, 'new codes')
      await page.keyboard.press('Escape')
      await page.getByRole('link', { name: t('Catégories', 'Categories') }).click()
      await expect(page.getByRole('button', { name: t('Alimentation Dépense', 'Food Expense') })).toBeVisible()
      await accessible(page, 'categories')
      await button(page, t('Nouvelle catégorie', 'New category')).click()
      await accessible(page, 'category')
      await page.keyboard.press('Escape')
      await page.getByRole('button', { name: t('Alimentation Dépense', 'Food Expense') }).click()
      await dialog(page).getByRole('button', { name: t('Supprimer', 'Delete') }).click()
      await accessible(page, 'delete category')
    })
  })
}

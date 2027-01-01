import type { Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { accessible, account, call, categories, day, dialog, entered, operation, spaceId, start } from './app'
import { button, expect, test, title, toScreen } from './fixtures'

test.use({ locale: 'fr-CH' })

async function settings(page: Page) {
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await expect(title(page, 'Réglages')).toBeVisible()
}
const rows = (page: Page, section: string) => page.getByRole('list', { name: section }).getByRole('listitem')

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
  await page.getByRole('main').getByRole('link', { name: 'Catégories' }).click()
  await expect(title(page, 'Catégories')).toBeVisible()

  // A subcategory takes the colour of its mother unless one says otherwise.
  await button(page, 'Nouvelle catégorie').click()
  await dialog(page).getByLabel('Nom').fill('Marché')
  await expect(dialog(page).getByRole('radio', { name: 'Gris' })).toBeChecked()
  await dialog(page).getByLabel(/^Dans(?! le dossier)/).selectOption({ label: 'Alimentation' })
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

test('known names', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant')
  await settings(page)
  await page.getByRole('main').getByRole('link', { name: 'Catégories' }).click()
  await page.getByRole('link', { name: 'Noms connus' }).click()
  const file = (name: string, text: string) => ({ name, mimeType: 'application/yaml', buffer: Buffer.from(text) })
  const choose = page.getByLabel('Importer mes noms connus')
  await choose.setInputFiles([
    file('categories.yaml', 'categories:\n  - name: Jardin\n    keywords: [pépinière]\n'),
    file('debtors.yaml', 'marché du pont: Courses\nlibrairie du lac: Livres\n'),
    file('notes.yaml', 'a: b'),
  ])
  const status = page.locator('.known-names').getByRole('status')
  await expect(status).toContainText('Importé. Noms : 1. Mots-clés : 1. Nouvelles catégories : 1.')
  await expect(status).toContainText('librairie du lac : Livres')
  await expect(status).toContainText('notes.yaml')

  // Changed, added and removed here, then out again.
  await page.getByRole('button', { name: /marché du pont/ }).click()
  await dialog(page).getByLabel('Catégorie').selectOption({ label: 'Cadeaux' })
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('button', { name: /marché du pont.*Cadeaux/ })).toBeVisible()
  await button(page, 'Nouveau nom').click()
  await dialog(page).getByLabel('Nom ou mot').fill('Kiosque-7 Gare')
  await dialog(page).getByLabel('Catégorie').selectOption({ label: 'Courses' })
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(dialog(page)).toHaveCount(0)
  const download = page.waitForEvent('download')
  await page.getByRole('link', { name: 'debtors.yaml' }).click()
  expect(readFileSync(await (await download).path(), 'utf8')).toBe('Kiosque-7 Gare: Courses\nmarché du pont: Cadeaux\n')
  await page.getByLabel('Chercher un nom').fill('kiosque 7')
  await expect(page.getByText('Noms et mots-clés : 1')).toBeVisible()
  await page.getByRole('button', { name: /Kiosque-7/ }).click()
  await dialog(page).getByRole('button', { name: 'Supprimer' }).click()
  await expect(page.getByText('Noms et mots-clés : 0')).toBeVisible()

  // Both serve at once in the entry form, and what one chooses is not touched.
  await page.goto('/operations/new')
  const payee = page.getByLabel('Chez qui ?')
  const chosen = (name: string) => page.locator('.cats').getByRole('radio', { name })
  await payee.fill('MARCHE DU PONT')
  await expect(chosen('Cadeaux')).toBeChecked()
  await payee.fill('Pépinière Exemple')
  await expect(chosen('Jardin')).toBeChecked()
  await page.locator('.cats label').filter({ hasText: 'Santé' }).click()
  await payee.fill('Marché du Pont')
  await expect(chosen('Santé')).toBeChecked()

  await page.goto('/settings/known-names')
  await choose.setInputFiles([file('debtors.yaml', '- faux')])
  await expect(page.getByRole('alert')).toBeVisible()
})

test('what is filed by hand reaches the known names, is settled, and changes many at once', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant')).id
  const c = await categories(page, space)
  const filed = (payee: string, category: string, date: string) => operation(page, space, courant, '-10', 'CHF', { payee, category: c[category], date })
  const under = async (category: string) => (await entered(page, space)).filter((o) => o.splits[0].category_id === c[category]).length
  const known = (name: string, category: string) => page.getByRole('button', { name: new RegExp(`${name}.*${category}`) })
  const bar = page.getByRole('region', { name: 'Noms choisis' })

  await filed('Boulanger', 'Courses', day(-3))
  await filed('Kiosque Exemple', 'Courses', day(-3))
  await toScreen(page, '/settings/known-names')
  await expect(known('Boulanger', 'Courses')).toBeVisible()
  await expect(known('Kiosque Exemple', 'Courses')).toBeVisible()

  // Filed otherwise since: to settle, and said so in « À faire ».
  await filed('Boulanger', 'Loisirs', day(-1))
  await filed('Kiosque Exemple', 'Santé', day())
  await page.goto('/todo')
  await expect(page.getByText('2 noms à trancher')).toBeVisible()
  await page.getByRole('link', { name: 'Voir : Noms à trancher' }).click()
  await expect(page.getByRole('heading', { name: 'À trancher' })).toBeVisible()
  await expect(page.getByText('Dans les noms connus : Courses. Dernière opération : Loisirs.')).toBeVisible()
  await accessible(page, 'à trancher')
  await button(page, 'Changer pour tous : Boulanger, Dépense').click()
  await expect(page.getByText('1 opération changée.')).toBeVisible()
  await expect(known('Boulanger', 'Loisirs')).toBeVisible()
  expect(await under('Loisirs')).toBe(2)
  await page.getByRole('checkbox', { name: 'Kiosque Exemple · Dépense' }).check()
  await button(page, 'Une seule fois pour le nom coché').click()
  await expect(page.getByRole('heading', { name: 'À trancher' })).toHaveCount(0)
  await expect(known('Kiosque Exemple', 'Courses')).toBeVisible()

  // A mistake: the operation goes back to what the name says.
  await filed('Boulanger', 'Cadeaux', day())
  await page.reload()
  await button(page, 'Remettre en Loisirs : Boulanger, Dépense').click()
  await expect(page.getByText('1 opération changée.')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'À trancher' })).toHaveCount(0)
  expect(await under('Loisirs')).toBe(3)

  // Many at once, by the keyboard too.
  await button(page, 'Sélectionner').click()
  await button(page, 'Tout cocher').click()
  await expect(bar).toContainText('2 choisis')
  await page.getByLabel('Chercher un nom').fill('boul')
  await expect(bar).toContainText('0 choisi')
  await page.getByLabel('Chercher un nom').fill('')
  await page.getByRole('checkbox', { name: /Boulanger/ }).focus()
  await page.keyboard.press('Space')
  await page.getByRole('checkbox', { name: /Kiosque Exemple/ }).check()
  await accessible(page, 'noms choisis')
  await bar.getByRole('button', { name: 'Catégorie' }).click()
  await dialog(page).getByLabel('Catégorie').selectOption({ label: 'Cadeaux' })
  await expect(dialog(page).getByRole('checkbox', { name: 'Reclasser aussi les opérations passées' })).toBeChecked()
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByText(/2 noms changés\. \d+ opérations changées\./)).toBeVisible()
  await expect(known('Boulanger', 'Cadeaux')).toBeVisible()
  expect(await under('Cadeaux')).toBeGreaterThan(0)

  // One name, from its own editor.
  await known('Boulanger', 'Cadeaux').click()
  await dialog(page).getByLabel('Catégorie').selectOption({ label: 'Courses' })
  await dialog(page).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(known('Boulanger', 'Courses')).toBeVisible()
  expect(await under('Courses')).toBeGreaterThan(0)
  await button(page, 'Sélectionner').click()
  await button(page, 'Tout cocher').click()
  await bar.getByRole('button', { name: 'Supprimer' }).click()
  await expect(dialog(page)).toContainText('Supprimer 2 noms ?')
  await accessible(page, 'supprimer des noms')
  await dialog(page).getByRole('button', { name: 'Supprimer' }).click()
  await expect(page.getByText('Noms et mots-clés : 0')).toBeVisible()

  // What was filed by hand and is no longer in the list is offered at once.
  await expect(page.getByText('2 noms à ajouter')).toBeVisible()
  await accessible(page, 'noms à ajouter')
  await button(page, 'Tout ajouter').click()
  await expect(page.getByText('2 noms ajoutés.')).toBeVisible()
  await expect(page.getByText('Noms et mots-clés : 2')).toBeVisible()
})

test('licence of the icons, and the version', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await settings(page)
  await page.getByText('Icônes Lucide, licence ISC').click()
  await expect(page.getByText('Permission to use, copy, modify')).toBeVisible()
  const version = page.getByRole('link', { name: /^Version \d+\.\d+\.\d+$/ })
  await expect(version).toHaveAttribute('href', `https://github.com/fjacquet/talent/releases/tag/v${(await version.textContent())!.split(' ')[1]}`)
})

test('licences of the third-party software', async ({ page, server, authenticator: _ }) => {
  // The committed file is what the image serves: it must follow the dependencies.
  const web = fileURLToPath(new URL('..', import.meta.url))
  const current = execFileSync('node', ['licences.mjs'], { cwd: web, encoding: 'utf8', maxBuffer: 1 << 24 })
  expect(readFileSync(join(web, 'public/third-party-licences.txt'), 'utf8') === current, 'run `npm run licences`').toBe(true)

  await start(page, server)
  await settings(page)
  // With the service worker in charge, which must not answer with the application.
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  for (const [language, name] of [['fr', 'Licences des logiciels tiers'], ['en', 'Third-party licences']]) {
    await page.getByRole('combobox', { name: /^(Langue|Language)$/ }).selectOption(language)
    const [opened] = await Promise.all([page.waitForEvent('popup'), page.getByRole('link', { name }).click()])
    await expect(opened.locator('body')).toContainText('licences of the third-party software')
    await expect(opened.locator('body')).toContainText('react-aria-components')
    await expect(opened.locator('body')).toContainText('github.com/jackc/pgx/v5')
    await opened.close()
  }
})

test('what the opening balance means', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await page.goto('/accounts/new')
  await expect(page.getByLabel('Date de départ')).toHaveAccessibleDescription(/avant les opérations que vous saisirez/)
  await page.goto('/settings')
  await page.getByLabel('Langue').selectOption('en')
  // Its texts are loaded first: the next page would still be in French.
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  const space = await spaceId(page)
  const { id } = await account(page, space, 'Courant')
  await page.goto(`/accounts/${id}/edit`)
  await expect(page.getByLabel('Start date')).toHaveAccessibleDescription(/before the operations you will enter/)
})

test('the last backup', async ({ page, server, context, authenticator: _ }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  await account(page, await spaceId(page), 'Courant')
  const made = (ago: string) =>
    server.sql(`INSERT INTO talent.last_backup (at) VALUES (now() - interval '${ago}') ON CONFLICT (one) DO UPDATE SET at = excluded.at`)
  const line = page.getByText(/sauvegarde|backup/i)
  const home = async () => {
    await toScreen(page, '/')
    await expect(page.getByRole('heading', { name: 'Ma situation' })).toBeVisible()
  }

  // Never made: nothing anywhere.
  server.sql('DELETE FROM talent.last_backup')
  await settings(page)
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Moi', 'Famille', 'Cet appareil'])
  await expect(line).toHaveCount(0)

  made('40 minutes')
  await home()
  await expect(line).toHaveCount(0)
  await settings(page)
  await expect(line).toHaveText(/^Dernière sauvegarde : il y a 40\smin$/)

  made('3 hours')
  await home()
  await expect(line).toHaveText(/^Dernière sauvegarde : il y a 3\sh\. À vérifier sur le serveur\.$/)
  await settings(page)
  await expect(line).toHaveText(/il y a 3\sh\. À vérifier/)

  made('5 days')
  await home()
  await expect(line).toHaveText(/il y a 5\sj\. À vérifier/)
  await settings(page)
  await page.getByLabel('Langue').selectOption('en')
  await expect(line).toHaveText(/^Last backup: 5 days ago\. Check the server\.$/)

  // Without network the age of an old answer says nothing: no line.
  await context.setOffline(true)
  await toScreen(page, '/')
  // Said again: an answer that was still on its way says that the server is there.
  await expect(async () => {
    await page.evaluate(() => window.dispatchEvent(new Event('offline')))
    await expect(page.getByRole('status').filter({ hasText: /offline|network/i })).toBeVisible({ timeout: 500 })
  }).toPass()
  await expect(line).toHaveCount(0)
  server.sql('DELETE FROM talent.last_backup')
})

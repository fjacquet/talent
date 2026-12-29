// What the final review of the web interface found.
import type { Page } from '@playwright/test'
import { call, member, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { button, expect, installed, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (
    await call(page, 'POST', `/spaces/${space}/accounts`, {
      name: 'Courant', type: 'current', currency: 'CHF', iban,
      opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2020-01-01',
    })
  ).id
  return { space, courant }
}

const nav = (page: Page, name: string) => page.getByRole('navigation').getByRole('link', { name })
const choose = (page: Page, ...files: ReturnType<typeof camt>[]) => page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles(files)

async function importFiles(page: Page, ...files: ReturnType<typeof camt>[]) {
  await nav(page, 'Opérations').click()
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Importer' }).click()
  await choose(page, ...files)
  await expect(title(page, 'Vérifier')).toBeVisible()
  await page.locator('.commit button').click()
  await expect(title(page, 'Importé')).toBeVisible()
}

test('after a change of person, going back shows nothing of the one before', async ({ page, server, context, browser, authenticator: _ }) => {
  await books(page, server)
  const noe = await member(page, server, browser)
  await page.goto('/')
  await nav(page, 'Opérations').click()
  await page.getByRole('searchbox').fill('motsecret')
  await expect(page).toHaveURL(/q=motsecret/)
  await importFiles(page, camt('releve-secret.xml', iban, [[3, '-12.00', 'Kiosque']], '8778.00'))
  // The wheel is on the screens of the menu.
  await nav(page, 'Accueil').click()
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await button(page, 'Se déconnecter').click()
  await expect(title(page, 'Budget familial')).toBeVisible()

  // The other person, in the same window.
  await context.addCookies(await noe.context.cookies())
  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  for (let n = 0; n < 8; n++) {
    await page.goBack()
    await page.waitForTimeout(400)
    expect(page.url(), `step ${n}`).not.toContain('motsecret')
    await expect(page.locator('body'), `step ${n}`).not.toContainText(/releve-secret|motsecret|8\D?766|Courant/)
  }
  await noe.context.close()
})

test('one lost answer: the screen comes back by itself, and a dialog can still be closed', async ({ page, server, context, authenticator: _ }) => {
  test.slow()
  const { courant } = await books(page, server)
  let lost = 1
  await context.route('**/api/v1/spaces/**', (route) => {
    if (route.request().method() === 'GET' || lost-- <= 0) return route.continue()
    return route.abort()
  })
  await page.goto(`/accounts/${courant}/edit`)
  const name = page.getByLabel('Nom', { exact: true })
  await name.fill('Courant commun')
  await page.locator('form').filter({ has: name }).getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('alert').first()).toContainText('Le serveur ne répond pas')
  // The server is there: asked again without anything being touched.
  await expect(name).toBeEnabled({ timeout: 12_000 })
  await expect(name).toHaveValue('Courant commun')

  await page.goto('/settings/categories')
  await button(page, 'Nouvelle catégorie').click()
  await page.getByRole('dialog').getByLabel('Nom').fill('Essai')
  lost = 1
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible()
  await expect(page.getByRole('dialog').getByRole('button', { name: 'Annuler' })).toBeEnabled({ timeout: 1000 })
})

test('signing in again from the dialog brings the copy back', async ({ page, server, authenticator: _ }) => {
  await installed(page)
  await books(page, server)
  const copies = () =>
    page.evaluate(
      () =>
        new Promise<number>((resolve) => {
          const open = indexedDB.open('talent', 1)
          open.onsuccess = () => {
            const all = open.result.transaction('copy').objectStore('copy').getAll()
            all.onsuccess = () => {
              open.result.close()
              resolve(all.result.filter((c) => c.key !== 'erased').length)
            }
          }
        }),
    )
  await page.goto('/')
  await expect.poll(copies).toBe(1)
  const { id } = await call(page, 'GET', '/me')
  server.sql(`DELETE FROM talent.session WHERE user_id = '${id}'`)
  await nav(page, 'Comptes').click()
  await expect(page.getByRole('dialog', { name: 'Reconnectez-vous' })).toBeVisible()
  await expect.poll(copies).toBe(0)
  await button(page, 'Se connecter avec ma clé d’accès').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect.poll(copies).toBe(1)
})

test('a new account is not made twice after a lost answer', async ({ page, server, context, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  let lost = 1
  await context.route('**/api/v1/spaces/*/accounts', async (route) => {
    if (route.request().method() !== 'POST' || lost-- <= 0) return route.continue()
    // Written, and the answer lost.
    await route.fetch()
    await route.abort()
  })
  await nav(page, 'Comptes').click()
  await page.getByRole('link', { name: 'Nouveau compte' }).click()
  await page.getByLabel('Nom', { exact: true }).fill('Épargne')
  await page.getByLabel('Solde au départ').fill('500')
  await button(page, 'Créer le compte').click()
  await expect(page.getByRole('alert')).toContainText('Le serveur ne répond pas')
  await button(page, 'Créer le compte').click({ timeout: 15_000 })
  await expect(title(page, 'Comptes')).toBeVisible()
  const list = await call<{ accounts: { name: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  expect(list.accounts.map((a) => a.name)).toEqual(['Épargne'])
})

test('between two files, no link of the page leaves the import', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await page.goto('/')
  await importFiles(
    page,
    camt('janvier.xml', iban, [[40, '-12.00', 'Kiosque']]),
    camt('fevrier.xml', iban, [[10, '-13.00', 'Librairie']]),
  )
  const main = page.getByRole('main')
  await expect(button(page, 'Fichier suivant (2 sur 2)')).toBeVisible()
  await expect(main.getByRole('link')).toHaveCount(0)
  await button(page, 'Fichier suivant (2 sur 2)').click()
  await page.locator('.commit button').click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(main.getByRole('link', { name: /sans catégorie/ })).toBeVisible()
})

test('after a removed row the focus stays on the screen', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await page.goto('/settings/family')
  await button(page, 'Inviter une personne').click()
  await page.getByRole('list', { name: 'Invitations en attente' }).getByRole('button', { name: /^Retirer/ }).press('Enter')
  await expect(page.getByRole('list', { name: 'Invitations en attente' })).toHaveCount(0)
  await expect.poll(() => page.evaluate(() => document.activeElement?.tagName)).toBe('H1')
})

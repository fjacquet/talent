// Two people of one family, each on a device of their own: invite, join, share, withdraw, leave.
import type { Browser, Page } from '@playwright/test'
import en from '../src/i18n/en.json' with { type: 'json' }
import fr from '../src/i18n/fr.json' with { type: 'json' }
import { accessible, account, call, member, operation, share, spaceId, start } from './app'
import { button, expect, openApp, register, test, title, virtualAuthenticator, type Server, toScreen } from './fixtures'

test.use({ locale: 'fr-CH' })

const dialog = (page: Page) => page.getByRole('dialog')
const family = async (page: Page) => {
  await page.goto('/settings/family')
  await expect(title(page, 'Famille')).toBeVisible()
}

async function device(server: Server, browser: Browser, address: string) {
  const context = await browser.newContext({ baseURL: server.origin, extraHTTPHeaders: { 'X-Forwarded-For': address }, locale: 'fr-CH' })
  const page = await context.newPage()
  await virtualAuthenticator(page)
  return { context, page }
}

/** Picks the right of a person in the dialog of the sharing screen, warning included. */
async function give(page: Page, name: string, level: string, warns = false) {
  await button(page, `Modifier : ${name}`).click()
  await dialog(page).getByRole('radio', { name: level, exact: true }).check()
  if (warns) {
    await button(page, 'Continuer').click()
    await expect(dialog(page)).toContainText('Cette personne verra tout l’historique de ce compte, notes comprises.')
    await expect(dialog(page)).toContainText('1 de vos tiers privés deviendra commun')
    await button(page, 'Donner ce droit').click()
  } else {
    await button(page, 'Enregistrer').click()
  }
  await expect(dialog(page)).toHaveCount(0)
}

test('invite, join a second family, share at each level, withdraw, leave', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const secret = (await account(page, space, 'Cagnotte secrète', 'CHF', '7777')).id
  const joint = (await account(page, space, 'Commun', 'CHF', '100')).id
  await operation(page, space, joint, '-12', 'CHF', { payee: 'Boulangerie' })
  await operation(page, space, secret, '-13', 'CHF', { payee: 'Fleuriste caché' })

  // The link, from the screen, once.
  await family(page)
  await expect(page.getByText('Elle ne verra aucun compte')).toBeVisible()
  await button(page, 'Inviter une personne').click()
  const link = await page.getByLabel('Lien d’invitation').inputValue()
  // A refused copy says so, and nothing of a passkey.
  await page.evaluate(() => (navigator.clipboard.writeText = () => Promise.reject(new DOMException('', 'NotAllowedError'))))
  await button(page, 'Copier').click()
  await expect(page.locator('.toast')).toContainText('La copie n’a pas fonctionné.')
  await expect(page.getByRole('list', { name: 'Invitations en attente' }).getByRole('listitem')).toHaveCount(1)
  await page.reload()
  await expect(page.getByRole('list', { name: 'Invitations en attente' })).toBeVisible()
  await expect(page.getByLabel('Lien d’invitation')).toHaveCount(0)

  // Noé has a family of their own already.
  const noe = await device(server, browser, '10.7.0.1')
  await register(noe.page, server, 'Noé', 'Famille Noé')
  await openApp(noe.page, 'Famille Noé')
  await account(noe.page, await spaceId(noe.page), 'Chez Noé')
  await noe.page.goto(link)
  await expect(title(noe.page, 'Invitation dans l’espace « Famille Exemple »')).toBeVisible()
  await button(noe.page, 'Rejoindre la famille').click()
  await expect(title(noe.page, /^Famille Exemple$/)).toBeVisible()
  const { id: noeID } = await call(noe.page, 'GET', '/me')

  // Nothing private: no account, no payee, the same answer as for what does not exist.
  await noe.page.goto('/accounts')
  await expect(title(noe.page, 'Comptes')).toBeVisible()
  for (const text of ['Cagnotte', 'Commun', 'Chez Noé']) await expect(noe.page.getByText(text)).toHaveCount(0)
  expect((await noe.page.request.get(`/api/v1/spaces/${space}/accounts/${joint}/access`)).status()).toBe(404)
  await noe.page.goto(`/accounts/${secret}/share`)
  await expect(noe.page).toHaveURL(/\/accounts$/)

  await page.goto(`/accounts/${joint}`)
  await page.getByRole('link', { name: 'Partage' }).click()
  await expect(page.getByText('Vous êtes le seul titulaire')).toBeVisible()
  await expect(button(page, 'Modifier : Alix (vous)')).toHaveCount(0)

  await give(page, 'Noé', 'Solde seul')
  await noe.page.goto(`/accounts/${joint}`)
  await expect(noe.page.getByText('seulement le solde')).toBeVisible()
  await expect(noe.page.getByText('Boulangerie')).toHaveCount(0)

  await give(page, 'Noé', 'Lecture', true)
  await noe.page.reload()
  await expect(noe.page.getByText('Boulangerie')).toBeVisible()
  await expect(noe.page.getByRole('link', { name: 'Saisir une opération' })).toHaveCount(0)
  await expect(noe.page.getByRole('link', { name: 'Partage' })).toHaveCount(0)

  // A transfer from the private account: the arrival, and nothing of where it came from.
  const money = { amount: '5.00', currency: 'CHF' }
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID(),
    from: secret, to: joint, sent: money, received: money, date: new Date().toLocaleDateString('sv'),
  })
  await noe.page.reload()
  await expect(noe.page.getByText('compte non partagé')).toBeVisible()
  await expect(noe.page.getByText(/Cagnotte|Fleuriste/)).toHaveCount(0)

  // With the keyboard alone.
  await button(page, 'Modifier : Noé').focus()
  await page.keyboard.press('Enter')
  await dialog(page).getByRole('radio', { name: 'Lecture', exact: true }).focus()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(dialog(page)).toHaveCount(0)
  await noe.page.reload()
  await expect(noe.page.getByRole('link', { name: 'Saisir une opération' })).toBeVisible()

  await give(page, 'Noé', 'Titulaire')
  await noe.page.reload()
  await expect(noe.page.getByRole('link', { name: 'Partage' })).toBeVisible()

  // Withdrawn: gone at once, without a reload of the whole app.
  await give(page, 'Noé', 'Aucun')
  await toScreen(noe.page, '/accounts')
  await expect(title(noe.page, 'Comptes')).toBeVisible()
  await expect(noe.page.getByText('Commun')).toHaveCount(0)
  expect((await noe.page.request.get(`/api/v1/spaces/${space}/operations`)).ok()).toBe(true)

  // Two families, one at a time; the choice is kept on the device.
  await noe.page.goto('/settings')
  await noe.page.getByLabel('Famille affichée').selectOption({ label: 'Famille Noé' })
  await expect(title(noe.page, /^Famille Noé$/)).toBeVisible()
  await expect(noe.page.getByText(/Commun|Boulangerie/)).toHaveCount(0)
  await noe.page.reload()
  await expect(title(noe.page, /^Famille Noé$/)).toBeVisible()
  await noe.page.goto('/settings')
  await noe.page.getByLabel('Famille affichée').selectOption({ label: 'Famille Exemple' })
  await expect(title(noe.page, /^Famille Exemple$/)).toBeVisible()
  await expect(noe.page.getByText('Chez Noé')).toHaveCount(0)

  // Sole holder of an account: neither removed nor gone, and no word of which account.
  const own = (await account(noe.page, space, 'Jardin de Noé')).id
  await family(page)
  await button(page, 'Retirer : Noé').click()
  await button(page, 'Retirer de la famille').click()
  await expect(dialog(page)).toContainText('seule titulaire d’un ou plusieurs comptes')
  await expect(page.getByText('Jardin')).toHaveCount(0)
  await button(page, 'Annuler').click()
  await family(noe.page)
  await button(noe.page, 'Quitter la famille').click()
  await button(noe.page, 'Quitter').click()
  await expect(dialog(noe.page)).toContainText('vous êtes seul titulaire')
  await button(noe.page, 'Annuler').click()

  // Administrator, then removed: the page open on the family turns to the other one.
  await button(page, 'Nommer administrateur : Noé').click()
  await button(page, 'Nommer').click()
  await expect(page.getByRole('listitem').filter({ hasText: 'Noé' })).toContainText('Administrateur')
  await call(noe.page, 'POST', `/spaces/${space}/accounts/${own}/close`)
  await noe.page.goto('/')
  await expect(title(noe.page, /^Famille Exemple$/)).toBeVisible()
  await button(page, 'Retirer : Noé').click()
  await button(page, 'Retirer de la famille').click()
  await expect(page.getByRole('listitem').filter({ hasText: 'Noé' })).toHaveCount(0)
  await toScreen(noe.page, '/accounts')
  await expect(title(noe.page, /^Famille Noé$/)).toBeVisible()
  await expect(noe.page.getByText(/Jardin|Commun/)).toHaveCount(0)
  expect((await noe.page.request.get(`/api/v1/spaces/${space}/accounts`)).status()).toBe(404)
  expect(noeID).toBeTruthy()
  await noe.context.close()
})

test('someone signed out who has an account signs in, then joins', async ({ page, server, browser, authenticator: _ }) => {
  await start(page, server)
  const { url } = await call<{ url: string }>(page, 'POST', `/spaces/${await spaceId(page)}/invitations`)
  const noe = await device(server, browser, '10.7.0.2')
  await register(noe.page, server, 'Noé', 'Famille Noé')
  await openApp(noe.page, 'Famille Noé')
  await noe.context.clearCookies()
  await noe.page.goto(url)
  await button(noe.page, 'Se connecter avec ma clé d’accès').click()
  await button(noe.page, 'Rejoindre la famille').click()
  await expect(title(noe.page, /^Famille Exemple$/)).toBeVisible()
  await noe.context.close()
})

// Where the screenshots go, when asked for.
const shots = process.env.TALENT_SHOTS

for (const [language, texts] of [['fr', fr], ['en', en]] as const) {
  test(`the screens of the family and of sharing are accessible (${language})`, async ({ page, server, browser, authenticator: _ }) => {
    test.slow()
    const t = (key: keyof typeof fr, values: Record<string, string> = {}) =>
      texts[key].replace(/\{\{(\w+)\}\}/g, (_, name) => values[name])
    await page.addInitScript((chosen) => localStorage.getItem('talent.language') ?? localStorage.setItem('talent.language', chosen), 'fr')
    await start(page, server)
    const space = await spaceId(page)
    const joint = (await account(page, space, 'Commun', 'CHF', '100')).id
    await operation(page, space, joint, '-12', 'CHF', { payee: 'Boulangerie' })
    const noe = await member(page, server, browser)
    await share(page, space, joint, noe.id, 'balance')
    const { url } = await call<{ url: string }>(page, 'POST', `/spaces/${space}/invitations`)
    await page.evaluate((chosen) => localStorage.setItem('talent.language', chosen), language)

    async function visit(screen: string, on = page) {
      await accessible(on, screen)
      if (!shots) return
      for (const colorScheme of ['light', 'dark'] as const) {
        for (const width of [390, 1280]) {
          await on.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
          await on.setViewportSize({ width, height: 844 })
          await on.screenshot({ path: `${shots}/${language}-${screen}-${colorScheme}-${width}.png`, fullPage: true })
        }
      }
      await on.emulateMedia({ colorScheme: 'light' })
    }

    await page.goto('/settings/family')
    await button(page, t('inviteSomeone')).click()
    await expect(page.getByLabel(t('inviteLink'))).toBeVisible()
    await visit('family')
    await button(page, `${t('remove')} : Noé`).click()
    await visit('remove')
    await button(page, t('cancel')).click()
    await page.goto(`/accounts/${joint}`)
    await expect(title(page, 'Commun')).toBeVisible()
    await visit('account')
    await page.getByRole('link', { name: t('sharing') }).click()
    await expect(button(page, `${t('change')} : Noé`)).toBeVisible()
    await visit('share')
    await button(page, `${t('change')} : Noé`).click()
    await visit('levels')
    await dialog(page).getByRole('radio', { name: t('level_read'), exact: true }).check()
    await button(page, t('continue')).click()
    await expect(button(page, t('historyConfirm'))).toBeVisible()
    await visit('history-warning')

    // The other person: the join page, then settings with two families.
    const other = noe.page
    await other.evaluate((chosen) => localStorage.setItem('talent.language', chosen), language)
    await call(other, 'POST', '/invitations/join', { token: (await secondFamily(server, browser)).token })
    await other.goto('/settings')
    await expect(other.getByLabel(t('familyShown'))).toBeVisible()
    await visit('settings-two-families', other)
    await other.goto(url)
    await expect(button(other, t('join'))).toBeVisible()
    await visit('join', other)
    await noe.context.close()
  })
}

/** The token of an invitation into another family. */
async function secondFamily(server: Server, browser: Browser) {
  const zoe = await device(server, browser, '10.7.0.3')
  await register(zoe.page, server, 'Zoé', 'Famille Zoé')
  await openApp(zoe.page, 'Famille Zoé')
  const { url } = await call<{ url: string }>(zoe.page, 'POST', `/spaces/${await spaceId(zoe.page)}/invitations`)
  await zoe.context.close()
  return { token: url.split('#')[1] }
}

test('the texts say only what is true in every case', async ({ page, server, browser, authenticator: _ }) => {
  await start(page, server)
  await family(page)
  // Alone: there is nobody to name administrator.
  await button(page, 'Quitter la famille').click()
  await expect(dialog(page)).toContainText('Vous pouvez la supprimer')
  await button(page, 'Fermer').click()

  const space = await spaceId(page)
  const joint = (await account(page, space, 'Commun', 'CHF', '0')).id
  const noe = await member(page, server, browser)
  await family(page)
  await button(page, 'Retirer : Noé').click()
  await expect(dialog(page)).toContainText('Un compte clôturé dont cette personne est seule titulaire reste le sien.')
  await button(page, 'Annuler').click()
  // After a right is withdrawn, the person does know that the account exists.
  await page.goto(`/accounts/${joint}/share`)
  await button(page, 'Modifier : Noé').click()
  await expect(dialog(page)).not.toContainText('ne sait pas')
  await noe.context.close()
})

test('makes a second family, alone in it, and goes from one to the other', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Chez nous')
  await page.goto('/settings')
  const choice = page.getByLabel('Famille affichée')
  await expect(choice).toHaveCount(0)
  await page.getByRole('link', { name: 'Nouvelle famille' }).click()
  await accessible(page, 'new family')
  await page.getByLabel('Nom de la famille').fill('Association')
  await button(page, 'Créer la famille').click()

  await expect(title(page, 'Association')).toBeVisible()
  await expect(page.getByText('Votre famille est créée')).toBeVisible()
  await page.goto('/accounts')
  await expect(page.getByText('Chez nous')).toHaveCount(0)
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 844 })
    await expect(choice).toHaveValue(await page.evaluate(() => localStorage.getItem('talent.space')!))
    await accessible(page, `family choice ${width}`)
    await page.setViewportSize({ width, height: 844 })
  }
  await choice.selectOption({ label: 'Famille Exemple' })
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await toScreen(page, '/accounts')
  await expect(page.getByRole('main').getByText('Chez nous')).toBeVisible()
})

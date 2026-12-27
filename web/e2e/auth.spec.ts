import type { Page } from '@playwright/test'
import { accessible } from './app'
import { button, expect, openApp, register, signIn, signOut, test, title, virtualAuthenticator, type Authenticator, type Server } from './fixtures'

test.use({ locale: 'fr-CH' })

const myID = async (page: Page): Promise<string> => (await (await page.request.get('/api/v1/me')).json()).id

test('accept invitation', async ({ page, server, authenticator }) => {
  const link = server.talent('invite-space')
  const urls: string[] = []
  page.on('request', (request) => urls.push(`${request.url()} ${request.headers().referer ?? ''}`))
  await page.goto(link)

  // Everything to know comes before any key exists.
  for (const text of [
    'Camille Exemple, qui exploite ce serveur à titre privé.',
    'Suisse',
    'Camille Exemple peut techniquement lire toute la base, y compris vos comptes privés.',
    'Pour tout effacer, demandez à Camille Exemple : aucun bouton ne le fait encore.',
    'Rien n’est garanti : gardez vos relevés de banque. L’export de vos données n’existe pas encore.',
  ]) {
    await expect(page.getByText(text)).toBeVisible()
  }
  expect(await authenticator.count()).toBe(0)

  // The token is read, then gone from the address bar, the history and every request.
  const token = link.split('#')[1]
  await expect(page).toHaveURL(`${server.origin}/invitation`)
  expect(await page.evaluate(() => JSON.stringify([history.state, localStorage, sessionStorage]))).not.toContain(token)

  await page.getByLabel('Votre prénom').fill('Alix')
  await page.getByLabel('Nom de votre famille').fill('Famille Exemple')
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Vos dix codes de secours')).toBeVisible()
  await expect(page.locator('.codes li')).toHaveCount(10)
  expect(await authenticator.count()).toBe(1)
  await expect(button(page, 'Ouvrir Talent')).toBeDisabled()
  await openApp(page)
  expect(urls.filter((url) => url.includes(token))).toEqual([])

  await page.reload()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect(page.locator('.codes')).toHaveCount(0)
})

test('sign in, sign out', async ({ page, server, authenticator: _ }) => {
  await register(page, server)
  await openApp(page)
  await signOut(page)
  expect((await page.request.get('/api/v1/me')).status()).toBe(401)
  await page.goBack()
  await expect(title(page, 'Budget familial')).toBeVisible()
  await expect(page.getByText('Famille Exemple')).toHaveCount(0)

  await page.goto('/')
  await signIn(page)
  await expect(title(page, 'Famille Exemple')).toBeVisible()
})

test('recovery code', async ({ page, server, authenticator }) => {
  const [code] = await register(page, server)
  await openApp(page)
  await signOut(page)
  await authenticator.replace()

  const enter = async () => {
    await button(page, 'Utiliser un code de secours').click()
    // As a person types it: lower case, without the dashes.
    await page.getByLabel('Code de secours').fill(code.toLowerCase().replaceAll('-', ''))
    await button(page, 'Entrer').click()
  }
  await enter()
  await expect(title(page, 'Ajoutez une clé d’accès')).toBeVisible()
  await expect(page.getByText('Il vous reste 9 codes de secours.')).toBeVisible()
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await expect(page.getByText('9 sur 10 encore utilisables')).toBeVisible()

  await signOut(page)
  await enter()
  await expect(page.getByRole('alert')).toContainText('La connexion n’a pas abouti')
})

test('recovery link', async ({ page, server, authenticator }) => {
  await register(page, server)
  await openApp(page)
  const user = await myID(page)
  await signOut(page)
  await authenticator.replace()

  await page.goto(server.talent('invite-recovery', user))
  await expect(title(page, 'Retrouvez votre accès')).toBeVisible()
  await button(page, 'Créer ma clé d’accès').click()
  await expect(page.locator('.codes li')).toHaveCount(10)
  expect(await authenticator.count()).toBe(1)
  await openApp(page)
  await signOut(page)
  await signIn(page)
  await expect(title(page, 'Famille Exemple')).toBeVisible()
})

test('dead link', async ({ page, server, authenticator }) => {
  const dead = async () => {
    await expect(title(page, 'Ce lien ne peut plus être utilisé')).toBeVisible()
    await expect(button(page, 'Créer ma clé d’accès')).toHaveCount(0)
    await expect(page.getByRole('textbox')).toHaveCount(0)
  }
  const used = server.talent('invite-space')
  await page.goto(used)
  await page.getByLabel('Votre prénom').fill('Alix')
  await page.getByLabel('Nom de votre famille').fill('Famille Exemple')
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Vos dix codes de secours')).toBeVisible()
  await openApp(page)
  await signOut(page)
  await page.goto(used)
  await dead()

  const expired = server.talent('invite-space')
  server.sql("UPDATE talent.invitation SET expires_at = now() - interval '1 minute' WHERE used_at IS NULL")
  // In the same tab, only the fragment changes: the page does not load again.
  await page.goto(expired)
  await dead()

  // The token was only in memory.
  await page.reload()
  await dead()
  await page.getByRole('button', { name: 'Aller à la connexion' }).click()
  await expect(title(page, 'Budget familial')).toBeVisible()
  expect(await authenticator.count()).toBe(1)
})

// Coming back from another application must not empty the form one is filling.
test('keeps what is typed when the app comes back', async ({ page, server }) => {
  const comeBack = async () => {
    const answered = page.waitForResponse('**/api/v1/me', { timeout: 1000 }).catch(() => null)
    await page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
    await answered
  }
  await page.goto('/')
  await button(page, 'Utiliser un code de secours').click()
  await page.getByLabel('Code de secours').fill('ABCD')
  await comeBack()
  await expect(page.getByLabel('Code de secours')).toHaveValue('ABCD')

  await page.goto(server.talent('invite-space'))
  await page.getByLabel('Votre prénom').fill('Alix')
  await comeBack()
  await expect(page.getByLabel('Votre prénom')).toHaveValue('Alix')
})

/** Ends every session, then lets the page notice it. */
async function expire(page: Page, server: Server) {
  server.sql('DELETE FROM talent.session')
  await page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
  await expect(page.getByRole('dialog', { name: /Reconnectez-vous|Sign in again/ })).toBeVisible()
}

test('session expired', async ({ page, server, authenticator: _ }) => {
  await register(page, server)
  await openApp(page)
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await expect(title(page, 'Réglages')).toBeVisible()
  await page.evaluate(() => Object.assign(document.querySelector('main')!, { untouched: true }))

  await expire(page, server)
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog', { name: 'Reconnectez-vous' })).toBeVisible()

  await signIn(page)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(title(page, 'Réglages')).toBeVisible()
  expect(await page.evaluate(() => (document.querySelector('main') as { untouched?: boolean }).untouched)).toBe(true)
})

/** Every screen of this task, in one journey. */
async function tour(page: Page, server: Server, authenticator: Authenticator, en: boolean, visit: (screen: string) => Promise<void>) {
  const t = (fr: string, english: string) => (en ? english : fr)
  const nav = (name: string) => page.getByRole('navigation').getByRole('link', { name })
  const create = () => button(page, t('Créer ma clé d’accès', 'Create my passkey')).click()

  await page.goto(server.talent('invite-space'))
  await page.getByLabel(t('Votre prénom', 'Your first name')).fill('Alix')
  await page.getByLabel(t('Nom de votre famille', 'Your family’s name')).fill('Famille Exemple')
  await visit('invitation')
  await create()
  await expect(page.locator('.codes li')).toHaveCount(10)
  const [code] = await page.locator('.codes li').allInnerTexts()
  await visit('codes')
  await button(page, t('Télécharger', 'Download')).click()
  await page.getByLabel(t('J’ai mis ces codes en lieu sûr', 'I have put these codes somewhere safe')).check({ force: true })
  await button(page, t('Ouvrir Talent', 'Open Talent')).click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await visit('home')
  await nav(t('Opérations', 'Transactions')).click()
  await visit('operations')
  await nav(t('Réglages', 'Settings')).click()
  await visit('settings')
  await expire(page, server)
  await visit('session-expired')
  await button(page, t('Se connecter avec ma clé d’accès', 'Sign in with my passkey')).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button(page, t('Se déconnecter', 'Sign out')).click()
  await expect(title(page, t('Budget familial', 'Family budget'))).toBeVisible()
  await visit('sign-in')
  await button(page, t('Utiliser un code de secours', 'Use a recovery code')).click()
  await visit('recovery-code')
  await authenticator.replace()
  await page.getByLabel(t('Code de secours', 'Recovery code')).fill(code)
  await button(page, t('Entrer', 'Enter')).click()
  await expect(title(page, t('Ajoutez une clé d’accès', 'Add a passkey'))).toBeVisible()
  await visit('add-passkey')
  await page.goto('/invitation#unknown')
  await expect(title(page, t('Ce lien ne peut plus être utilisé', 'This link can no longer be used'))).toBeVisible()
  await visit('dead-link')
}

test('content security policy', async ({ page, server, authenticator }) => {
  const violations: string[] = []
  page.on('console', (message) => {
    if (/Content Security Policy|violates the following/i.test(message.text())) violations.push(message.text())
  })
  await page.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (e) => console.log('violates the following', e.violatedDirective, e.blockedURI))
  })
  await tour(page, server, authenticator, false, async () => {})
  expect(violations).toEqual([])
})

for (const [language, en] of [['fr', false], ['en', true]] as const) {
  test.describe(language, () => {
    test.use({ locale: en ? 'en-GB' : 'fr-CH' })

    test(`accessibility (${language})`, async ({ page, server, authenticator }) => {
      test.slow()
      await tour(page, server, authenticator, en, async (screen) => {
        await accessible(page, screen)
      })
    })
  })
}

// Without a service worker, so that the application script can be held back below.
test.describe('first paint', () => {
  test.use({ serviceWorkers: 'block' })

  test('french without flash', async ({ page, server }) => {
    await page.addInitScript(() => {
      // What the first title says, the moment it appears.
      new MutationObserver((_, observer) => {
        const h1 = document.querySelector('h1')
        if (!h1) return
        observer.disconnect()
        Object.assign(window, { first: `${document.documentElement.lang} ${h1.textContent}` })
      }).observe(document, { subtree: true, childList: true })
    })
    await page.emulateMedia({ colorScheme: 'dark' })
    await page.goto(server.origin)
    await expect(title(page, 'Budget familial')).toBeVisible()
    expect(await page.evaluate(() => (window as unknown as { first: string }).first)).toBe('fr Budget familial')

    // The chosen theme is there before the application script has run.
    await page.evaluate(() => localStorage.setItem('talent.theme', 'light'))
    await page.route('**/assets/*.js', (route) => route.abort())
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme)).toBe('light')
    await expect(page.getByRole('heading')).toHaveCount(0)
  })
})

const finish = '**/api/v1/invitations/accept/finish'

async function fillInvitation(page: Page, link: string) {
  await page.goto(link)
  await page.getByLabel('Votre prénom').fill('Alix')
  await page.getByLabel('Nom de votre famille').fill('Famille Exemple')
}

test('a refused name can be corrected', async ({ page, server, authenticator: _ }) => {
  await page.goto(server.talent('invite-space'))
  await page.getByLabel('Votre prénom').fill('   ')
  await page.getByLabel('Nom de votre famille').fill('Famille Exemple')
  await button(page, 'Créer ma clé d’accès').click()
  await expect(page.getByText('Une information n’est pas acceptée.')).toBeVisible()
  await page.getByLabel('Votre prénom').fill('Alix')
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Vos dix codes de secours')).toBeVisible()
})

// The server does the work, and its answer never arrives.
for (const signedIn of [true, false]) {
  test(`answer lost after registering, ${signedIn ? 'session kept' : 'no session'}`, async ({ page, server, context, authenticator: _ }) => {
    await fillInvitation(page, server.talent('invite-space'))
    await page.route(finish, async (route) => {
      await route.fetch()
      if (!signedIn) await context.clearCookies()
      await route.abort()
    })
    await button(page, 'Créer ma clé d’accès').click()
    if (signedIn) {
      await expect(title(page, 'Votre accès est prêt')).toBeVisible()
      await expect(page.getByText('dans les Réglages')).toBeVisible()
      await button(page, 'Ouvrir Talent').click()
    } else {
      await expect(title(page, 'Vérifiez votre compte')).toBeVisible()
      await expect(page.getByText('Votre compte existe peut-être déjà')).toBeVisible()
      await button(page, 'Aller à la connexion').click()
      await signIn(page)
    }
    await expect(title(page, 'Famille Exemple')).toBeVisible()
  })
}

test('answer lost, then no network to check: trying again does not call the link dead', async ({ page, server, authenticator: _ }) => {
  await fillInvitation(page, server.talent('invite-space'))
  await page.route(finish, async (route) => {
    await route.fetch()
    await page.route('**/api/v1/me', (me) => me.abort())
    await route.abort()
  })
  await button(page, 'Créer ma clé d’accès').click()
  await expect(page.getByRole('alert')).toContainText('Le serveur ne répond pas')
  await page.unroute('**/api/v1/me')
  await button(page, 'Créer ma clé d’accès').click()
  await expect(title(page, 'Votre accès est prêt')).toBeVisible()
})

// The second tab has its own virtual authenticator; both share the cookies.
for (const told of [true, false]) {
  test(`another person signs in in a second tab${told ? '' : ', unheard'}`, async ({ page, server, context, authenticator: _ }) => {
    // Without the message between tabs, the next look at the profile must be enough.
    if (!told) await page.addInitScript(() => Object.assign(window, { BroadcastChannel: undefined }))
    await register(page, server, 'Alix')
    await openApp(page)
    const { spaces } = await (await page.request.get('/api/v1/me')).json()
    const { url } = await (await page.request.post(`/api/v1/spaces/${spaces[0].id}/invitations`, { data: {} })).json()
    await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
    await page.evaluate(() => Object.assign(window, { old: true }))

    const second = await context.newPage()
    await virtualAuthenticator(second)
    await second.goto('/settings')
    await button(second, 'Se déconnecter').click()
    await expect(title(second, 'Budget familial')).toBeVisible()
    await second.goto(url)
    await second.getByLabel('Votre prénom').fill('Sam')
    await button(second, 'Créer ma clé d’accès').click()
    await expect(title(second, 'Vos dix codes de secours')).toBeVisible()

    if (!told) await page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
    await page.waitForFunction(() => !('old' in window))
    await expect(page.getByText('Alix')).toHaveCount(0)
    await expect(title(page, 'Famille Exemple')).toBeVisible()
    await expect(page.getByText('Bonjour Sam')).toBeVisible()
  })
}

test('focus returns where it was when the dialog closes', async ({ page, server, authenticator: _ }) => {
  await register(page, server)
  await openApp(page)
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await button(page, 'Se déconnecter').focus()
  await expire(page, server)
  await signIn(page)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(button(page, 'Se déconnecter')).toBeFocused()
})

test('a change of screen moves the focus to its title', async ({ page, server, authenticator: _ }) => {
  await register(page, server)
  await expect(title(page, 'Vos dix codes de secours')).toBeFocused()
  await openApp(page)
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await expect(title(page, 'Réglages')).toBeFocused()
  // Another language is not another screen.
  await page.getByLabel('Langue').focus()
  await page.getByLabel('Langue').selectOption('en')
  await expect(page.getByLabel('Language')).toBeFocused()
  await page.getByRole('navigation').getByRole('link', { name: 'Transactions' }).click()
  await expect(title(page, 'Transactions')).toBeFocused()
  await page.getByRole('navigation').getByRole('link', { name: 'Accounts' }).click()
  await expect(title(page, 'Accounts')).toBeFocused()
})

test('codes are guarded, downloaded and printed alone', async ({ page, server, authenticator: _ }) => {
  const guarded = () =>
    page.evaluate(() => !window.dispatchEvent(new Event('beforeunload', { cancelable: true })))
  await register(page, server)
  expect(await guarded()).toBe(true)

  // Revoked at once, the file could be gone before the browser has read it.
  await page.evaluate(() => Object.assign(URL, { revokeObjectURL: () => Object.assign(window, { revoked: true }) }))
  await button(page, 'Télécharger').click()
  expect(await page.evaluate(() => 'revoked' in window)).toBe(false)

  await page.emulateMedia({ media: 'print' })
  await expect(page.locator('.codes li').first()).toBeVisible()
  await expect(title(page, 'Vos dix codes de secours')).toBeHidden()
  await page.emulateMedia({ media: 'screen' })

  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  expect(await guarded()).toBe(false)
  await openApp(page)
  await page.emulateMedia({ media: 'print' })
  await expect(title(page, 'Famille Exemple')).toBeVisible()
})

test('safe areas', async ({ page, server, authenticator: _ }) => {
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Emulation.setSafeAreaInsetsOverride', { insets: { top: 40, left: 30, right: 30 } })
  await register(page, server)
  await openApp(page)
  await page.setViewportSize({ width: 1280, height: 800 })
  const brand = (await page.locator('.topbar .brand').boundingBox())!
  expect(brand.x).toBeGreaterThanOrEqual(54)
  expect(brand.y).toBeGreaterThanOrEqual(40)

  // The status bar text is white: what scrolls under it must stay green.
  const strip = await page.evaluate(() => {
    const style = getComputedStyle(document.body, '::before')
    return [style.position, style.height, style.backgroundColor]
  })
  expect(strip).toEqual(['fixed', '40px', 'rgb(15, 92, 77)'])
})

test('opening without network says so, and comes back by itself', async ({ page, server, context, authenticator: _ }) => {
  await register(page, server)
  await openApp(page)
  await page.evaluate(() => navigator.serviceWorker.ready)
  await context.setOffline(true)
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Hors ligne' })).toBeVisible()
  await expect(button(page, 'Réessayer')).toBeVisible()
  await expect(button(page, 'Se connecter avec ma clé d’accès')).toHaveCount(0)
  await context.setOffline(false)
  // Chromium's emulation forgets, after a reload, that it was offline: it sends no event of its own.
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
  await expect(title(page, 'Famille Exemple')).toBeVisible()
})

test('leaving a family that is gone says why it fails', async ({ page, server, authenticator: _ }) => {
  await register(page, server)
  await openApp(page)
  // As no screen removes a member yet. The replica role skips the rule that keeps an administrator.
  const me = await (await page.request.get('/api/v1/me')).json()
  server.sql(`SET session_replication_role = replica; DELETE FROM talent.membership WHERE user_id = '${me.id}'`)
  await page.reload()
  await expect(title(page, 'Aucune famille')).toBeVisible()
  await page.route('**/api/v1/auth/logout', (route) => route.abort())
  await button(page, 'Se déconnecter').click()
  await expect(page.getByRole('alert')).toContainText('Le serveur ne répond pas')
})

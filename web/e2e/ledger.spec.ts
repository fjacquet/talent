import type { Page } from '@playwright/test'
import { account, call, categories, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title, type Server, toScreen } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const nav = (page: Page, name: string) => page.getByRole('navigation').getByRole('link', { name })
/** Amounts as read: any kind of space is a space. */
const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s'))
const rows = (page: Page) => page.locator('li.op')
const row = (page: Page, text: string | RegExp) => rows(page).filter({ hasText: text })
const summary = (page: Page) => page.locator('.summary')
const dialog = (page: Page) => page.getByRole('dialog')
const toast = (page: Page) => page.locator('.toast')

type Op = { id: string; version: number; state: string; status: string; amount: { amount: string } }
const get = (page: Page, space: string, id: string) => call<Op>(page, 'GET', `/spaces/${space}/operations/${id}`)

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const euros = (await account(page, space, 'Euros', 'EUR', '100')).id
  return { space, courant, euros, c: await categories(page, space) }
}

/** « Défaire » is among the actions of the page, behind « ⋯ » on a phone. */
async function undo(page: Page) {
  await button(page, 'Autres actions').click()
  await button(page, 'Défaire').click()
}

async function list(page: Page) {
  await page.goto('/operations')
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
}

test('list by day', async ({ page, server, authenticator: _ }) => {
  const { space, courant, euros, c } = await books(page, server)
  await operation(page, space, courant, '-14.80', 'CHF', { payee: 'Boulangerie Dubois', category: c['Alimentation'] })
  await operation(page, space, courant, '-40', 'CHF', { payee: 'Librairie Plume', category: c['Cadeaux'], date: day(-1) })
  await operation(page, space, euros, '-9.60', 'EUR', { payee: 'Café des Tilleuls', date: day(-1) })
  await operation(page, space, courant, '-312.40', 'CHF', { payee: 'Assurance Horizon', date: day(5) })

  await list(page)
  await expect(page.getByRole('heading', { level: 2 })).toHaveText(['À venir (1)', 'Aujourd’hui', /^Hier/])
  await expect(row(page, 'Horizon')).toBeHidden()
  await page.getByRole('heading', { name: 'À venir (1)' }).click()
  await expect(page.locator('.card.ops')).toHaveCount(3)
  await expect(row(page, 'Horizon')).toContainText('Prévue')
  await expect(row(page, 'Horizon').locator('.amount.planned')).toBeVisible()
  await expect(summary(page)).toContainText('4 opérations')
  await expect(summary(page)).toContainText(amount('−54,80 CHF'))
  await expect(summary(page)).toContainText(amount('−9,60 EUR'))
  await expect(page.getByText('Fin de la liste')).toBeVisible()

  // Search, without case nor accents.
  const search = page.getByRole('searchbox', { name: 'Chercher un tiers, une note ou un montant' })
  await search.fill('cafe')
  await expect(rows(page)).toHaveCount(1)
  await expect(summary(page)).toContainText('1 opération')
  await expect(summary(page)).not.toContainText('CHF')
  await button(page, 'Retirer le filtre : « cafe »').click()
  await expect(rows(page)).toHaveCount(4)
  await expect(search).toHaveValue('')

  const filters = () => button(page, 'Filtres').click()
  const done = () => button(page, 'Terminé').click()
  await filters()
  await page.getByLabel('Compte', { exact: true }).selectOption(courant)
  await page.getByLabel('Catégorie', { exact: true }).selectOption(c['Cadeaux'])
  await done()
  await expect(rows(page)).toHaveCount(1)
  await expect(summary(page)).toContainText(amount('−40,00 CHF'))
  await expect(button(page, 'Retirer le filtre : Courant')).toBeVisible()
  await button(page, 'Retirer le filtre : Cadeaux').click()
  await filters()
  await page.getByLabel('État').selectOption('planned')
  await done()
  await expect(rows(page)).toHaveCount(1)
  await filters()
  await page.getByLabel('État').selectOption('')
  await page.getByLabel('Du', { exact: true }).fill(day())
  await page.getByLabel('Au', { exact: true }).fill(day())
  await done()
  await expect(rows(page)).toHaveCount(1)
  // The filters stay after a visit to one operation.
  await row(page, 'Dubois').getByRole('link').click()
  await expect(title(page, 'Boulangerie Dubois')).toBeVisible()
  await page.goBack()
  await expect(rows(page)).toHaveCount(1)
})

test('the way back on a phone, with what is to come folded or open', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  await operation(page, space, courant, '-1', 'CHF', { payee: 'Loyer', date: day(5) })
  for (let n = 1; n <= 30; n++) await operation(page, space, courant, '-2', 'CHF', { payee: `Kiosque ${n}`, date: day(-n) })
  const fold = page.getByRole('heading', { name: 'À venir (1)' })
  const link = (name: string) => row(page, name).getByRole('link')
  const thereAndBack = async (name: string) => {
    await link(name).click()
    await expect(title(page, name)).toBeVisible()
    await page.goBack()
    await expect(link(name)).toBeFocused()
    await expect(link(name)).toBeInViewport()
  }
  for (const address of ['/operations', `/accounts/${courant}`]) {
    await page.goto(address)
    await expect(link('Kiosque 30')).toBeAttached()
    await expect(row(page, 'Loyer')).toBeHidden()
    await thereAndBack('Kiosque 30')
    await expect(row(page, 'Loyer')).toBeHidden()
    await fold.click()
    if (address !== '/operations') {
      await page.getByRole('heading', { name: 'Évolution du solde' }).click()
      // A search replaces the history entry: the curve is still open on the way back.
      await page.getByRole('searchbox').fill('Kiosque')
      await expect(page).toHaveURL(/q=Kiosque/)
      await thereAndBack('Kiosque 25')
      await expect(page.getByRole('img', { name: /Courbe du solde/ })).toBeVisible()
      await page.getByRole('searchbox').fill('')
      await expect(page).not.toHaveURL(/q=/)
    }
    await thereAndBack('Kiosque 25')
    await expect(row(page, 'Loyer')).toBeVisible()
    await thereAndBack('Loyer')
  }
})

test('a split under a category filter adds the matching lines', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const money = (value: string) => ({ amount: value, currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount: money('-100'),
    operated_on: day(),
    payee: 'Marché',
    splits: [
      { category_id: c['Alimentation'], amount: money('-70') },
      { category_id: c['Cadeaux'], amount: money('-30') },
    ],
  })
  await page.goto(`/operations?category=${c['Cadeaux']}`)
  await expect(row(page, 'Marché')).toContainText(amount('dont −30,00 CHF'))
  await expect(summary(page)).toContainText(amount('−30,00 CHF'))
})

test('private transfer', async ({ page, server, browser, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const secret = (await account(page, space, 'Cagnotte secrète', 'CHF', '900', 'savings')).id
  const commun = (await account(page, space, 'Commun', 'CHF', '100')).id
  const noe = await member(page, server, browser)
  await share(page, space, commun, noe.id)
  const money = (value: string) => ({ amount: value, currency: 'CHF' })
  const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    ...ids, from: secret, to: commun, sent: money('503'), received: money('500'), fee: money('3'), date: day(), note: 'motif caché',
  })

  const bodies: Promise<string>[] = []
  noe.page.on('response', (response) => response.url().includes('/api/') && bodies.push(response.text().catch(() => '')))
  await noe.page.goto('/operations')
  await expect(row(noe.page, 'Virement reçu')).toContainText('compte non partagé')
  await row(noe.page, 'Virement reçu').getByRole('link').click()
  await expect(noe.page.getByRole('main')).toContainText('compte non partagé')
  await expect(noe.page.getByRole('heading', { name: 'Historique' })).toBeVisible()
  await expect(noe.page.locator('.history li')).not.toHaveCount(0)
  await button(noe.page, 'Supprimer').click()
  await expect(dialog(noe.page)).toHaveAccessibleName('Supprimer 1 opération sur 1 compte ?')
  await expect(dialog(noe.page)).toContainText('L’autre côté, sur un compte non partagé, reste.')
  const shown = await noe.page.locator('body').innerText()
  const seen = (await Promise.all(bodies)).join()
  expect(seen).toContain('not_shared')
  expect(seen).not.toContain(secret)
  // Random ids and times may hold the digits of an amount by chance.
  const said = seen.replace(/[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}|\d{4}-\d\d-\d\dT[\d:.]+Z/g, '')
  for (const word of ['Cagnotte', 'secrète', 'motif caché', '503']) {
    expect(said).not.toContain(word)
    expect(shown).not.toContain(word)
  }
  await noe.context.close()

  // The other person sees both sides, one row each.
  await list(page)
  await expect(row(page, 'Virement vers Commun')).toHaveCount(1)
  await expect(row(page, 'Virement depuis Cagnotte secrète')).toHaveCount(1)
})

test('delete', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
  const money = { amount: '50', currency: 'CHF' }
  const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
  await call(page, 'POST', `/spaces/${space}/transfers`, { ...ids, from: courant, to: epargne, sent: money, received: money, date: day() })

  await list(page)
  await row(page, 'Virement vers Épargne').getByRole('link').click()
  await button(page, 'Supprimer').click()
  await expect(dialog(page)).toHaveAccessibleName('Supprimer 2 opérations sur 2 comptes ?')
  await expect(dialog(page)).toContainText(amount('−50,00 CHF'))
  await expect(dialog(page)).toContainText(amount('+50,00 CHF'))
  await dialog(page).getByRole('button', { name: 'Garder' }).click()
  await expect(dialog(page)).toHaveCount(0)
  await button(page, 'Supprimer').click()
  await dialog(page).getByRole('button', { name: 'Supprimer 2 opérations' }).click()
  await expect(toast(page)).toContainText('2 opérations supprimées')
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(rows(page)).toHaveCount(0)
})

test('undo', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Marché du Pont' })
  await page.clock.install()
  await list(page)
  await row(page, 'Marché').getByRole('link').click()
  await button(page, 'Supprimer').click()
  await dialog(page).getByRole('button', { name: 'Supprimer 1 opération' }).click()
  await expect(toast(page)).toBeVisible()
  await expect(rows(page)).toHaveCount(0)

  // The toast stays while the pointer is on it, then leaves by itself; « Défaire » stays on the list.
  await toast(page).hover()
  await page.clock.fastForward(11_000)
  await expect(toast(page)).toBeVisible()
  await page.mouse.move(0, 0)
  await page.clock.fastForward(11_000)
  await expect(toast(page)).toHaveCount(0)

  await undo(page)
  await expect(dialog(page)).toContainText('Suppression')
  await expect(dialog(page)).toContainText('Après cela')
  await expect(dialog(page)).toContainText('Marché du Pont')
  await expect(dialog(page)).toContainText(amount('−20,00 CHF'))
  await dialog(page).getByRole('button', { name: 'Défaire' }).click()
  await expect(row(page, 'Marché du Pont')).toBeVisible()
  await page.goto(`/accounts/${courant}`)
  await expect(page.locator('.hero-figure')).toContainText(amount('980,00 CHF'))

  // Refused, and said why: somebody else changed it since.
  const noe = await member(page, server, browser)
  await share(page, space, courant, noe.id)
  const second = await operation(page, space, courant, '-7', 'CHF', { payee: 'Kiosque' })
  await call(noe.page, 'PATCH', `/spaces/${space}/operations/${second.id}`, { version: 1, note: 'revu' })
  await list(page)
  await undo(page)
  await expect(dialog(page)).toContainText('a été modifiée depuis')
  await expect(dialog(page).getByRole('button', { name: 'Défaire' })).toHaveCount(0)
  await noe.context.close()
  expect((await get(page, space, op.id)).state).toBe('posted')
})

test('history', async ({ page, server, browser, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const noe = await member(page, server, browser)
  await share(page, space, courant, noe.id)
  const op = await operation(noe.page, space, courant, '-148.60', 'CHF', { payee: 'Marché', category: c['Alimentation'] })
  await noe.context.close()
  await call(page, 'PATCH', `/spaces/${space}/operations/${op.id}`, { version: 1, note: 'Repas du 31' })
  await call(page, 'POST', `/spaces/${space}/operations/${op.id}/clear`, { version: 2 })
  await page.goto(`/operations/${op.id}`)
  const lines = page.locator('.history li')
  await expect(lines).toHaveCount(3)
  await expect(lines.nth(0)).toContainText('Vous avez pointé l’opération.')
  await expect(lines.nth(1)).toContainText('Vous avez modifié : note.')
  await expect(lines.nth(2)).toContainText(amount('Noé a saisi −148,60 CHF, Alimentation.'))
  await expect(lines.nth(0)).toContainText(/\d{2}\.\d{2}\.\d{4},? \d{2}:\d{2}/)

  // The wheel is on the screens of the menu.
  await toScreen(page, '/')
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await page.getByLabel('Langue').selectOption('en')
  // Its texts are loaded first: the next page would still be in French.
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await page.goto(`/operations/${op.id}`)
  await expect(lines.nth(0)).toContainText('You marked the transaction as cleared.')
})

test('cleared, cancelled, planned', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Marché' })
  await list(page)
  await row(page, 'Marché').getByRole('link').click()
  await button(page, 'Pointer').click()
  await expect(button(page, 'Dépointer')).toBeVisible()
  await expect(page.locator('.hero')).toContainText('Pointée')
  // A cleared one is neither deleted nor cancelled: said, not offered to fail.
  await expect(button(page, 'Supprimer')).toHaveCount(0)
  await expect(button(page, 'Marquer annulée')).toHaveCount(0)
  await expect(page.getByText('Dépointez d’abord pour supprimer ou annuler.')).toBeVisible()
  expect((await get(page, space, op.id)).status).toBe('cleared')
  await button(page, 'Dépointer').click()
  await button(page, 'Marquer annulée').click()
  await expect(page.locator('.hero')).toContainText('Annulée')
  await button(page, 'Rétablir').click()
  await expect(button(page, 'Marquer annulée')).toBeVisible()

  // Changed elsewhere since it was shown: the action is not forced, and it is said.
  await call(page, 'PATCH', `/spaces/${space}/operations/${op.id}`, { version: (await get(page, space, op.id)).version, note: 'ailleurs' })
  await button(page, 'Marquer annulée').click()
  await expect(page.getByRole('alert')).toContainText('modifiée entre-temps')
  await expect(page.getByText('ailleurs').first()).toBeVisible()
  expect((await get(page, space, op.id)).state).toBe('posted')

  const rent = await operation(page, space, courant, '-5', 'CHF', { payee: 'Loyer', date: day(3) })
  // Confirmed once its day has come only.
  await page.goto(`/operations/${rent.id}`)
  await expect(button(page, 'Marquer annulée')).toBeVisible()
  await expect(button(page, 'Confirmer')).toHaveCount(0)
  await list(page)
  await page.getByRole('heading', { name: /^À venir/ }).click()
  await expect(row(page, 'Loyer').locator('.amount.planned')).toBeVisible()
  await row(page, 'Marché').getByRole('link').click()
  await button(page, 'Marquer annulée').click()
  await expect(button(page, 'Rétablir')).toBeVisible()
  await toScreen(page, '/operations')
  await expect(row(page, 'Marché').locator('s')).toBeVisible()
  await expect(row(page, 'Marché')).toContainText('Annulée')
})

test('duplicate', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Marché', category: c['Cadeaux'], date: day(-9) })
  await page.goto(`/operations/${op.id}`)
  await page.getByRole('link', { name: 'Dupliquer' }).click()
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(page.getByLabel('Montant', { exact: true })).toHaveValue('20,00')
  await expect(page.getByRole('radio', { name: 'Cadeaux' })).toBeChecked()
  await button(page, 'Enregistrer').click()
  await expect(toast(page)).toContainText('Enregistré')
  await list(page)
  await expect(row(page, 'Marché')).toHaveCount(2)
  await expect(page.getByRole('heading', { name: 'Aujourd’hui' })).toBeVisible()
})

test('account page', async ({ page, server, authenticator: _ }) => {
  const { space, courant, euros } = await books(page, server)
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Marché' })
  await operation(page, space, euros, '-5', 'EUR', { payee: 'Café' })
  await page.goto(`/accounts/${euros}`)
  await expect(rows(page)).toHaveCount(1)
  await expect(row(page, 'Café')).toBeVisible()
  await expect(page.getByLabel('Nom', { exact: true })).toHaveCount(0)
  await page.getByRole('link', { name: 'Saisir une opération' }).click()
  await expect(page.getByLabel('Compte')).toHaveValue(euros)
  await button(page, 'Annuler').click()
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Modifier le compte' }).click()
  await expect(page.getByLabel('Nom', { exact: true })).toHaveValue('Euros')
})

test('keyboard only', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  const { space, courant } = await books(page, server)
  await operation(page, space, courant, '-3', 'CHF', { payee: 'Kiosque', date: day(-2) })
  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  const press = (key: string) => page.keyboard.press(key)

  // Enter an operation.
  await press('n')
  await expect(page.getByLabel('Montant', { exact: true })).toBeFocused()
  await page.keyboard.type('12,50')
  await page.getByLabel('Chez qui ?').focus()
  await page.keyboard.type('Boulangerie')
  await press('ControlOrMeta+Enter')
  await expect(toast(page)).toContainText('Enregistré')
  // A new name: its logo is offered.
  await button(page, 'Terminé').press('Enter')

  // Find, open, come back to the same row.
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await press('r')
  const search = page.getByRole('searchbox')
  await expect(search).toBeFocused()
  await page.keyboard.type('n?zpe')
  await expect(search).toHaveValue('n?zpe')
  await search.fill('')
  await expect(rows(page)).toHaveCount(2)
  const link = (name: string) => row(page, name).getByRole('link')
  await link('Boulangerie').focus()
  await press('ArrowDown')
  await expect(link('Kiosque')).toBeFocused()
  await press('ArrowUp')
  await expect(link('Boulangerie')).toBeFocused()
  await press('p')
  await expect(row(page, 'Boulangerie')).toContainText('pointée')
  await expect(link('Boulangerie')).toBeFocused()
  await press('Enter')
  await expect(title(page, 'Boulangerie')).toBeVisible()
  await page.goBack()
  await expect(link('Boulangerie')).toBeFocused()

  // Change.
  await press('e')
  await expect(page.getByLabel('Montant', { exact: true })).toBeFocused()
  await page.getByLabel('Montant', { exact: true }).fill('13')
  await press('Enter')
  await expect(row(page, 'Boulangerie')).toContainText(amount('−13,00 CHF'))

  // Undo, and nothing fires in a dialog.
  await press('z')
  await expect(dialog(page).getByRole('button', { name: 'Défaire' })).toBeVisible()
  await press('n')
  await expect(dialog(page)).toBeVisible()
  await expect(title(page, 'Nouvelle opération')).toHaveCount(0)
  await dialog(page).getByRole('button', { name: 'Défaire' }).press('Enter')
  await expect(row(page, 'Boulangerie')).toContainText(amount('−12,50 CHF'))

  // The list of the keys, where single keys are switched off.
  await press('?')
  await expect(dialog(page)).toHaveAccessibleName('Raccourcis clavier')
  await dialog(page).getByLabel('Activer les raccourcis à une seule touche').press('Space')
  await press('Escape')
  await expect(dialog(page)).toHaveCount(0)
  await press('n')
  await press('?')
  await expect(dialog(page)).toHaveCount(0)
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await nav(page, 'Réglages').press('Enter')
  await page.getByLabel('Activer les raccourcis à une seule touche').press('Space')
  await press('n')
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
})

test('long list', async ({ page, server, authenticator: _ }) => {
  // 10,000 rows: slower than the other tests, more so on the machines of the CI.
  test.slow()
  const { space, courant } = await books(page, server)
  const user = (await call(page, 'GET', '/me')).id
  server.sql(`WITH o AS (
      INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
      SELECT '${space}', gen_random_uuid(), '${courant}', 'CHF', CASE g WHEN 10000 THEN -77 ELSE -1 END,
        current_date - (g / 7) - CASE g WHEN 10000 THEN 1 ELSE 0 END, 'posted', '${user}' FROM generate_series(1, 10000) g
      RETURNING id, amount)
    INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
    SELECT '${space}', gen_random_uuid(), id, '${courant}', 'CHF', amount, 'category' FROM o`)
  await list(page)
  await expect(rows(page).first()).toHaveAttribute('aria-setsize', '10000')

  let most = 0
  const last = page.locator('li.op[aria-posinset="10000"]')
  await expect(async () => {
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
    most = Math.max(most, await rows(page).count())
    await expect(last).toBeInViewport({ timeout: 100 })
  }).toPass({ intervals: [50], timeout: 30_000 })
  expect(most).toBeLessThan(200)
  await expect(last).toContainText(amount('−77,00 CHF'))
  await expect(page.getByText('Fin de la liste')).toBeVisible()
  await expect(summary(page)).toContainText(/10.000 opérations/)
  await expect(summary(page)).toContainText(/10.076,00/)

  // There and back keeps the place, and the arrows walk on from it.
  await last.getByRole('link').click()
  await page.goBack()
  await expect(last.getByRole('link')).toBeFocused()
  await expect(last).toBeInViewport()
  // At the pace of a key held down.
  for (let n = 0; n < 60; n++) {
    await page.keyboard.press('ArrowUp')
    await page.waitForTimeout(30)
  }
  await expect(page.locator('li.op[aria-posinset="9940"] a')).toBeFocused()
  expect(await rows(page).count()).toBeLessThan(200)
})

test('empty, loading, error', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await list(page)
  await expect(page.getByText('Aucune opération pour l’instant')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Saisir une dépense' })).toBeVisible()
  await page.goto('/operations?q=rien')
  await expect(page.getByText('Aucune opération ne correspond.')).toBeVisible()
  await button(page, 'Retirer les filtres').click()
  await expect(page.getByText('Aucune opération pour l’instant')).toBeVisible()
})

// An error that answers: without any answer at all, the copy of the device would be read.
const broken = { status: 500, contentType: 'application/problem+json', body: '{"status":500,"code":"internal"}' }

// Without a service worker, so that the test can hold and lose a request.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })
  test('loading and error', async ({ page, server, authenticator: _ }) => {
    await books(page, server)
    let answer = () => {}
    const held = new Promise<void>((resolve) => (answer = resolve))
    let lose = true
    await page.route('**/operations?*', async (route) => {
      await held
      return lose ? route.fulfill(broken) : route.continue()
    })
    await toScreen(page, '/operations')
    await expect(page.getByRole('status').filter({ hasText: 'Chargement des opérations…' })).toBeVisible()
    answer()
    await expect(page.getByRole('heading', { name: 'Les opérations n’ont pas pu être chargées' })).toBeVisible()
    await expect(page.getByRole('alert')).toContainText('Le serveur a rencontré un problème.')
    lose = false
    await button(page, 'Réessayer').click()
    await expect(page.getByText('Aucune opération pour l’instant')).toBeVisible()
  })
})

test('undoing the creation of a transfer is announced for both sides', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
  const money = { amount: '50', currency: 'CHF' }
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID(), from: courant, to: epargne, sent: money, received: money, date: day(),
  })
  await list(page)
  await undo(page)
  await expect(dialog(page)).toContainText('les deux opérations du virement disparaîtront')
})

test('a changed operation is read again before it is edited or copied', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Kiosque' })
  await list(page)
  await row(page, 'Kiosque').getByRole('link').click()
  await expect(title(page, 'Kiosque')).toBeVisible()
  await call(page, 'PATCH', `/spaces/${space}/operations/${op.id}`, { version: 1, amount: { amount: '-33', currency: 'CHF' } })
  await page.getByRole('link', { name: 'Modifier' }).click()
  await expect(page.getByLabel('Montant', { exact: true })).toHaveValue('33,00')
  // Nothing changed, nothing written: neither « Enregistré » nor « Défaire ».
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Kiosque')).toBeVisible()
  await expect(toast(page)).toHaveCount(0)
  await call(page, 'PATCH', `/spaces/${space}/operations/${op.id}`, { version: 2, amount: { amount: '-44', currency: 'CHF' } })
  await page.getByRole('link', { name: 'Dupliquer' }).click()
  await expect(page.getByLabel('Montant', { exact: true })).toHaveValue('44,00')
})

test('a duplicated adjustment of a balance is no expense', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const money = { amount: '-20', currency: 'CHF' }
  const { id } = await call(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(), account_id: courant, amount: money, operated_on: day(-9), payee: 'Caisse', note: '', splits: [{ kind: 'adjustment', amount: money }],
  })
  await page.goto(`/operations/new?copy=${id}`)
  await expect(page.getByLabel('Montant', { exact: true })).toHaveValue('20,00')
  await button(page, 'Enregistrer').click()
  await expect(toast(page)).toContainText('Enregistré')
  const { operations } = await call<{ operations: { splits: { kind: string }[] }[] }>(page, 'GET', `/spaces/${space}/operations`)
  expect(operations.map((o) => o.splits[0].kind)).toEqual(['adjustment', 'adjustment'])
})

test('a side awaiting with fees says why its amount stays', async ({ page, server, authenticator: _ }) => {
  const { space, courant, c } = await books(page, server)
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
  const money = (value: string) => ({ amount: value, currency: 'CHF' })
  const out = crypto.randomUUID()
  await call(page, 'POST', `/spaces/${space}/transfers`, {
    id: crypto.randomUUID(), out_id: out, in_id: crypto.randomUUID(), from: courant, to: epargne,
    sent: money('52'), received: money('50'), fee: money('2'), fee_category_id: c['Frais Bancaires'], date: day(),
  })
  await call(page, 'POST', `/spaces/${space}/operations/${out}/unlink`, { version: 1 })
  await page.goto(`/operations/${out}/edit`)
  await expect(page.getByLabel('Montant', { exact: true })).not.toBeEditable()
  await expect(page.getByText('Le montant ne peut pas être changé ici : cette opération a plusieurs lignes.')).toBeVisible()
})

// Without a service worker, so that the test can hold, lose or change an answer.
test.describe(() => {
  test.use({ serviceWorkers: 'block' })

  test('an undo whose answer is lost undoes one action only', async ({ page, server, authenticator: _ }) => {
    const { space, courant } = await books(page, server)
    await operation(page, space, courant, '-1', 'CHF', { payee: 'Premier' })
    await operation(page, space, courant, '-2', 'CHF', { payee: 'Second' })
    await list(page)
    let lose = true
    await page.route('**/undo', async (route) => {
      if (route.request().method() !== 'POST' || !lose) return route.continue()
      lose = false
      await route.fetch()
      await route.abort()
    })
    await undo(page)
    await dialog(page).getByRole('button', { name: 'Défaire' }).click()
    await expect(dialog(page).getByRole('alert')).toContainText('Le serveur ne répond pas.')
    await expect(dialog(page)).toContainText('Second')
    await dialog(page).getByRole('button', { name: 'Défaire' }).click()
    await expect(dialog(page)).toHaveCount(0)
    await expect(row(page, 'Second')).toHaveCount(0)
    await expect(row(page, 'Premier')).toHaveCount(1)
  })

  test('figures of other filters are not shown as these', async ({ page, server, authenticator: _ }) => {
    const { space, courant } = await books(page, server)
    await operation(page, space, courant, '-1', 'CHF', { payee: 'Premier' })
    await list(page)
    await expect(summary(page)).toContainText('1 opération')
    let answer = () => {}
    const held = new Promise<void>((resolve) => (answer = resolve))
    await page.route('**/operations?*text=rien*', async (route) => {
      await held
      await route.continue()
    })
    await page.getByRole('searchbox').fill('rien')
    await expect(button(page, 'Retirer le filtre : « rien »')).toBeVisible()
    await expect(summary(page)).toHaveCount(0)
    answer()
    await expect(page.getByText('Aucune opération ne correspond.')).toBeVisible()
  })

  test('a failed refresh leaves the detail as it was', async ({ page, server, authenticator: _ }) => {
    const { space, courant } = await books(page, server)
    const op = await operation(page, space, courant, '-20', 'CHF', { payee: 'Kiosque' })
    await page.goto(`/operations/${op.id}`)
    await expect(title(page, 'Kiosque')).toBeVisible()
    await page.route(`**/operations/${op.id}`, (route) => route.abort())
    const failed = page.waitForEvent('requestfailed', (request) => request.url().endsWith(op.id))
    await page.evaluate(() => window.dispatchEvent(new Event('visibilitychange')))
    await failed
    await expect(page.getByText('Les chiffres affichés ne sont peut-être plus à jour')).toBeVisible()
    await expect(title(page, 'Kiosque')).toBeVisible()
  })

  test('an operation that two pages give is shown once', async ({ page, server, authenticator: _ }) => {
    const { space, courant } = await books(page, server)
    const user = (await call(page, 'GET', '/me')).id
    server.sql(`WITH o AS (
        INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
        SELECT '${space}', gen_random_uuid(), '${courant}', 'CHF', -1, current_date - g, 'posted', '${user}' FROM generate_series(1, 501) g
        RETURNING id, amount)
      INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
      SELECT '${space}', gen_random_uuid(), id, '${courant}', 'CHF', amount, 'category' FROM o`)
    let first: unknown
    await page.route('**/operations?*limit=500*', async (route) => {
      const answer = await route.fetch()
      const body = await answer.json()
      // As when one is entered between the two: the second page gives the last of the first again.
      if (route.request().url().includes('cursor=')) body.operations.unshift(first)
      else first = body.operations.at(-1)
      await route.fulfill({ response: answer, json: body })
    })
    await list(page)
    await expect(async () => {
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
      await expect(page.getByText('Fin de la liste')).toBeVisible({ timeout: 100 })
      await expect(page.locator('li.op[aria-posinset="501"]')).toBeInViewport({ timeout: 100 })
    }).toPass({ intervals: [50], timeout: 15_000 })
    await expect(page.locator('li.op[aria-posinset="502"]')).toHaveCount(0)
  })
})

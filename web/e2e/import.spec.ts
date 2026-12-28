// Bank files read, checked, written and taken back, on the real binary.
import type { Page } from '@playwright/test'
import { call, day, operation, spaceId, start } from './app'
import { camt, csv, iban, otherIban, pocketMove } from './bank-files'
import { button, expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH' })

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

const choose = (page: Page, ...files: ReturnType<typeof camt>[]) => page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles(files)
const commit = (page: Page) => page.locator('.commit button')
const doubts = (page: Page) => page.locator('.doubt')
const operations = async (page: Page, space: string) =>
  (await call<{ operations: { id: string; amount: { amount: string }; version: number }[] }>(page, 'GET', `/spaces/${space}/operations`)).operations

/** A file with a doubt, a linked entry and two new rows. */
async function withDoubt(page: Page, space: string, courant: string) {
  await operation(page, space, courant, '-62.40', 'CHF', { payee: 'Courses', date: day(-4) })
  await operation(page, space, courant, '-62.40', 'CHF', { payee: 'Repas', date: day(-2) })
  await operation(page, space, courant, '-34', 'CHF', { payee: 'Billet', date: day(-2) })
  return camt(
    'decembre.xml',
    iban,
    [[3, '-62.40', 'Epicerie du Coin'], [2, '-34.00', 'Billet de train'], [2, '6200.00', 'Salaire Exemple'], [5, '-42.90', 'Meubles Exemple']],
    '1000.00',
  )
}

test('a known account, a doubt, the balances, the bank text, the same file twice', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  const file = await withDoubt(page, space, courant)
  await page.getByRole('navigation').getByRole('link', { name: 'Opérations' }).click()
  await page.getByRole('main').getByRole('link', { name: 'Importer' }).click()
  await choose(page, file)

  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(doubts(page)).toHaveCount(1)
  await expect(doubts(page)).toContainText('Est-ce la même dépense ?')
  // The focus goes to the first doubt, and the button to what is left.
  await expect(doubts(page).getByRole('radio').first()).toBeFocused()
  await expect(commit(page)).toHaveText('Encore 1 ligne à vérifier')
  await expect(commit(page)).toHaveAttribute('aria-disabled', 'true')
  await doubts(page).getByText('« Courses »').click()
  await expect(commit(page)).toHaveText('Importer 4 opérations')
  await expect(commit(page)).toBeFocused()

  // A category changed, then a row left out and taken back.
  await page.getByRole('button', { name: /Meubles Exemple/ }).click()
  await page.getByRole('dialog').getByLabel('Catégorie').selectOption({ label: 'Cadeaux' })
  await button(page, 'Terminé').click()
  await expect(page.getByRole('button', { name: /Meubles Exemple/ })).toContainText('Cadeaux')
  await page.getByRole('button', { name: /Salaire Exemple/ }).click()
  await button(page, 'Ne pas importer cette ligne').click()
  await expect(commit(page)).toHaveText('Importer 3 opérations')
  await page.getByRole('button', { name: /Salaire Exemple/ }).click()
  await button(page, 'Importer cette ligne').click()
  await expect(commit(page)).toHaveText('Importer 4 opérations')

  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByRole('heading', { name: '4 opérations à jour' })).toBeVisible()
  await expect(page.getByText('2 ajoutées, 2 reliées à vos saisies.')).toBeVisible()
  // The other entry of the same amount stays, so the balances differ.
  await expect(page.getByText(/^Écart de −62/)).toBeVisible()
  await expect(page.getByRole('link', { name: /sans catégorie/ })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: '4 opérations à jour' })).toBeVisible()

  await page.getByRole('link', { name: /sans catégorie/ }).click()
  await expect(page.getByRole('button', { name: 'Retirer le filtre : Sans catégorie' })).toBeVisible()
  await page.getByRole('link', { name: /Billet/ }).first().click()
  await expect(page.getByText('Billet de train')).toBeVisible()
  await expect(page.getByText(/Reliée au relevé « decembre.xml »/)).toBeVisible()

  await page.goto('/import')
  await choose(page, file)
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.locator('.tiles')).toContainText('déjà importées4')
  await expect(commit(page)).toHaveText('Importer 0 opération')
  expect(await operations(page, space)).toHaveLength(5)
})

test('an unknown account is created from the file, and the reload keeps the answers', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  // The empty home leads to it.
  await page.getByRole('main').getByRole('link', { name: 'Importer' }).click()
  await choose(page, camt('releve.xml', otherIban, [[9, '-10.00', 'Kiosque'], [8, '-20.00', 'Librairie']], '500.00'))
  await expect(title(page, 'Nouveau compte')).toBeVisible()
  await expect(page.getByText('Numéro •••• 3000')).toBeVisible()
  await expect(page.getByLabel('Solde au départ')).toHaveValue('500.00')
  await page.getByLabel('Nom').fill('Joint')
  await button(page, 'Créer et continuer').click()
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Joint' })).toBeVisible()

  await page.getByRole('button', { name: /Kiosque/ }).click()
  await button(page, 'Ne pas importer cette ligne').click()
  await expect(commit(page)).toHaveText('Importer 1 opération')
  // Nothing of the file is in the address or in the storage of the browser.
  expect(page.url()).toMatch(/\/import\/preview$/)
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, history.state]))).not.toContain('Kiosque')
  await page.reload()
  await expect(commit(page)).toHaveText('Importer 1 opération')
  await page.goto('/import')
  await expect(page.getByRole('heading', { name: 'Un import de « releve.xml » est en attente' })).toBeVisible()
  await page.getByRole('link', { name: 'Continuer' }).click()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  await page.goBack()
  await expect(title(page, 'Importer')).toBeVisible()
})

test('the columns of a CSV are asked once', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  await page.goto('/import')
  await choose(page, csv('a.csv', [[6, '-48.20', 'Boulangerie'], [5, '12,4O', 'Illisible']]))
  await expect(title(page, 'Colonnes du fichier')).toBeVisible()
  await page.getByLabel('Date', { exact: true }).selectOption({ label: 'Jour' })
  await page.getByLabel('Écriture de la date').selectOption('02.01.2006')
  await page.getByLabel('Montant', { exact: true }).selectOption({ label: 'Somme' })
  await page.getByLabel('Libellé', { exact: true }).selectOption({ label: 'Motif' })
  await page.getByLabel('Devise du fichier').selectOption('CHF')
  const read = page.locator('.op')
  await expect(read.first()).toContainText('Boulangerie')
  await expect(read.first()).toContainText('−48')
  await expect(page.getByText('Montant illisible : cette ligne ne sera pas importée.')).toBeVisible()
  await button(page, 'C’est juste, continuer').click()

  // The file names no account.
  await button(page, 'Ce compte existe déjà : le choisir').click()
  await page.getByLabel('Compte', { exact: true }).selectOption(courant)
  await button(page, 'Continuer').click()
  await expect(page.getByText('montant illisible')).toBeVisible()
  await expect(page.locator('.raw')).toContainText('Illisible')
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()

  await page.goto('/import')
  await choose(page, csv('b.csv', [[4, '-7.00', 'Kiosque']]))
  await expect(title(page, 'Vérifier')).toBeVisible()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  expect(await operations(page, space)).toHaveLength(2)
})

test('changing the account of a file can create one', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  await page.goto('/import')
  await choose(page, csv('a.csv', [[6, '-48.20', 'Boulangerie']]))
  await page.getByLabel('Date', { exact: true }).selectOption({ label: 'Jour' })
  await page.getByLabel('Écriture de la date').selectOption('02.01.2006')
  await page.getByLabel('Montant', { exact: true }).selectOption({ label: 'Somme' })
  await page.getByLabel('Libellé', { exact: true }).selectOption({ label: 'Motif' })
  await page.getByLabel('Devise du fichier').selectOption('CHF')
  await button(page, 'C’est juste, continuer').click()
  // The wrong choice.
  await button(page, 'Ce compte existe déjà : le choisir').click()
  await page.getByLabel('Compte', { exact: true }).selectOption(courant)
  await button(page, 'Continuer').click()

  await button(page, 'Changer le compte Courant').click()
  await button(page, 'Créer un nouveau compte').click()
  // Filled from the file, as on the first visit.
  await expect(page.getByLabel('Date de départ')).toHaveValue(day(-6))
  await page.getByLabel('Nom').fill('Joint')
  await button(page, 'Créer et continuer').click()
  await expect(page.getByRole('heading', { name: 'Joint' })).toBeVisible()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  const list = await call<{ operations: { account_id: string }[] }>(page, 'GET', `/spaces/${space}/operations`)
  expect(list.operations).toHaveLength(1)
  expect(list.operations[0].account_id).not.toBe(courant)
})

test('changing the account a file names offers no new one', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await books(page, server)
  await page.goto('/import')
  await choose(page, camt('mois.xml', iban, [[3, '-10.00', 'Kiosque']]))
  await button(page, 'Changer le compte Courant').click()
  await expect(page.getByLabel('Compte', { exact: true })).toBeVisible()
  await expect(button(page, 'Créer un nouveau compte')).toHaveCount(0)
})

test('an answer on one row is seen on the others', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban,
    opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: day(-5),
  })
  await page.goto('/import')
  // Both older rows prove the balance that the account starts with, so long as both are written.
  await choose(page, camt('ancien.xml', iban, [[9, '-10.00', 'Ancien un'], [8, '-20.00', 'Ancien deux'], [3, '-5.00', 'Recent']], '1030.00'))
  const other = page.locator('li.op', { hasText: 'Ancien deux' })
  await expect(other).not.toContainText('avant le départ du compte')
  await page.getByRole('button', { name: /Ancien un/ }).click()
  await button(page, 'Ne pas importer cette ligne').click()
  await expect(other).toContainText('avant le départ du compte')
  await expect(commit(page)).toHaveText('Importer 1 opération')
})

test('a move to a pocket says that it is a transfer, until one says it is not', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  await page.goto('/import')
  await choose(page, pocketMove('revolut.csv'))
  await button(page, 'Créer et continuer').click()
  const row = page.getByRole('button', { name: /From CHF/ })
  await expect(row).toContainText('virement, autre côté attendu')
  await row.click()
  await expect(page.getByRole('dialog').getByLabel('Catégorie')).toHaveCount(0)
  await button(page, 'Ce n’est pas un virement, l’ajouter telle quelle').click()
  await expect(row).not.toContainText('virement')
  await row.click()
  await expect(page.getByRole('dialog').getByLabel('Catégorie')).toBeVisible()
  await expect(button(page, 'C’est bien un virement')).toBeVisible()
})

test('the columns can be corrected, and a doubtful row already imported added', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space, courant } = await books(page, server)
  await page.goto('/import')
  await choose(page, csv('a.csv', [[6, '-4.50', 'Cafe'], [5, '-3.00', 'Pain']]))
  await page.getByLabel('Date', { exact: true }).selectOption({ label: 'Jour' })
  await page.getByLabel('Écriture de la date').selectOption('02.01.2006')
  await page.getByLabel('Montant', { exact: true }).selectOption({ label: 'Somme' })
  await page.getByLabel('Libellé', { exact: true }).selectOption({ label: 'Motif' })
  await page.getByLabel('Devise du fichier').selectOption('CHF')
  await button(page, 'C’est juste, continuer').click()
  await button(page, 'Ce compte existe déjà : le choisir').click()
  await page.getByLabel('Compte', { exact: true }).selectOption(courant)
  await button(page, 'Continuer').click()

  // Back to the columns, with the file at hand: they come filled in.
  await button(page, 'Corriger les colonnes').click()
  await expect(title(page, 'Colonnes du fichier')).toBeVisible()
  await expect(page.getByLabel('Devise du fichier')).toHaveValue('CHF')
  await button(page, 'C’est juste, continuer').click()
  await expect(title(page, 'Vérifier')).toBeVisible()
  // After a reload the file is gone, and the screen says so.
  await page.reload()
  await expect(page.getByText('Pour corriger les colonnes, choisissez à nouveau le fichier.')).toBeVisible()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()

  await page.goto('/import')
  await choose(page, csv('b.csv', [[6, '-4.50', 'Cafe']]))
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByText('1 ligne non ajoutée, peut-être à tort : même jour, même montant qu’un autre fichier')).toBeVisible()
  await expect(commit(page)).toHaveText('Importer 0 opération')
  await button(page, 'L’ajouter quand même').click()
  await expect(commit(page)).toHaveText('Importer 1 opération')
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  expect(await operations(page, space)).toHaveLength(3)
})

test('a transfer over two files, chosen together and read in the order of their names', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space } = await books(page, server)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Réserve', type: 'savings', currency: 'CHF', iban: otherIban,
    opening_balance: { amount: '0', currency: 'CHF' }, opening_date: '2020-01-01',
  })
  await page.goto('/import')
  await choose(
    page,
    camt('2-reserve.xml', otherIban, [[3, '500.00', 'Depuis le courant']]),
    camt('1-courant.xml', iban, [[3, '-500.00', 'Vers la reserve']]),
  )
  await expect(page.getByText('Fichier 1 sur 2')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Courant' })).toBeVisible()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  await button(page, 'Fichier suivant (2 sur 2)').click()
  await expect(page.getByText('Fichier 2 sur 2')).toBeVisible()
  // The same amount the other way: asked, as nothing says it is a transfer.
  await expect(doubts(page)).toContainText('Est-ce un virement entre vos comptes ?')
  await doubts(page).getByText(/Un virement avec l’opération/).click()
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  const list = await call<{ operations: { transfer?: { state: string } }[] }>(page, 'GET', `/spaces/${space}/operations`)
  expect(list.operations.map((o) => o.transfer?.state)).toEqual(['complete', 'complete'])
})

test('taking an import back, and a refusal', async ({ page, server, authenticator: _ }) => {
  test.slow()
  const { space } = await books(page, server)
  const file = camt('mois.xml', iban, [[3, '-10.00', 'Kiosque'], [2, '-20.00', 'Librairie']])
  await page.goto('/import')
  await choose(page, file)
  await commit(page).click()
  await button(page, 'Annuler cet import').click()
  const asked = page.getByRole('dialog')
  await expect(asked).toContainText('mois.xml')
  await expect(asked).toContainText('2 opérations ajoutées seront supprimées.')
  await asked.getByRole('button', { name: 'Annuler l’import' }).click()
  await expect(title(page, 'Importer')).toBeVisible()
  expect(await operations(page, space)).toHaveLength(0)

  await choose(page, file)
  await commit(page).click()
  await expect(title(page, 'Importé')).toBeVisible()
  // « Défaire » names the file and says that it is all of it.
  await page.goto('/operations')
  await button(page, 'Défaire').click()
  await expect(page.getByRole('dialog')).toContainText('Cela défait tout l’import de « mois.xml » : 2 opérations.')
  await button(page, 'Fermer').click()

  const [first] = await operations(page, space)
  await call(page, 'PATCH', `/spaces/${space}/operations/${first.id}`, { version: first.version, note: 'changée' })
  await page.goto('/import')
  await button(page, 'Annuler l’import de mois.xml').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Annuler l’import' }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible()
  await button(page, 'Garder').click()
  expect(await operations(page, space)).toHaveLength(2)
})

test.describe('with requests that the test holds', () => {
  test.use({ serviceWorkers: 'block' })

  test('an answer asks no page again, only the rows it changed', async ({ page, server, authenticator: _ }) => {
    test.slow()
    await books(page, server)
    await page.goto('/import')
    await choose(page, camt('mois.xml', iban, [[3, '-10.00', 'Kiosque'], [2, '-20.00', 'Librairie']]))
    await expect(page.getByRole('button', { name: /Librairie/ })).toBeVisible()
    let asked = 0
    page.on('request', (request) => request.url().includes('/imports/preview/rows') && asked++)
    await page.getByRole('button', { name: /Librairie/ }).click()
    await page.getByRole('dialog').getByLabel('Catégorie').selectOption({ label: 'Cadeaux' })
    await button(page, 'Terminé').click()
    await page.getByRole('button', { name: /Kiosque/ }).click()
    await button(page, 'Ne pas importer cette ligne').click()
    await expect(commit(page)).toHaveText('Importer 1 opération')
    await expect(page.getByRole('button', { name: /Librairie/ })).toContainText('Cadeaux')
    expect(asked).toBe(0)
  })

  test('a second answer given while the rows are asked again stays', async ({ page, server, authenticator: _ }) => {
    test.slow()
    await start(page, server)
    const space = await spaceId(page)
    await call(page, 'POST', `/spaces/${space}/accounts`, {
      name: 'Courant', type: 'current', currency: 'CHF', iban,
      opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: day(-5),
    })
    await page.goto('/import')
    await choose(page, camt('ancien.xml', iban, [[9, '-10.00', 'Ancien un'], [8, '-20.00', 'Ancien deux'], [3, '-5.00', 'Recent']], '1030.00'))
    // A list of one decision, which the first answer changes: it is asked again.
    await page.getByLabel('Lignes affichées').selectOption('new')
    await expect(page.getByRole('button', { name: /Recent/ })).toBeVisible()

    let release = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    let reached = () => {}
    const asking = new Promise<void>((resolve) => (reached = resolve))
    let answers = 0
    await page.route('**/imports/preview/rows**', async (route) => {
      const response = await route.fetch() // the rows as they are after the first answer alone
      reached()
      await held
      await route.fulfill({ response }).catch(() => {})
    })
    let free = () => {}
    const second = new Promise<void>((resolve) => (free = resolve))
    await page.route('**/imports/preview', async (route) => {
      if (route.request().method() === 'PATCH' && ++answers === 2) await second
      await route.fallback()
    })

    await page.getByRole('button', { name: /Ancien un/ }).click()
    await button(page, 'Ne pas importer cette ligne').click()
    await asking
    const recent = page.locator('li.op', { hasText: 'Recent' })
    await recent.getByRole('button').click()
    await button(page, 'Ne pas importer cette ligne').click()
    await expect(recent).toContainText('non importée')
    release()
    // The late reply must not take the second answer away while it waits for its own.
    await page.waitForTimeout(1000)
    await expect(recent).toContainText('non importée', { timeout: 100 })
    free()
    await expect(commit(page)).toHaveText('Importer 0 opération')
  })

  test('something changed by someone else, then a lost answer', async ({ page, server, authenticator: _ }) => {
    test.slow()
    const { space, courant } = await books(page, server)
    await page.goto('/import')
    await choose(page, camt('mois.xml', iban, [[3, '-10.00', 'Kiosque'], [2, '-20.00', 'Librairie']]))
    await page.getByRole('button', { name: /Librairie/ }).click()
    await button(page, 'Ne pas importer cette ligne').click()
    await expect(commit(page)).toHaveText('Importer 1 opération')
    await operation(page, space, courant, '-10', 'CHF', { payee: 'Journal', date: day(-3) })
    await commit(page).click()
    await expect(page.getByRole('alert')).toContainText('Quelque chose a changé entre-temps')
    // The answer is kept, and the row is now linked to the new entry.
    await expect(page.getByRole('button', { name: /Librairie/ })).toContainText('non importée')
    await expect(page.getByRole('button', { name: /Kiosque/ })).toContainText('reliée à votre saisie')

    await page.route('**/imports/preview/commit', async (route) => {
      await route.fetch()
      await route.abort()
    })
    await commit(page).click()
    await expect(title(page, 'Importé')).toBeVisible()
    await expect(page.getByRole('heading', { name: '1 opération à jour' })).toBeVisible()
    expect(await operations(page, space)).toHaveLength(1)
  })

  test('the bank of a new account is proposed from the IBAN of the file', async ({ page, server, authenticator: _ }) => {
    // An invented bank under the code of the test IBAN.
    await page.route('**/banks.csv', (route) => route.fulfill({ contentType: 'text/csv', body: 'country;code;name;site\nDE;37040;Banque Inventée;\n' }))
    await start(page, server)
    await page.goto('/import')
    await choose(page, camt('releve.xml', otherIban, [[9, '-10.00', 'Kiosque']]))
    await expect(page.locator('.bank-found')).toContainText('Banque Inventée Nom, logo et devise proposés')
    await expect(page.getByLabel('Nom')).toHaveValue('Banque Inventée')
    await button(page, 'Créer et continuer').click()
    await expect(page.getByRole('heading', { name: 'Banque Inventée' })).toBeVisible()
  })

  test('progress, cancelling and a file that is too large or not a statement', async ({ page, server, authenticator: _ }) => {
    test.slow()
    await books(page, server)
    await page.goto('/import')
    let release = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    await page.route('**/imports', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback()
      await held
      // Given up by the page already.
      await route.abort().catch(() => {})
    })
    await choose(page, camt('mois.xml', iban, [[3, '-10.00', 'Kiosque']]))
    await expect(page.getByRole('progressbar')).toBeVisible()
    await button(page, 'Annuler').click()
    await expect(page.getByLabel('Choisir un ou plusieurs fichiers')).toBeVisible()
    release()
    await page.unroute('**/imports')

    await choose(page, { name: 'gros.csv', mimeType: 'text/csv', buffer: Buffer.alloc((10 << 20) + 1, 'a') })
    await expect(page.getByRole('alert')).toContainText('trop gros')
    await button(page, 'Revenir aux fichiers').click()
    await choose(page, { name: 'lettre.txt', mimeType: 'text/plain', buffer: Buffer.from('%PDF-1.7') }, camt('mois.xml', iban, [[3, '-10.00', 'Kiosque']]))
    await expect(page.getByRole('alert')).toBeVisible()
    await button(page, 'Fichier suivant (2 sur 2)').click()
    await expect(title(page, 'Vérifier')).toBeVisible()
  })
})

for (const width of [390, 1100]) {
  test(`by the keyboard alone, ${width} px`, async ({ page, server, authenticator: _ }) => {
    test.slow()
    await page.setViewportSize({ width, height: 844 })
    const { space, courant } = await books(page, server)
    const file = await withDoubt(page, space, courant)
    // Listened to from the start: asked for together with the key, the chooser is at times not caught.
    page.on('filechooser', () => {})
    await page.goto('/import')
    // The screen gives the focus to its title once: not after this test has moved it.
    await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
    const input = page.getByLabel('Choisir un ou plusieurs fichiers')
    await input.focus()
    const chooser = page.waitForEvent('filechooser')
    await page.keyboard.press('Enter')
    await (await chooser).setFiles(file)
    await expect(doubts(page).getByRole('radio').first()).toBeFocused()
    // Arrows choose without taking the focus away.
    await page.keyboard.press('ArrowDown')
    await expect(doubts(page).getByRole('radio').nth(1)).toBeFocused()
    await expect(doubts(page).getByRole('radio').nth(1)).toBeChecked()
    await expect(commit(page)).toHaveText('Importer 4 opérations')
    // Pressed while the answer is on its way, the button does nothing.
    await expect(commit(page)).toHaveAttribute('aria-disabled', 'false')
    await commit(page).focus()
    await page.keyboard.press('Enter')
    await expect(title(page, 'Importé')).toBeFocused()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
  })
}

test('a long file stays smooth', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await books(page, server)
  await page.goto('/import')
  await choose(page, camt('annee.xml', iban, Array.from({ length: 4000 }, (_, i) => [1 + (i % 300), `-${i + 1}.00`, `Ligne ${i}`])))
  await expect(commit(page)).toHaveText(/^Importer 4.000 opérations$/, { timeout: 30_000 })
  for (let n = 0; n < 6; n++) {
    await page.mouse.wheel(0, 20_000)
    await page.waitForTimeout(300)
  }
  await expect.poll(() => page.locator('li.op').count()).toBeGreaterThan(0)
  expect(await page.locator('li.op').count()).toBeLessThan(250)
})

// Taking over a history on the real binary: its export, then the statements in one press, then the control.
import { accessible, call, day, spaceId, start } from './app'
import { camt, csv, iban } from './bank-files'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

type Line = [date: string, amount: string, label: string, category: string]

const lines: Line[] = [
  ['2025-01-05', '-20.00', 'Kiosque', 'Journaux'],
  ['2025-01-12', '-4.50', 'Café', 'Sorties'],
  ['2025-01-12', '-4.50', 'Café', 'Sorties'],
  ['2025-01-20', '-9.00', 'Seulement ici', 'Sorties'],
  ['2025-02-05', '-20.00', 'Kiosque', 'Journaux'],
  ['2025-03-05', '-20.00', 'Kiosque', 'Journaux'],
]

const history = {
  name: 'historique.csv',
  mimeType: 'text/csv',
  buffer: Buffer.from(['Date;Compte;Montant;Libellé;Catégorie', ...lines.map(([d, a, l, c]) => `${d};Courant;${a};${l};${c}`)].join('\n') + '\n'),
}

/** The camt.053 statement of one month, with the balances that follow from 1000 at the start. */
function month(m: string) {
  const bank = lines.filter((l) => l[2] !== 'Seulement ici')
  const sum = (list: Line[]) => (list.reduce((n, l) => n + Math.round(Number(l[1]) * 100), 100000) / 100).toFixed(2)
  const own = bank.filter((l) => l[0].startsWith(m))
  const amount = (a: string) => `<Amt Ccy="CHF">${a.replace('-', '')}</Amt><CdtDbtInd>${a.startsWith('-') ? 'DBIT' : 'CRDT'}</CdtDbtInd>`
  const balance = (code: string, a: string) => `<Bal><Tp><CdOrPrtry><Cd>${code}</Cd></CdOrPrtry></Tp>${amount(a)}</Bal>`
  return {
    name: `releve-${m}.xml`,
    mimeType: 'text/xml',
    buffer: Buffer.from(
      `<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>` +
        `<FrToDt><FrDtTm>${m}-01T00:00:00</FrDtTm><ToDtTm>${m}-28T23:59:59</ToDtTm></FrToDt>` +
        `<Acct><Id><IBAN>${iban}</IBAN></Id><Ccy>CHF</Ccy></Acct>` +
        balance('OPBD', sum(bank.filter((l) => l[0] < `${m}-01`))) +
        balance('CLBD', sum(bank.filter((l) => l[0] < `${m}-99`))) +
        own.map(([d, a, l], i) => `<Ntry>${amount(a)}<Sts>BOOK</Sts><BookgDt><Dt>${d}</Dt></BookgDt><AcctSvcrRef>${m}-${i}</AcctSvcrRef><AddtlNtryInf>${l.toUpperCase()}</AddtlNtryInf></Ntry>`).join('') +
        `</Stmt></BkToCstmrStmt></Document>`,
    ),
  }
}

test('a history, then its statements in one press, then the control', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban,
    opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2024-12-01',
  })
  const choose = (...files: (typeof history)[]) => page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles(files)

  await page.goto('/import')
  await choose(history)
  await expect(title(page, 'Colonnes du fichier')).toBeVisible()
  await expect(page.getByLabel('Historique d’une autre application')).toBeChecked()
  const currency = page.getByLabel('Devise du fichier')
  if (await currency.count()) await currency.selectOption('CHF')
  await accessible(page, 'columns of a history')
  await button(page, 'C’est juste, continuer').click()

  await expect(title(page, 'Nouveau compte')).toBeVisible()
  // The account of that name is proposed.
  await expect(page.getByLabel('Compte', { exact: true }).locator('option:checked')).toHaveText('Courant')
  await button(page, 'Continuer').click()

  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByText('Toute la famille verra ces noms de catégories.')).toBeVisible()
  await page.getByText(/catégories du fichier/).click()
  await expect(page.getByLabel('Journaux')).toHaveValue('new')
  await accessible(page, 'preview of a history')
  await page.locator('.commit button').first().click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByRole('heading', { name: '6 opérations à jour' })).toBeVisible()

  // The statements out of order, named so that their names would take them backwards.
  await page.goto('/import')
  const [jan, feb, mar] = ['2025-01', '2025-02', '2025-03'].map(month)
  await choose({ ...mar, name: 'a.xml' }, { ...jan, name: 'c.xml' }, { ...feb, name: 'b.xml' })
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByText('Fichier 1 sur 3')).toBeVisible()
  await expect(page.locator('.commit button').first()).toHaveText('Importer 3 opérations')
  await button(page, 'Importer les 3 fichiers sans doute').click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByText('0 ajoutée, 5 reliées à vos saisies.')).toBeVisible()
  await expect(page.getByText('3 fichiers', { exact: true })).toBeVisible()
  await expect(page.getByText('3 fichiers ont fini avec un écart avec la banque.')).toBeVisible()

  await page.getByRole('link', { name: 'Contrôle de l’historique' }).click()
  await expect(title(page, 'Contrôle de l’historique')).toBeVisible()
  const january = page.locator('[data-month="2025-01"]')
  await expect(january).toContainText('écart')
  await expect(page.locator('[data-month="2025-02"]')).toContainText('écart')
  await accessible(page, 'control of the history')
  await january.getByRole('link', { name: '1 opération dans aucun relevé' }).click()
  await expect(page.getByText('Seulement ici')).toBeVisible()
  await expect(page.getByText('Kiosque')).toHaveCount(0)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/import/control')
  await expect(january).toBeVisible()
})

// What was answered for one file does not serve the next: in one press, a file that asks stops the run.
test('two files of the same titles in two currencies stop at the second', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const account = async (name: string, currency: string) =>
    (await call(page, 'POST', `/spaces/${space}/accounts`, {
      name, type: 'current', currency, opening_balance: { amount: '0', currency }, opening_date: '2024-01-01',
    })).id
  const francs = await account('Francs', 'CHF')
  await account('Euros', 'EUR')
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([csv('1-francs.csv', [[5, '-10.00', 'Kiosque']]), csv('2-euros.csv', [[4, '-20.00', 'Librairie']])])
  await page.getByLabel('Devise du fichier').selectOption('CHF')
  await button(page, 'C’est juste, continuer').click()
  await button(page, 'Ce compte existe déjà : le choisir').click()
  await page.getByLabel('Compte', { exact: true }).selectOption({ label: 'Francs' })
  await button(page, 'Continuer').click()
  await button(page, 'Importer les 2 fichiers sans doute').click()
  await expect(title(page, 'Colonnes du fichier')).toBeVisible()
  await expect(page.getByText('Fichier 2 sur 2')).toBeVisible()
  const { operations } = await call<{ operations: { account_id: string }[] }>(page, 'GET', `/spaces/${space}/operations`)
  expect(operations.map((o) => o.account_id)).toEqual([francs])
})

// Sorted by period before anything is written: a period that could not be asked for stops everything.
test('a period that cannot be read now writes nothing and says so', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await page.route('**/api/v1/spaces/*/imports', (route) =>
    route.request().method() === 'POST'
      ? route.fulfill({ status: 429, contentType: 'application/problem+json', body: '{"status":429,"code":"rate_limited"}' })
      : route.continue(),
  )
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([month('2025-02'), month('2025-01')])
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(button(page, 'Revenir aux fichiers')).toBeVisible()
  await expect(page.getByRole('button', { name: /Fichier suivant/ })).toHaveCount(0)
})

// Nothing in these files says which of the two accounts they are: in one press, the second is shown first.
test('a file whose account is a guess stops the run', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const account = async (name: string) =>
    (await call(page, 'POST', `/spaces/${space}/accounts`, {
      name, type: 'current', currency: 'CHF', opening_balance: { amount: '0', currency: 'CHF' }, opening_date: '2024-01-01',
    })).id
  const joint = await account('Joint')
  await account('Vacances')
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([csv('1-joint.csv', [[5, '-10.00', 'Kiosque']]), csv('2-vacances.csv', [[4, '-20.00', 'Librairie']])])
  await page.getByLabel('Devise du fichier').selectOption('CHF')
  await button(page, 'C’est juste, continuer').click()
  await button(page, 'Ce compte existe déjà : le choisir').click()
  await page.getByLabel('Compte', { exact: true }).selectOption({ label: 'Joint' })
  await button(page, 'Continuer').click()
  await button(page, 'Importer les 2 fichiers sans doute').click()
  // Shown with the account proposed, not written.
  await expect(title(page, 'Vérifier')).toBeVisible()
  await expect(page.getByText('Fichier 2 sur 2')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Joint' })).toBeVisible()
  const { operations } = await call<{ operations: { account_id: string }[] }>(page, 'GET', `/spaces/${space}/operations`)
  expect(operations.map((o) => o.account_id)).toEqual([joint])
})

// Two purchases of one amount, the history knows one: the question says that its entry is taken already.
test('the question says which line already holds the entry, and offers to add first', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const id = (await call(page, 'POST', `/spaces/${space}/accounts`, {
    name: 'Courant', type: 'current', currency: 'CHF', iban, opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2024-12-01',
  })).id
  const imported = async (file: { name: string; mimeType: string; buffer: Buffer }, mapping?: object, account?: boolean) => {
    await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64'), mapping })
    if (account) await call(page, 'PATCH', `/spaces/${space}/imports/preview`, { accounts: [{ key: '', currency: 'CHF', account_id: id }] })
    const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
    await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
  }
  await imported(
    { ...history, buffer: Buffer.from(`Date;Montant\n${day(-30)};-4.50\n`) },
    { encoding: 'utf-8', separator: ';', header: true, history: true, date: 1, amount: 2, date_format: '2006-01-02', decimal: '.', money: 'CHF' },
    true,
  )
  // A first statement links the entry; the next one brings a second coffee the history does not know.
  await imported(camt('matin.xml', iban, [[30, '-4.50', 'Cafe du matin']]))
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles([camt('midi.xml', iban, [[29, '-4.50', 'Cafe de midi']])])
  const doubt = page.locator('.doubt')
  await expect(doubt).toContainText('Est-elle déjà dans vos comptes ?')
  await expect(doubt).toContainText(/Déjà reliée à la ligne du .+ \(« Cafe du matin »\) : s’il y a eu deux paiements, ajoutez celui-ci\./)
  await expect(doubt.locator('label').first()).toContainText('l’ajouter quand même')
  await accessible(page, 'a question about a linked entry')
  if (process.env.TALENT_SHOTS) {
    for (const [name, width] of [['ordinateur', 1280], ['telephone', 390]] as const) {
      await page.setViewportSize({ width, height: 844 })
      await page.screenshot({ path: `${process.env.TALENT_SHOTS}/08-question-${name}.png`, fullPage: true })
    }
  }
})

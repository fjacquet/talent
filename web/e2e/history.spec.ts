// Taking over a history on the real binary: its export, then the statements in one press, then the control.
import { accessible, call, spaceId, start } from './app'
import { iban } from './bank-files'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

const shots = process.env.TALENT_SHOTS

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
  const shot = async (name: string) => shots && (await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true }))

  await page.goto('/import')
  await choose(history)
  await expect(title(page, 'Colonnes du fichier')).toBeVisible()
  await expect(page.getByLabel('Historique d’une autre application')).toBeChecked()
  const currency = page.getByLabel('Devise du fichier')
  if (await currency.count()) await currency.selectOption('CHF')
  await shot('01-colonnes')
  await accessible(page, 'columns of a history')
  await button(page, 'C’est juste, continuer').click()

  await expect(title(page, 'Nouveau compte')).toBeVisible()
  // The account of that name is proposed.
  await expect(page.getByLabel('Compte', { exact: true }).locator('option:checked')).toHaveText('Courant')
  await button(page, 'Continuer').click()

  await expect(title(page, 'Vérifier')).toBeVisible()
  await page.getByText(/catégories du fichier/).click()
  await expect(page.getByLabel('Journaux')).toHaveValue('new')
  await shot('02-verifier')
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
  await shot('03-fichiers')
  await button(page, 'Importer les 3 fichiers sans doute').click()
  await expect(title(page, 'Importé')).toBeVisible()
  await expect(page.getByText('0 ajoutée, 5 reliées à vos saisies.')).toBeVisible()
  await expect(page.getByText('3 fichiers')).toBeVisible()
  await shot('04-importe')

  await page.getByRole('link', { name: 'Contrôle de l’historique' }).click()
  await expect(title(page, 'Contrôle de l’historique')).toBeVisible()
  const january = page.locator('[data-month="2025-01"]')
  await expect(january).toContainText('écart')
  await expect(page.locator('[data-month="2025-02"]')).toContainText('écart')
  await shot('05-controle')
  await accessible(page, 'control of the history')
  await january.getByRole('link', { name: '1 opération dans aucun relevé' }).click()
  await expect(page.getByText('Seulement ici')).toBeVisible()
  await expect(page.getByText('Kiosque')).toHaveCount(0)
  await shot('06-liste')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/import/control')
  await expect(january).toBeVisible()
  await shot('07-controle-telephone')
})

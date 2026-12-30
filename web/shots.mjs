// The pictures of the README and of the guide, taken on the fictitious family of an empty sandbox:
//   docker compose -p talent-shots up --build --wait
//   cd web && node shots.mjs
//   docker compose -p talent-shots down --volumes
// Each run replaces them all, so that they follow the screens. Never point it at a real family.
import { mkdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const to = process.env.SHOTS ?? fileURLToPath(new URL('../docs/images', import.meta.url))
const computer = { width: 1280, height: 800 }
const phone = { width: 390, height: 844 }

const day = (ago) => new Date(Date.now() - ago * 86_400_000).toLocaleDateString('sv')
/** An invented statement of a bank, two of its rows being in the books already. */
const rows = [[1, '-23.40', 'MARCHE DU PONT'], [2, '-350.00', 'VIREMENT CARTE DE CREDIT'], [3, '-18.90', 'KIOSQUE DE LA GARE'], [4, '-74.20', 'PHARMACIE DU LAC'], [5, '-46.00', 'PISCINE DU NORD']]
const statement = `<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>
  <Acct><Id><IBAN>CH9300762011623852957</IBAN></Id><Ccy>CHF</Ccy></Acct>${rows.map(([ago, amount, text], i) => `
  <Ntry><Amt Ccy="CHF">${amount.slice(1)}</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>${day(ago)}</Dt></BookgDt><AcctSvcrRef>shot-${i}</AcctSvcrRef><AddtlNtryInf>${text}</AddtlNtryInf></Ntry>`).join('')}
</Stmt></BkToCstmrStmt></Document>`

const loan = async (page) => {
  await page.goto('/accounts')
  await page.getByRole('main').getByRole('link', { name: /Crédit voiture/ }).click()
  await page.getByRole('region', { name: /Tableau des échéances/ }).waitFor()
}
const preview = async (page) => {
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles({ name: 'releve.xml', mimeType: 'text/xml', buffer: Buffer.from(statement) })
  const row = page.getByText(/kiosque de la gare/i).first()
  const choose = page.getByRole('button', { name: 'Ce compte existe déjà : le choisir' })
  await row.or(choose).waitFor()
  // Asked the first time only.
  if (await choose.isVisible()) {
    await choose.click()
    await page.getByLabel('Compte', { exact: true }).selectOption({ label: 'Compte commun' })
    await page.getByRole('button', { name: 'Continuer' }).click()
    await row.waitFor()
  }
}

/** Name, address or steps, size, dark. */
const shots = [
  ['accueil', '/', computer],
  ['accueil-sombre', '/', computer, true],
  ['accueil-telephone', '/', phone],
  ['saisie-telephone', '/operations/new', phone],
  ['reste-a-vivre-telephone', '/reports/leeway', phone],
  ['comptes', '/accounts', computer],
  ['operations', '/operations', computer],
  ['importer', preview, computer],
  ['budgets', '/budgets', computer],
  ['echeances', '/schedules', computer],
  ['emprunt', loan, computer],
  ['titres', '/portfolio', computer],
  ['rapports', '/reports', computer],
  ['patrimoine', '/reports/net-worth', computer],
  ['bilan', '/reports/year', computer],
  ['impots', '/reports/tax', computer],
]

mkdirSync(to, { recursive: true })
const browser = await chromium.launch()
await Promise.all([[computer, false], [computer, true], [phone, false]].map(async ([size, dark]) => {
  const context = await browser.newContext({
    baseURL: 'http://localhost:8080', viewport: size, deviceScaleFactor: 2, locale: 'fr-CH', timezoneId: 'Europe/Zurich',
    colorScheme: dark ? 'dark' : 'light', reducedMotion: 'reduce',
  })
  const page = await context.newPage()
  page.setDefaultTimeout(10_000)
  await page.goto('/')
  await page.getByRole('button', { name: 'Entrer comme Alix' }).click()
  await page.getByRole('heading', { name: 'Famille Exemple' }).waitFor()
  for (const [name, where, of, night = false] of shots) {
    if (of !== size || night !== dark) continue
    if (typeof where === 'string') await page.goto(where)
    else await where(page)
    await page.getByRole('heading', { level: 1 }).waitFor()
    await page.waitForLoadState('networkidle')
    await page.screenshot({ path: `${to}/${name}.webp`, type: 'webp', quality: 85 })
    console.log(name)
  }
}))
await browser.close()

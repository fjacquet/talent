// The tax file: what is missing first, the figures under their codes, the CSV.
import { readFileSync } from 'node:fs'
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('the tax file says what is missing, then the figures under their codes', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const c = await categories(page, space)
  await operation(page, space, courant, '-120', 'CHF', { payee: 'Cabinet', category: c['Santé'] })
  await operation(page, space, courant, '-10', 'CHF')
  // A price has more decimals than its currency.
  const titres = (await account(page, space, 'Titres', 'CHF', '0', 'invest')).id
  const holding = crypto.randomUUID()
  const year = new Date().getFullYear()
  const day = `${year}-01-01`
  await call(page, 'POST', `/spaces/${space}/holdings`, { id: holding, account_id: titres, name: 'Alpha', symbol: 'ALPHA', nature: 'security', currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/trades`, { id: crypto.randomUUID(), holding_id: holding, day, kind: 'in', quantity: '2', amount: { amount: '100', currency: 'CHF' } })
  await call(page, 'PUT', `/spaces/${space}/holdings/${holding}/prices`, { day, price: '50.125' })

  await page.goto('/areas/reports')
  await page.getByRole('link', { name: 'Dossier impôts' }).click()
  await expect(title(page, 'Dossier impôts')).toBeVisible()
  // In January and February the page opens on the year before.
  await page.goto(`${new URL(page.url()).pathname}?year=${year}`)
  await expect(page.getByText('Codes de la déclaration vaudoise, guide 2025')).toBeVisible()

  const headings = page.getByRole('main').getByRole('heading', { level: 2 })
  await expect(headings).toHaveText(['Il manque', /^410 · Titres/, /^710 · Frais médicaux/])
  const block = (code: string) => page.locator('.tax-block').filter({ has: page.getByRole('heading', { name: new RegExp(`^${code} `) }) })
  await expect(block('410')).toContainText(/870,00\sCHF/)
  await expect(block('410')).toContainText(/50,125\sCHF/)
  await expect(block('710')).toContainText(/120,00\sCHF/)

  await page.getByRole('button', { name: 'Autres actions' }).click()
  const saved = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Télécharger en CSV' }).click()
  const file = readFileSync(await (await saved).path(), 'utf8')
  expect(file).toContain('710;Frais médicaux et dentaires;;payé, moins le remboursé;120.00;CHF')

  await accessible(page, 'tax file')
  // On a computer, one line an account or a security.
  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(block('410').getByRole('row', { name: /^Courant/ })).toContainText(/870,00\sCHF/)
  await expect(block('410').getByRole('row', { name: /^Alpha/ })).toContainText(/50,125\sCHF/)
  await accessible(page, 'tax file on a computer')
  // On paper, the screen's controls are gone and what is missing stays.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.emulateMedia({ media: 'print' })
  await expect(page.getByRole('button', { name: 'Autres actions' })).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Il manque' })).toBeVisible()
  await page.emulateMedia({ media: 'screen' })

  await page.getByRole('link', { name: '1 opération sans catégorie' }).click()
  await expect(page.locator('.summary')).toContainText('1 opération')
})

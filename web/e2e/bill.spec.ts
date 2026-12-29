import type { Page } from '@playwright/test'
import { encodeQR } from 'qr'
import { account, call, categories, day, drawnPng, operation, spaceId, start, stored } from './app'
import { button, expect, installed, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Op = { account_id: string; amount: { amount: string }; operated_on: string; state: string; payee?: string; note?: string }

// SIX, version 0200: one field a line.
const bill = (amount: string, creditor = 'Société Müller', message = 'Facture 1024') => {
  const lines = Array<string>(31).fill('')
  Object.assign(lines, { 0: 'SPC', 1: '0200', 2: '1', 3: 'CH4431999123000889012', 5: creditor, 18: amount, 19: 'CHF', 27: 'QRR' })
  Object.assign(lines, { 28: '210000000003139471430009017', 29: message, 30: 'EPD' })
  return lines.join('\n')
}

const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations
const amountField = (page: Page) => page.getByLabel('Montant', { exact: true })
const payee = (page: Page) => page.getByLabel('Chez qui ?')
const payOn = (page: Page) => page.getByLabel('À payer le', { exact: true })
const dialog = (page: Page) => page.getByRole('dialog', { name: 'Facture QR' })
const file = (page: Page) => dialog(page).getByLabel('Choisir un fichier')
const image = (buffer: Buffer, ext = 'gif') => ({ name: `bill.${ext}`, mimeType: `image/${ext}`, buffer })
const code = (text: string) => image(Buffer.from(encodeQR(text, 'gif', { scale: 6 })))

/** A PDF of one page per list, with its codes, as a company sends it. */
async function pdf(page: Page, pages: string[][]) {
  const other = await page.context().newPage()
  const img = (text: string) => `<img style="width:46mm;margin:10mm" src="data:image/gif;base64,${Buffer.from(encodeQR(text, 'gif', { scale: 6 })).toString('base64')}">`
  await other.setContent(pages.map((codes, i) => `<section style="break-after:page"><h1>Page ${i + 1}</h1>${codes.map(img).join('')}</section>`).join(''))
  const buffer = await other.pdf({ format: 'A4' })
  await other.close()
  return { name: 'bill.pdf', mimeType: 'application/pdf', buffer }
}

async function books(page: Page, server: Parameters<typeof start>[1]) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  return { space, courant }
}

async function open(page: Page) {
  await page.goto('/operations/new')
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await button(page, 'Facture QR').click()
  await expect(file(page)).toBeEnabled()
}

test('a PDF with other codes fills the entry, which asks when to pay', async ({ page, server, authenticator: _ }) => {
  const violations: string[] = []
  page.on('console', (message) => message.text().includes('Content Security Policy') && violations.push(message.text()))
  const { space, courant } = await books(page, server)
  const bytes = await pdf(page, [['https://example.org'], ['02:abc#def#1:46.95', bill('1949.75')]])
  await open(page)
  await file(page).setInputFiles(bytes)
  await expect(dialog(page)).toHaveCount(0)
  await expect(amountField(page)).toHaveValue('1949,75')
  await expect(payee(page)).toHaveValue('Société Müller')
  await expect(payOn(page)).toHaveValue('')
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('Choisissez une date.')).toBeVisible()
  expect(await entered(page, space)).toHaveLength(0)
  await payOn(page).fill(day(10).split('-').reverse().join('.'))
  await button(page, 'Enregistrer').click()
  await expect.poll(async () => (await entered(page, space)).length).toBe(1)
  expect((await entered(page, space))[0]).toMatchObject({
    account_id: courant,
    amount: { amount: '-1949.75' },
    operated_on: day(10),
    state: 'planned',
    payee: 'Société Müller',
    note: 'Facture 1024',
  })
  // Once saved, it is not filled in again.
  await page.reload()
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(amountField(page)).toHaveValue('')
  expect(violations).toEqual([])
})

test('a picture without an amount leaves it empty, and a known payee proposes its category', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const c = await categories(page, space)
  await operation(page, space, courant, '-10', 'CHF', { payee: 'Société Müller', category: c['Santé'] })
  await open(page)
  await file(page).setInputFiles(code(bill('')))
  await expect(payee(page)).toHaveValue('Société Müller')
  await expect(amountField(page)).toHaveValue('')
  await expect(page.getByRole('radio', { name: 'Santé', exact: true })).toBeChecked()
})

test('of several bills in a file, one is chosen', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  const bytes = await pdf(page, [[bill('300', 'Exemple SA', 'Tranche 1')], [bill('310', 'Exemple SA', 'Tranche 2')]])
  await open(page)
  await file(page).setInputFiles(bytes)
  await dialog(page).getByRole('button', { name: /Tranche 2/ }).click()
  await expect(amountField(page)).toHaveValue('310,00')
})

test('a file that gives no bill says why and leaves the entry as it was', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await page.goto('/operations/new')
  await amountField(page).fill('12')
  await button(page, 'Facture QR').click()
  const said = (text: RegExp) => expect(dialog(page).getByRole('alert')).toHaveText(text)
  await file(page).setInputFiles(image(drawnPng(600, 600, [20, 80, 60]), 'png'))
  await said(/^Aucun code QR/)
  await file(page).setInputFiles(code('https://example.org'))
  await said(/pas celui d’une facture suisse/)
  await file(page).setInputFiles(image(Buffer.from('not a picture'), 'png'))
  await said(/^Aucun code QR/)
  const secret = `<${'ab'.repeat(32)}>`
  const locked = `%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\n3 0 obj<</Filter/Standard/V 1/R 2/O${secret}/U${secret}/P -4>>endobj\ntrailer<</Root 1 0 R/Encrypt 3 0 R/ID[<00><00>]>>\n%%EOF`
  await file(page).setInputFiles({ name: 'bill.pdf', mimeType: 'application/pdf', buffer: Buffer.from(locked) })
  await said(/protégé par un mot de passe/)
  await file(page).setInputFiles(code(bill('10').replace('CHF', 'EUR')))
  await said(/^Aucun compte dans la devise/)
  await dialog(page).getByRole('button', { name: 'Annuler' }).click()
  await expect(amountField(page)).toHaveValue('12')
})

test('a phone offers its camera first, a computer a place to drop the file', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await open(page)
  await expect(dialog(page).getByLabel('Prendre une photo')).toHaveAttribute('capture', 'environment')
  await page.setViewportSize({ width: 1280, height: 900 })
  await expect(dialog(page).getByLabel('Prendre une photo')).toHaveCount(0)
  await expect(dialog(page).getByLabel('Déposer la facture ici, ou la choisir')).toBeEnabled()
})

test('a photo is read without network once the reader has been used', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  await books(page, server)
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Courant')
  await open(page)
  await file(page).setInputFiles(code(bill('20')))
  await expect(amountField(page)).toHaveValue('20,00')
  await context.setOffline(true)
  await page.reload()
  await button(page, 'Facture QR').click()
  await file(page).setInputFiles(code(bill('30')))
  await expect(amountField(page)).toHaveValue('30,00')
})

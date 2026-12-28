import type { Page } from '@playwright/test'
import { encodeQR } from 'qr'
import { accessible, account, call, categories, day, drawnPng, operation, spaceId, start, stored } from './app'
import { button, expect, installed, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

type Op = { account_id: string; amount: { amount: string }; operated_on: string; state: string; payee?: string; note?: string; splits: { category_id?: string }[] }

// SIX, version 0200: one field a line.
const bill = (amount: string, creditor = 'Exemple SA') => {
  const lines = Array<string>(31).fill('')
  Object.assign(lines, { 0: 'SPC', 1: '0200', 2: '1', 3: 'CH4431999123000889012', 5: creditor, 18: amount, 19: 'CHF', 27: 'QRR' })
  Object.assign(lines, { 28: '210000000003139471430009017', 29: 'Facture 1024', 30: 'EPD' })
  return lines.join('\n')
}

const entered = async (page: Page, space: string) => (await call<{ operations: Op[] }>(page, 'GET', `/spaces/${space}/operations`)).operations
const amountField = (page: Page) => page.getByLabel('Montant', { exact: true })
const payee = (page: Page) => page.getByLabel('Chez qui ?')
const dialog = (page: Page) => page.getByRole('dialog', { name: 'Facture QR' })
const picture = (page: Page) => dialog(page).getByLabel('Photo ou image de la facture')
const image = (buffer: Buffer, ext = 'gif') => ({ name: `bill.${ext}`, mimeType: `image/${ext}`, buffer })
const code = (text: string) => image(Buffer.from(encodeQR(text, 'gif', { scale: 6 })))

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
  await expect(dialog(page)).toBeVisible()
}

async function paste(page: Page, text: string) {
  await dialog(page).getByLabel('Ou collez le texte du QR').fill(text)
  await dialog(page).getByRole('button', { name: 'Remplir la saisie' }).click()
}

test('a bill without an amount leaves it empty', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const c = await categories(page, space)
  await operation(page, space, courant, '-10', 'CHF', { payee: 'Exemple SA', category: c['Santé'] })
  await open(page)
  await paste(page, bill(''))
  await expect(dialog(page)).toHaveCount(0)
  await expect(payee(page)).toHaveValue('Exemple SA')
  await expect(amountField(page)).toHaveValue('')
  await expect(page.getByRole('radio', { name: 'Dépense' })).toBeChecked()
  // What the known payee proposes is still proposed.
  await expect(page.getByRole('radio', { name: 'Santé', exact: true })).toBeChecked()
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('Saisissez un montant.')).toBeVisible()
  expect(await entered(page, space)).toHaveLength(1)
})

test('a pasted bill fills the entry', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  await open(page)
  await paste(page, 'https://example.org')
  await expect(dialog(page).getByText('Ce code QR n’est pas une facture suisse.')).toBeVisible()
  await paste(page, bill('1949.75').replace('CHF', 'EUR'))
  await expect(dialog(page).getByText('Aucun compte dans la devise de la facture ne peut la payer.')).toBeVisible()
  await paste(page, bill('1949.75'))
  await expect(amountField(page)).toHaveValue('1949,75')
  await expect(payee(page)).toHaveValue('Exemple SA')
  await page.getByText('Plus de détails').click()
  await expect(page.getByLabel('Note')).toHaveValue('Facture 1024')
  expect(page.url()).toMatch(/\/operations\/new$/)
  await page.getByLabel('Date', { exact: true }).fill(day(10).split('-').reverse().join('.'))
  await button(page, 'Enregistrer').click()
  await expect.poll(async () => (await entered(page, space)).length).toBe(1)
  expect((await entered(page, space))[0]).toMatchObject({
    account_id: courant,
    amount: { amount: '-1949.75' },
    operated_on: day(10),
    state: 'planned',
    payee: 'Exemple SA',
    note: 'Facture 1024',
  })
})

test('a picture of a bill fills the entry, also without network', async ({ page, context, server, authenticator: _ }) => {
  const violations: string[] = []
  page.on('console', (message) => message.text().includes('Content Security Policy') && violations.push(message.text()))
  await installed(context)
  await books(page, server)
  // The service worker holds the whole interface, the decoder included.
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Courant')
  await open(page)
  await context.setOffline(true)
  await picture(page).setInputFiles(code(bill('1949.75', 'Société Müller')))
  await expect(payee(page)).toHaveValue('Société Müller')
  await expect(amountField(page)).toHaveValue('1949,75')
  expect(violations).toEqual([])
})

test('a picture larger than the reading size is reduced, then read', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await open(page)
  const large = Buffer.from(encodeQR(bill('1949.75'), 'gif', { scale: 32 }))
  // The width, as the GIF header says it.
  expect(large.readUInt16LE(6)).toBeGreaterThan(1600)
  await picture(page).setInputFiles(image(large))
  await expect(amountField(page)).toHaveValue('1949,75')
})

/** The code as a bill prints it, with the Swiss cross in its middle, `scale` pixels a module. */
async function crossed(page: Page, text: string, scale: number) {
  const url = await page.evaluate(
    ({ modules, scale }) => {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = modules.length * scale
      const context = canvas.getContext('2d')!
      const fill = (x: number, y: number, w: number, h: number, colour: string) => {
        context.fillStyle = colour
        context.fillRect(Math.round(x), Math.round(y), Math.round(x + w) - Math.round(x), Math.round(y + h) - Math.round(y))
      }
      fill(0, 0, canvas.width, canvas.height, 'white')
      modules.forEach((row, y) => row.forEach((dark, x) => dark && fill(x * scale, y * scale, scale, scale, 'black')))
      // The code, without its margin of four modules, is 46 mm wide and the cross 7 mm.
      const mm = ((modules.length - 8) * scale) / 46
      const centred = (w: number, h: number, colour: string) => fill((canvas.width - w * mm) / 2, (canvas.height - h * mm) / 2, w * mm, h * mm, colour)
      centred(7, 7, 'white')
      centred(6.2, 6.2, 'black')
      centred(1.3, 4.2, 'white')
      centred(4.2, 1.3, 'white')
      return canvas.toDataURL()
    },
    { modules: encodeQR(text, 'raw', { ecc: 'medium', border: 4 }), scale },
  )
  return image(Buffer.from(url.split(',')[1], 'base64'), 'png')
}

test('a sharp picture that the decoder misses at its own size is read at a smaller one', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await open(page)
  await picture(page).setInputFiles(await crossed(page, bill('1949.75'), 22))
  await expect(amountField(page)).toHaveValue('1949,75')
})

test('an unreadable picture says so', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  await page.goto('/operations/new')
  await amountField(page).fill('12')
  await button(page, 'Facture QR').click()
  // Under 16 px, a phone zooms the page on focus.
  const font = await dialog(page).getByLabel('Ou collez le texte du QR').evaluate((e) => parseFloat(getComputedStyle(e).fontSize))
  expect(font).toBeGreaterThanOrEqual(16)
  const unreadable = dialog(page).getByText('Aucun code QR n’a été lu sur cette image.')
  await picture(page).setInputFiles(image(drawnPng(600, 600, [20, 80, 60]), 'png'))
  await expect(unreadable).toBeVisible()
  await picture(page).setInputFiles(image(Buffer.from('not a picture'), 'png'))
  await expect(unreadable).toBeVisible()
  await accessible(page, 'bill dialog')
  await dialog(page).getByRole('button', { name: 'Annuler' }).click()
  await expect(amountField(page)).toHaveValue('12')
})

test('an existing operation has no bill to read', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  const { id } = await operation(page, space, courant, '-10', 'CHF')
  await page.goto(`/operations/${id}/edit`)
  await expect(title(page, 'Modifier l’opération')).toBeVisible()
  await expect(button(page, 'Facture QR')).toHaveCount(0)
})

/** The screen of the entry again, with nothing of the bill that was saved; its way back still leads home. */
async function forgotten(page: Page) {
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(amountField(page)).toHaveValue('')
  await expect(payee(page)).toHaveValue('')
  await button(page, 'Annuler').click()
  await expect(page).toHaveURL(/\/$/)
}

test('a saved bill is not filled in again by a reload', async ({ page, server, authenticator: _ }) => {
  const { space } = await books(page, server)
  await open(page)
  await paste(page, bill('1949.75'))
  await expect(amountField(page)).toHaveValue('1949,75')
  await button(page, 'Enregistrer').click()
  await expect(page.getByRole('heading', { name: /Un logo pour/ })).toBeVisible()
  await page.reload()
  await forgotten(page)
  expect(await entered(page, space)).toHaveLength(1)
})

test('a saved bill is not filled in again on the way back', async ({ page, server, authenticator: _ }) => {
  const { space, courant } = await books(page, server)
  await operation(page, space, courant, '-10', 'CHF', { payee: 'Exemple SA' })
  await open(page)
  await paste(page, bill('1949.75'))
  await expect(amountField(page)).toHaveValue('1949,75')
  await button(page, 'Enregistrer').click()
  await expect(title(page, 'Nouvelle opération')).toHaveCount(0)
  await page.goBack()
  await forgotten(page)
})

test('a bill kept without network is not filled in again on the way back', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  await books(page, server)
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await expect.poll(async () => JSON.stringify(await stored(page, 'copy'))).toContain('Courant')
  await open(page)
  await context.setOffline(true)
  await paste(page, bill('1949.75'))
  await expect(amountField(page)).toHaveValue('1949,75')
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('Gardé sur cet appareil.')).toBeVisible()
  await page.goBack()
  await forgotten(page)
})

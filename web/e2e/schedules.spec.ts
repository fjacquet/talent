// Repeating operations: from the entry and from an operation, the calendar, the home, the minimum.
import { accessible, account, call, categories, day, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS

test('a rent that comes back, and a floor under the account', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '2000')).id
  const c = await categories(page, space)
  await account(page, space, 'Épargne', 'CHF', '0', 'savings')
  const shot = async (name: string) => {
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true })
  }

  // From the entry form.
  await page.goto('/operations/new')
  await page.locator('#amount').fill('1850')
  await page.getByLabel('Chez qui ?').fill('Régie du Lac')
  await page.getByLabel('Répéter').selectOption('month')
  await shot('entry')
  const repeated = page.waitForResponse((r) => r.url().endsWith('/schedules') && r.request().method() === 'POST')
  await button(page, 'Enregistrer').click()
  expect((await repeated).status()).toBe(201)

  await page.goto('/schedules')
  await expect(title(page, 'Échéances')).toBeVisible()
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText('Tous les mois')

  // From an operation there is, made late by hand.
  const amount = { amount: '-65.00', currency: 'CHF' }
  const late = await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount,
    payee: 'Abonnement',
    splits: [{ category_id: c['Loisirs'] ?? null, amount }],
    every: 1,
    unit: 'month',
    start: day(-3),
    remind_days: 14,
  })
  expect(late.id).toBeTruthy()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'En retard' })).toBeVisible()
  await shot('schedules')
  await accessible(page, 'schedules')

  // Paid at another amount.
  await page.locator('section[aria-labelledby="late"] a').first().click()
  await button(page, 'Confirmer un autre montant').click()
  await page.getByLabel('Montant payé').fill('68,50')
  await accessible(page, 'confirm an amount')
  await page.getByRole('dialog').getByRole('button', { name: 'Confirmer', exact: true }).click()
  await expect(page.getByText(/68,50/).first()).toBeVisible()
  await shot('occurrence')
  await accessible(page, 'occurrence')

  // The series, changed and then taken up again as it was.
  await page.goto('/schedules')
  await page.getByRole('list', { name: 'Ce qui se répète' }).getByRole('button', { name: 'Régie du Lac' }).click()
  await page.getByRole('dialog').getByLabel('Montant').fill('1900')
  await shot('series')
  await accessible(page, 'series')
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText(/1.900,00/)

  // « Répéter… » on an operation of its own.
  const once = await call(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount: { amount: '-12.00', currency: 'CHF' },
    operated_on: day(),
    payee: 'Journal',
  })
  await page.goto(`/operations/${once.id}`)
  await button(page, 'Répéter…').click()
  await accessible(page, 'repeat')
  await page.getByRole('dialog').getByRole('button', { name: 'Répéter', exact: true }).click()
  await expect(page.getByText(/Échéance du/)).toBeVisible()

  await page.goto(`/accounts/${courant}/edit`)
  await page.getByLabel(/Solde minimal/).fill('5000')
  const set = page.waitForResponse((r) => r.url().endsWith('/minimum'))
  await button(page, 'Enregistrer le minimum').click()
  expect((await set).status()).toBe(204)
  await page.goto('/')
  await expect(page.getByText('Sous le minimum')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Échéances' })).toBeVisible()
  await shot('home')
  await accessible(page, 'home with what is due')
})

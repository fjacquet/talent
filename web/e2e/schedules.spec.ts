// Repeating operations: from the entry and from an operation, the calendar, the home, the minimum.
import { accessible, account, call, categories, day, operation, spaceId, start } from './app'
import { button, expect, installed, test, title } from './fixtures'
import type { Locator } from '@playwright/test'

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
    // The checks of accessibility leave the window wide.
    await page.setViewportSize({ width: 390, height: name === 'schedules' ? 1100 : 844 })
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
  // The head says what comes next.
  await expect(page.locator('.hero')).toContainText(/Prochaine échéance.*Régie du Lac/s)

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
  // What repeats comes before the far months, which are folded away and say nothing twice.
  const far = page.locator('details').filter({ has: page.locator('summary', { hasText: 'Plus tard' }) })
  await expect(far).not.toHaveAttribute('open')
  await expect(page.getByText('Prévu plus tard')).toHaveCount(0)
  const top = async (locator: Locator) => (await locator.boundingBox())!.y
  expect(await top(page.getByRole('heading', { name: 'Ce qui se répète' }))).toBeLessThan(await top(far))
  // A name starts where the line under it does.
  const [name, under] = await page
    .getByRole('list', { name: 'Ce qui se répète' })
    .getByRole('listitem')
    .first()
    .evaluate((li) =>
      [li.querySelector('button')!, li.querySelector('small')!].map((element) => {
        const range = document.createRange()
        range.selectNodeContents(element)
        return range.getBoundingClientRect().x
      }),
    )
  expect(name).toBeCloseTo(under, 0)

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

  // An occurrence changed on its own says so, though its day stayed.
  const planned = async (payee: string) =>
    (await call<{ operations: { id: string; version: number; payee: string }[] }>(page, 'GET', `/spaces/${space}/operations?state=planned`)).operations.find(
      (o) => o.payee === payee,
    )!
  const changed = await planned('Abonnement')
  await call(page, 'PATCH', `/spaces/${space}/operations/${changed.id}`, { version: changed.version, note: 'plus cher' })
  await page.goto(`/operations/${changed.id}`)
  await expect(page.getByText(/modifiée à part/)).toBeVisible()
  // Its series gone from elsewhere: said, not silent.
  const series = (await call<{ schedules: { id: string; version: number; payee?: string }[] }>(page, 'GET', `/spaces/${space}/schedules`)).schedules.find(
    (x) => x.payee === 'Abonnement',
  )!
  await call(page, 'DELETE', `/spaces/${space}/schedules/${series.id}`, { version: series.version, from: day(-40) })
  await button(page, 'Supprimer celle-ci et les suivantes').click()
  await expect(page.getByRole('alert')).toBeVisible()

  // A series that has ended is no longer among what repeats.
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount,
    payee: 'Terminée',
    every: 1,
    unit: 'month',
    start: day(-3),
    count: 1,
  })
  await page.goto('/schedules')
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText('Régie du Lac')
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).not.toContainText('Terminée')

  await page.goto(`/accounts/${courant}/edit`)
  await page.getByLabel(/Solde minimal/).fill('5000')
  const set = page.waitForResponse((r) => r.url().endsWith('/minimum'))
  await button(page, 'Enregistrer le minimum').click()
  expect((await set).status()).toBe(204)
  await page.goto('/')
  await expect(page.getByText('Sous le minimum')).toBeVisible()
  // Wide as the checks left it: what is planned in the next days.
  await expect(page.getByRole('heading', { name: 'À venir', exact: true })).toBeVisible()
  await shot('home')
  await accessible(page, 'home with what is due')
})

test('nothing to come is said, and the screen stands without network', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  // Nothing to show takes no room: the way there on one line, under the last operations of a computer.
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/')
  const main = page.getByRole('main')
  await expect(main.getByRole('link', { name: 'Échéances' })).toBeVisible()
  await expect(main.getByRole('heading', { name: 'Échéances' })).toHaveCount(0)
  const box = async (name: string) => (await main.getByRole('link', { name, exact: true }).boundingBox())!
  const schedules = await box('Échéances')
  expect(schedules.y).toBeGreaterThan((await main.getByRole('heading', { name: 'Dernières opérations' }).boundingBox())!.y)
  if (shots) await page.screenshot({ path: `${shots}/home-nothing.png`, fullPage: true })

  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount: { amount: '-30.00', currency: 'CHF' },
    payee: 'Forfait du Pont',
    every: 1,
    unit: 'month',
    start: day(3),
  })
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  // The copy that the device keeps holds the planned operation.
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          new Promise<string>((resolve) => {
            const open = indexedDB.open('talent', 1)
            open.onsuccess = () => {
              const all = open.result.transaction('copy').objectStore('copy').getAll()
              all.onsuccess = () => {
                open.result.close()
                resolve(JSON.stringify(all.result))
              }
            }
          }),
      ),
    )
    .toContain('Forfait du Pont')
  await context.setOffline(true)
  await page.goto('/schedules')
  await expect(title(page, 'Échéances')).toBeVisible()
  await expect(page.getByRole('link', { name: /Forfait du Pont/ }).first()).toBeVisible()
  await expect(page.getByText('Cela demande le réseau.').first()).toBeVisible()
  if (shots) await page.screenshot({ path: `${shots}/offline.png`, fullPage: true })
  await accessible(page, 'schedules without network')
})

test('a change of the amount of a series keeps the budget marks of its line', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const amount = { amount: '-30.00', currency: 'CHF' }
  const source = await call(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id: courant,
    amount,
    operated_on: day(),
    payee: 'Cotisation',
    splits: [{ amount, excluded: true, budget_shift: -1 }],
  })
  await call(page, 'POST', `/spaces/${space}/schedules`, { id: crypto.randomUUID(), from_operation: source.id, every: 1, unit: 'month' })

  await page.goto('/schedules')
  await page.getByRole('list', { name: 'Ce qui se répète' }).getByRole('button', { name: 'Cotisation' }).click()
  await page.getByRole('dialog').getByLabel('Montant').fill('40')
  await page.getByRole('dialog').getByRole('button', { name: 'Enregistrer' }).click()
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText('40,00')

  const { operations } = await call<{ operations: { splits: object[] }[] }>(page, 'GET', `/spaces/${space}/operations?state=planned`)
  expect(operations.length).toBeGreaterThan(0)
  for (const o of operations) {
    expect(o.splits).toEqual([expect.objectContaining({ amount: { amount: '-40.00', currency: 'CHF' }, excluded: true, budget_shift: -1 })])
  }
})

test('an entry that waits on the device says that it will not repeat', async ({ page, context, server, authenticator: _ }) => {
  await installed(context)
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await page.goto('/operations/new')
  await page.locator('#amount').fill('12')
  await page.getByLabel('Répéter').selectOption('month')
  await context.setOffline(true)
  await button(page, 'Enregistrer').click()
  await expect(page.getByText(/Gardé sur cet appareil.*ne se répétera pas/)).toBeVisible()
})

test('a payment that comes back is proposed as a schedule', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '2000')).id
  for (const [offset, amount] of [[-65, '-12.90'], [-35, '-12.90'], [-5, '-14.90']] as const) {
    await operation(page, space, courant, amount, 'CHF', { payee: 'Flux Exemple', date: day(offset) })
  }

  await page.goto('/schedules')
  await page.getByRole('link', { name: 'Paiements réguliers (1)' }).click()
  const found = page.getByRole('list', { name: 'Paiements réguliers' })
  await expect(found).toContainText('Flux Exemple')
  await expect(found).toContainText('avant 12,90')
  await expect(page.getByRole('main')).toContainText(/échéances comprises : 178,80/)
  await accessible(page, 'regular payments')

  // Set aside, then taken back from the message.
  await button(page, 'Ne plus proposer : Flux Exemple').click()
  await expect(found).toHaveCount(0)
  await button(page, 'Défaire').click()
  await expect(found).toContainText('Flux Exemple')

  await button(page, 'Répéter : Flux Exemple').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Période')).toHaveValue('month')
  await dialog.getByRole('button', { name: 'Répéter', exact: true }).click()
  await expect(found).toHaveCount(0)
  await expect(page.getByText('Aucun paiement régulier à proposer.')).toBeVisible()
  await page.goto('/schedules')
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText('Flux Exemple')
})

test('a new schedule from its page, a transfer too, and the head names the nearest one', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '2000')
  const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
  await page.goto('/schedules')
  await button(page, 'Autres actions').click()
  await page.getByRole('link', { name: 'Nouvelle échéance' }).click()
  await expect(page.getByLabel('Répéter')).toHaveValue('month')
  await page.getByRole('radio', { name: 'Virement' }).check({ force: true })
  await expect(page.getByLabel('Répéter')).toHaveValue('month')
  await page.getByLabel('Vers').selectOption(epargne)
  await page.getByLabel('Montant envoyé').fill('100')
  await button(page, 'Enregistrer le virement').click()
  await expect(title(page, 'Échéances')).toBeVisible()
  await expect(page.getByRole('list', { name: 'Ce qui se répète' })).toContainText('Tous les mois')
  await expect(page.locator('.hero')).toContainText('Virement')
})

test('a day that is only computed comes before one planned by hand further away', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '2000')).id
  const amount = { amount: '-65.00', currency: 'CHF' }
  // Written 45 days ahead at most: this one is not yet.
  await call(page, 'POST', `/spaces/${space}/schedules`, {
    id: crypto.randomUUID(), account_id: courant, amount, payee: 'Facture annuelle', splits: [{ category_id: null, amount }],
    every: 1, unit: 'year', start: day(60), remind_days: 14,
  })
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Prévue à la main', date: day(150) })
  await page.goto('/schedules')
  await expect(page.locator('.hero')).toContainText('Facture annuelle')
})

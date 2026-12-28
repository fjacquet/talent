// Checking an account on a computer: the bank at the left, Talent at the right, by keyboard from the
// first line to link to the validated statement.
import { accessible, call, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'
import { camt, iban } from './bank-files'
import type { Page } from '@playwright/test'

test.use({ locale: 'fr-CH', viewport: { width: 1280, height: 844 } })

const shots = process.env.TALENT_SHOTS

/** An account whose bank file is imported, with the lines taken off again from what was made of them. */
async function books(page: Page, entries: [number, string, string][]) {
  const space = await spaceId(page)
  await page.goto('/import')
  await page.getByLabel('Choisir un ou plusieurs fichiers').setInputFiles(camt('releve.xml', iban, entries, '1000.00'))
  await expect(title(page, 'Nouveau compte')).toBeVisible()
  await page.getByLabel('Nom').fill('Courant')
  await button(page, 'Créer et continuer').click()
  await page.locator('.commit button').click()
  await expect(title(page, 'Importé')).toBeVisible()
  const { accounts } = await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  return { space, id: accounts[0].id }
}

test('a whole session by keyboard ends with no gap and a validated statement', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const { space, id } = await books(page, [
    [9, '-10.00', 'Kiosque'],
    [6, '-48.20', 'Boulangerie Dubois'],
    [4, '-7.00', 'Cafe Exemple'],
  ])
  // Two lines wait again, each with an operation of its amount; a third operation is not at the bank yet.
  const { operations } = await call<{ operations: { id: string; version: number; amount: { amount: string } }[] }>(page, 'GET', `/spaces/${space}/operations?account=${id}`)
  for (const o of operations.filter((o) => o.amount.amount !== '-10.00')) {
    await call(page, 'POST', `/spaces/${space}/operations/${o.id}/detach`, { version: o.version })
  }
  await operation(page, space, id, '-5.00', 'CHF', { payee: 'Marché', date: day(-2) })
  const view = await call<{ id: string }>(page, 'POST', `/spaces/${space}/accounts/${id}/statements`, {
    to_on: day(),
    closing: { amount: '934.80', currency: 'CHF' },
  })
  await page.goto(`/accounts/${id}/statements/${view.id}`)

  const gap = page.locator('.statement-gap')
  const bank = page.getByRole('region', { name: 'La banque' })
  const talent = page.getByRole('region', { name: 'Talent' })
  await expect(bank.getByRole('status')).toHaveText('2 lignes à relier')
  await expect(bank.locator('li')).toHaveCount(3)
  await expect(button(page, 'Valider le relevé')).toBeDisabled()
  // Both sides begin above the fold of a laptop.
  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(bank.locator('li').nth(2)).toBeInViewport({ ratio: 1 })
  await expect(talent.getByRole('checkbox').nth(2)).toBeInViewport({ ratio: 1 })

  // The first line to link is the latest; pointing at it shows the likely operation, first at the right.
  const cafe = bank.getByRole('button', { name: /Cafe/ })
  await expect(bank.locator('li button').first()).toContainText('Cafe')
  await cafe.focus()
  const link = talent.getByRole('button', { name: /^Relier : Cafe/ })
  await expect(link).toBeVisible()
  await expect(talent.locator('li.pointed')).toContainText('Cafe')
  await page.keyboard.press('ArrowRight')
  await expect(link).toBeFocused()
  await page.keyboard.press('ArrowLeft')
  await expect(cafe).toBeFocused()
  // Enter on the line links the one likely operation, and goes on to the next line to link.
  await page.keyboard.press('Enter')
  await expect(bank.getByRole('status')).toHaveText('1 ligne à relier')
  const bread = bank.getByRole('button', { name: /Dubois/ })
  await expect(bread).toBeFocused()
  if (shots) {
    await expect(talent.getByRole('button', { name: /^Relier : Boulangerie/ })).toBeVisible()
    await page.getByRole('button', { name: 'Fermer' }).click()
    await bread.focus()
    await page.evaluate(() => {
      scrollTo(0, 0)
      document.querySelectorAll('.bench ul, .bench-scroll').forEach((e) => (e.scrollTop = 0))
    })
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme })
      await page.screenshot({ path: `${shots}/side-by-side-${colorScheme}.png` })
    }
  }
  await accessible(page, 'in the middle')
  await page.setViewportSize({ width: 1280, height: 844 })

  // Enter on an operation that is not proposed for the line links nothing: the page of the line, both chosen.
  await bread.focus()
  await expect(talent.getByRole('button', { name: /^Relier : Boulangerie/ })).toBeVisible()
  await talent.getByRole('checkbox', { name: /Marché/ }).focus()
  await page.keyboard.press('Enter')
  await expect(title(page, 'Relier la ligne')).toBeVisible()
  await expect(page.getByRole('checkbox', { name: /Marché/ })).toBeChecked()
  await expect(page.getByRole('checkbox', { name: /Dubois/ })).not.toBeChecked()
  await page.goBack()
  await expect(bank.getByRole('status')).toHaveText('1 ligne à relier')

  // From the right side, on the operation itself.
  await bread.focus()
  await expect(talent.getByRole('button', { name: /^Relier : Boulangerie/ })).toBeVisible()
  await page.keyboard.press('ArrowRight')
  const box = talent.getByRole('checkbox', { name: /Dubois/ })
  await box.focus()
  await page.keyboard.press('Enter')
  await expect(bank.getByRole('status')).toHaveText('Tout est relié.')
  await expect(box).toBeChecked()

  // The operation the bank does not have: up and down reach it, Space marks it and unmarks it.
  await expect(gap).toContainText('Aucun écart')
  const market = talent.getByRole('checkbox', { name: /Marché/ })
  await talent.getByRole('checkbox').first().focus()
  await page.keyboard.press('ArrowDown')
  await expect(talent.getByRole('checkbox').nth(1)).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect(talent.getByRole('checkbox').first()).toBeFocused()
  await market.focus()
  await page.keyboard.press('Space')
  await expect(gap).toContainText('+5,00')
  await expect(market).toBeFocused()
  await page.keyboard.press('Space')
  await expect(market).not.toBeChecked()
  await expect(gap).toContainText('Aucun écart')

  // Pointing at an operation shows its line.
  await box.hover()
  await expect(bank.locator('li.pointed')).toContainText('Dubois')

  // Who only reads sees both sides and changes nothing.
  const noe = await member(page, server, browser)
  const reader = noe.page
  await share(page, space, id, noe.id, 'read')
  await reader.setViewportSize({ width: 1280, height: 844 })
  await reader.goto(`/accounts/${id}/statements/${view.id}`)
  await expect(reader.getByRole('region', { name: 'La banque' }).locator('li')).toHaveCount(3)
  await reader.getByRole('region', { name: 'La banque' }).getByRole('button', { name: /Dubois/ }).click()
  await expect(reader.locator('.bench li.pointed').filter({ has: reader.getByRole('link') })).toContainText('Dubois')
  await expect(reader.getByRole('checkbox')).toHaveCount(0)
  await expect(reader.locator('.bench').getByRole('button', { name: /Relier|Créer|Valider|Abandonner/ })).toHaveCount(0)
  await accessible(reader, 'reader')

  await button(page, 'Valider le relevé').focus()
  await page.keyboard.press('Enter')
  await expect(title(page, /^Relevé validé/)).toBeVisible()
  await expect(talent.getByRole('checkbox')).toHaveCount(0)
  await accessible(page, 'validated')
})

test.describe('while a link is read again', () => {
  // The answers are held by the test: the service worker must not answer in its place.
  test.use({ serviceWorkers: 'block' })

  test('focus put elsewhere during a link stays there', async ({ page, server, authenticator: _ }) => {
    test.slow()
    await start(page, server)
    const { space, id } = await books(page, [
      [9, '-10.00', 'Kiosque'],
      [6, '-48.20', 'Boulangerie Dubois'],
      [4, '-7.00', 'Cafe Exemple'],
    ])
    const { operations } = await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations?account=${id}`)
    for (const o of operations) await call(page, 'POST', `/spaces/${space}/operations/${o.id}/detach`, { version: o.version })
    const view = await call<{ id: string }>(page, 'POST', `/spaces/${space}/accounts/${id}/statements`, {
      to_on: day(),
      closing: { amount: '934.80', currency: 'CHF' },
    })
    await page.goto(`/accounts/${id}/statements/${view.id}`)
    const bank = page.getByRole('region', { name: 'La banque' })
    const talent = page.getByRole('region', { name: 'Talent' })
    const box = talent.getByRole('checkbox', { name: /Kiosque/ })
    const likely = (name: string) => talent.getByRole('button', { name: new RegExp(`^Relier : ${name}`) })

    // Once a link is sent, what is read again is held back until the test lets it go.
    let gate: Promise<unknown> | undefined
    let release = () => {}
    await page.route('**/api/**', async (route) => {
      if (route.request().method() === 'GET') await gate
      else if (route.request().url().endsWith('/link')) gate = new Promise<void>((done) => (release = done))
      await route.continue()
    })
    /** Links by `press`, goes to a box on the right before the answer is shown, and is left there. */
    async function goesElsewhere(press: () => Promise<void>) {
      const sent = page.waitForResponse((r) => r.url().endsWith('/link'))
      await press()
      await sent
      await box.focus()
      release()
      await expect(page.getByText('Ligne reliée.')).toBeVisible()
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
      await expect(box).toBeFocused()
      await page.getByRole('button', { name: 'Fermer' }).click()
    }

    // Who stays goes on to the next line, even from the button that leaves the screen with its card.
    await bank.getByRole('button', { name: /Cafe/ }).focus()
    await likely('Cafe').focus()
    const sent = page.waitForResponse((r) => r.url().endsWith('/link'))
    await page.keyboard.press('Enter')
    await sent
    release()
    await expect(bank.getByRole('button', { name: /Dubois/ })).toBeFocused()
    await page.getByRole('button', { name: 'Fermer' }).click()

    // From that button, gone elsewhere.
    await likely('Boulangerie').focus()
    await goesElsewhere(() => page.keyboard.press('Enter'))
    await expect(bank.getByRole('status')).toHaveText('1 ligne à relier')

    // Enter on the line, which stays on screen.
    await bank.getByRole('button', { name: /Kiosque/ }).focus()
    await expect(likely('Kiosque')).toBeVisible()
    await goesElsewhere(() => page.keyboard.press('Enter'))
    await expect(bank.getByRole('status')).toHaveText('Tout est relié.')
  })
})

test('a thousand lines stay quick to scroll', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const { space, id } = await books(page, Array.from({ length: 1000 }, (_, i) => [1 + (i % 300), `-${i + 1}.00`, `Ligne ${i}`]))
  const view = await call<{ id: string }>(page, 'POST', `/spaces/${space}/accounts/${id}/statements`, {
    to_on: day(),
    closing: { amount: '0.00', currency: 'CHF' },
  })
  await page.goto(`/accounts/${id}/statements/${view.id}`)
  const rows = page.getByRole('region', { name: 'La banque' }).locator('li')
  await expect(rows).toHaveCount(1000)
  // Each step of the scroll, and the pointing that goes with it, within a few frames.
  const worst = await page.evaluate(async () => {
    const list = document.querySelector('.bench > section > ul')!
    let worst = 0
    for (let i = 1; i <= 40; i++) {
      const start = performance.now()
      list.scrollTop = (i * list.scrollHeight) / 40
      list.children[i * 24].dispatchEvent(new PointerEvent('pointerover', { bubbles: true }))
      await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))
      worst = Math.max(worst, performance.now() - start)
    }
    return worst
  })
  console.log(`worst step over 1000 lines: ${Math.round(worst)} ms`)
  expect(worst).toBeLessThan(250)
})

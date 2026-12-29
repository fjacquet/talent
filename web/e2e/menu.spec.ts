// The menu: five entries on a phone, simple or advanced; from 900 px the areas over their screens.
import AxeBuilder from '@axe-core/playwright'
import type { Page } from '@playwright/test'
import { accessible, account, call, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

const phone = { width: 390, height: 844 }
const computer = { width: 1280, height: 844 }
const nav = (page: Page) => page.getByRole('navigation', { name: 'Principale' })
// « À faire » says its number after its name.
const named = (name: string) => new RegExp(`^${name}(, |$)`)
const column = ['Nouvelle opération', 'À faire', 'Accueil', 'Au quotidien', 'Banque', 'Budget', 'Placements', 'Bilans', 'Comptes', 'Réglages']

async function books(page: Page) {
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
}

/** The title of a screen under the name it has in the menus, where the two differ. */
const titles: Record<string, string> = {
  Opérations: 'Toutes les opérations', Objectifs: 'Budgets',
}

test('the phone changes mode, and every screen is three touches away at most', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize(phone)
  await start(page, server)
  await books(page)
  await page.goto('/')
  const entries = nav(page).locator('a, button')
  await expect(entries).toHaveText(['Accueil', 'Vérifier', '', 'Simuler', 'Avancé'])

  // What one does on a phone: one touch.
  for (const [name, screen] of [['Vérifier', 'Vérifier'], ['Simuler', 'Prévision'], ['Nouvelle opération', 'Nouvelle opération']]) {
    await page.goto('/')
    await nav(page).getByRole('link', { name }).click()
    await expect(page.getByRole('heading', { level: 1, name: screen })).toBeVisible()
  }

  // Everything else: advanced, then the screen under its area.
  await page.goto('/')
  await nav(page).getByRole('button', { name: /^Avancé/ }).click()
  await expect(title(page, 'Espaces')).toBeVisible()
  await expect(entries).toHaveText(['Accueil', 'Espaces', '', 'Comptes', 'Simple'])
  await accessible(page, 'areas')
  await page.setViewportSize(phone)
  const screens = await page.locator('main .link-row').allInnerTexts()
  expect(screens.length).toBeGreaterThan(20)
  for (const name of screens) {
    await page.goto('/areas')
    await page.getByRole('main').getByRole('link', { name, exact: true }).click()
    await expect(page.getByRole('heading', { level: 1, name: titles[name] ?? name })).toBeVisible()
    await expect(nav(page).locator('[aria-current="page"]')).toHaveText('Espaces')
  }

  // Kept on the device, until one goes back.
  await page.reload()
  await nav(page).getByRole('button', { name: /^Simple/ }).click()
  await expect(entries).toHaveText(['Accueil', 'Vérifier', '', 'Simuler', 'Avancé'])
  await expect(page).toHaveURL(/\/$/)

  // A link to a screen of the advanced menu opens it all the same.
  await page.goto('/reports#net-worth')
  await expect(title(page, 'Patrimoine net')).toBeVisible()
  await expect(entries.first()).toHaveText('Accueil')

  // The wheel, at the top right of the screens of the menu only.
  for (const path of ['/', '/check', '/accounts', '/areas']) {
    await page.goto(path)
    const wheel = page.getByRole('link', { name: 'Réglages', exact: true }).first()
    const box = (await wheel.boundingBox())!
    expect([path, box.width >= 44 && box.height >= 44, box.x + box.width > 340, box.y < 40]).toEqual([path, true, true, true])
  }
})

test('a computer has the areas in a column that stays, each over its screens', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize(computer)
  await start(page, server)
  await books(page)
  await page.goto('/')
  await expect(page.getByRole('navigation')).toHaveCount(1)
  await expect(nav(page).getByRole('link')).toHaveText([column[0], /^À faire/, ...column.slice(2, -1), /^Courant/, 'Réglages'])

  // Once the figures are there: the title of the page then takes the focus.
  await page.waitForLoadState('networkidle')
  await nav(page).getByRole('link', { name: 'Accueil' }).focus()
  await page.keyboard.press('Tab')
  await expect(nav(page).getByRole('link', { name: 'Au quotidien' })).toBeFocused()
  await page.keyboard.press('Tab')
  const fold = nav(page).getByRole('button', { name: 'Au quotidien : les écrans' })
  await expect(fold).toBeFocused()
  await page.keyboard.press('Enter')
  await page.keyboard.press('Tab')
  await expect(nav(page).getByRole('link', { name: 'Opérations' })).toBeFocused()

  // Each area leads to its page, and opens; the screen shown is the one marked.
  const current = nav(page).locator('[aria-current="page"]')
  for (const name of column.slice(1)) {
    await page.goto('/')
    await nav(page).getByRole('link', { name: named(name) }).click()
    await expect(current).toHaveText(name)
  }
  await page.goto('/reports/leeway')
  await expect(current).toHaveText('Prévision')
  await nav(page).getByRole('button', { name: 'Budget : les écrans' }).click()
  await expect(current).toHaveText('Budget')

  // Objectifs shows the goals of the page of budgets, from there too.
  await page.setViewportSize({ width: 1280, height: 260 })
  await page.goto('/budgets')
  await nav(page).getByRole('link', { name: 'Objectifs' }).click()
  await expect(current).toHaveText('Objectifs')
  await expect(page.getByRole('heading', { name: 'Objectifs d’épargne' })).toBeInViewport()

  // Low, the column scrolls by itself and stays while the page scrolls.
  const bar = page.locator('.sidebar')
  expect(await bar.evaluate((e) => e.scrollHeight > e.clientHeight)).toBe(true)
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  expect((await bar.boundingBox())!.y).toBe(0)

  for (const width of [900, 1280]) {
    for (const path of ['/', '/areas/bank', '/budgets', '/operations', '/accounts']) {
      await page.setViewportSize({ width, height: 844 })
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1 })).toBeAttached()
      expect((await new AxeBuilder({ page }).exclude('[data-live-announcer]').analyze()).violations).toEqual([])
      expect([path, width, await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)]).toEqual([path, width, true])
    }
  }

  // Forced colours keep the current screen marked.
  await page.emulateMedia({ forcedColors: 'active' })
  await page.goto('/accounts')
  await expect(current).toHaveCSS('outline-style', 'solid')
  await expect(nav(page).getByRole('link', { name: 'Accueil' })).toHaveCSS('outline-style', 'none')
  await page.emulateMedia({ forcedColors: 'none' })

  // A report is printed without it.
  await page.goto('/reports')
  await expect(title(page, 'Dépenses et revenus')).toBeVisible()
  await expect(page.locator('.print-head')).toBeAttached()
  await page.emulateMedia({ media: 'print' })
  await expect(bar).toBeHidden()
})

test('at the top, each area opens on its screens', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize(computer)
  await start(page, server)
  await books(page)
  await page.evaluate(() => localStorage.setItem('talent.menu', 'top'))
  await page.goto('/')
  await nav(page).getByRole('button', { name: 'Budget : les écrans' }).press('ArrowDown')
  await expect(nav(page).getByRole('link', { name: 'Budgets', exact: true })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(title(page, 'Projets')).toBeVisible()
  await expect(nav(page).locator('.entry-fold > [aria-current="page"]')).toHaveText('Budget')
  await expect(nav(page).getByRole('link', { name: 'Budgets', exact: true })).toBeHidden()
  await accessible(page, 'areas at the top')
})

test('the column has a shortcut to each account that is neither hidden nor closed', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize(computer)
  await start(page, server)
  const space = await spaceId(page)
  const long = 'Compte épargne pour les vacances de toute la famille'
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const savings = (await account(page, space, long, 'CHF', '10000', 'savings')).id
  const masked = (await account(page, space, 'Masqué', 'CHF', '5')).id
  const closed = (await account(page, space, 'Clos', 'CHF', '0')).id
  const view = (account_id: string, group: string, position: number, hidden = false) => ({ account_id, group, position, hidden, in_total: true })
  await call(page, 'PUT', `/spaces/${space}/accounts/view`, {
    accounts: [view(courant, 'Quotidien', 0), view(savings, 'Épargne', 1), view(masked, 'Quotidien', 2, true), view(closed, 'Quotidien', 3)],
  })
  await call(page, 'POST', `/spaces/${space}/accounts/${closed}/close`, {})
  await page.goto('/settings')
  // In the order and the groups of the page of accounts.
  const shortcuts = nav(page).locator('.shortcuts a[href^="/accounts/"]')
  await expect(shortcuts).toHaveText([/^Courant.*1.000,00.CHF$/, new RegExp(`^${long}.*10.000,00.CHF$`)])
  await expect(nav(page).getByRole('list', { name: 'Quotidien' }).getByRole('link')).toHaveCount(1)
  await expect(nav(page).getByRole('list', { name: 'Épargne' }).getByRole('link')).toHaveCount(1)

  await shortcuts.first().click()
  await expect(page).toHaveURL(new RegExp(`/accounts/${courant}$`))
  await expect(title(page, 'Courant')).toBeVisible()
  await expect(nav(page).locator('[aria-current="page"]')).toHaveText(/^Courant/)

  // Folded, and still so after a reload.
  const fold = nav(page).getByRole('button', { name: 'Raccourcis des comptes' })
  await fold.click()
  await expect(shortcuts).toHaveCount(0)
  await expect(nav(page).locator('[aria-current="page"]')).toHaveText('Comptes')
  await page.reload()
  await expect(fold).toHaveAttribute('aria-expanded', 'false')
  await fold.click()
  await expect(shortcuts).toHaveCount(2)
  await accessible(page, 'column with shortcuts')
  await page.setViewportSize(computer)
  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/menu-shortcuts-1280.png` })

  await page.setViewportSize(phone)
  await expect(nav(page).locator('a, button')).toHaveCount(5)
})

test('a computer gives the width to the page, and the column shows all of itself', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  for (const name of ['Un', 'Deux', 'Trois', 'Quatre', 'Cinq']) await account(page, space, name, 'CHF', '1000')
  for (const width of [1024, 1280, 1920]) {
    await page.setViewportSize({ width, height: 800 })
    for (const path of ['/', '/operations', '/schedules', '/import', '/budgets', '/accounts', '/reports', '/settings']) {
      await page.goto(path)
      await expect(page.locator('.sidebar .shortcuts a[href^="/accounts/"]')).toHaveCount(5)
      // One gutter beside the column, and as much at the right edge.
      const column = (await page.locator('.sidebar').boundingBox())!
      const head = (await page.locator('.hero').boundingBox())!
      const left = head.x - column.width
      const right = width - head.x - head.width
      expect([path, width, left >= 24 && left <= 32.5, right >= 24 && right <= 48]).toEqual([path, width, true, true])
      // With an area open as well, it may scroll.
      if (['/', '/accounts'].includes(path)) expect(await page.locator('.sidebar').evaluate((e) => e.scrollHeight - e.clientHeight), `column at ${width}`).toBe(0)
    }
  }
})

test('the pictures', async ({ page, server, authenticator: _ }) => {
  test.skip(!process.env.TALENT_SHOTS, 'only on demand')
  await start(page, server)
  await books(page)
  await account(page, await spaceId(page), 'Livret', 'CHF', '10000', 'savings')
  for (const [size, width] of [[phone, 390], [computer, 1280]] as const) {
    await page.setViewportSize(size)
    for (const path of ['accounts', 'operations']) {
      await page.goto(`/${path}`)
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
      await page.waitForLoadState('networkidle')
      await page.screenshot({ path: `${process.env.TALENT_SHOTS}/menu-${path}-${width}.png` })
    }
  }
})

test('an entry has the menu, where it was chosen on a computer, at the bottom on a phone', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize(computer)
  await start(page, server)
  await books(page)
  const amount = page.getByLabel('Montant', { exact: true })
  for (const place of ['left', 'top']) {
    await page.evaluate((chosen) => localStorage.setItem('talent.menu', chosen), place)
    await page.goto('/operations/new')
    await expect(page.locator(place === 'top' ? '.menubar' : '.sidebar').getByRole('link', { name: 'Accueil' })).toBeVisible()
    await amount.fill('12')
    await accessible(page, `entry, menu ${place}`)
  }
  // Made narrow, it keeps what was typed.
  await page.setViewportSize(phone)
  await expect(nav(page).getByRole('link', { name: 'Accueil' })).toBeVisible()
  await expect(amount).toHaveValue('12')
  // « + » does not empty it, and the button is above the bar.
  await nav(page).getByRole('link', { name: 'Nouvelle opération' }).click()
  await expect(amount).toHaveValue('12')
  const save = (await page.getByRole('button', { name: 'Enregistrer' }).boundingBox())!
  expect(save.y + save.height).toBeLessThanOrEqual((await nav(page).boundingBox())!.y)
  await accessible(page, 'entry on a phone')
})

test('the net worth stands side by side on a computer, each curve within the screen', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize(computer)
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  await account(page, space, 'Euros', 'EUR', '300')
  await page.goto('/reports/net-worth')
  const cards = page.locator('.history-card')
  await expect(cards).toHaveCount(2)
  const [first, second] = [(await cards.nth(0).boundingBox())!, (await cards.nth(1).boundingBox())!]
  expect(second.y).toBe(first.y)
  expect(second.x).toBeGreaterThan(first.x + first.width)
  expect(first.y + first.height).toBeLessThan(computer.height)
})

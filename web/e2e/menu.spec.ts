// The menu: five entries on a phone, a column that names every screen from 900 px.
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
const column = ['Nouvelle opération', 'À faire', 'Accueil', 'Opérations', 'Échéances', 'Importer', 'Budget', 'Objectifs', 'Comptes', 'Ma bourse', 'Rapports', 'Réglages']

async function books(page: Page) {
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
}

/** Each everyday screen, and the presses that lead to it from the home page: two at most. */
const onPhone: [screen: string, ...presses: string[]][] = [
  ['Toutes les opérations', 'Opérations'],
  ['Nouvelle opération', 'Nouvelle opération'],
  ['Échéances', 'Opérations', 'Échéances'],
  ['Importer', 'Opérations', 'Importer'],
  ['Budgets', 'Budget'],
  ['Nouvel objectif', 'Budget', 'Nouvel objectif'],
  ['Comptes', 'Comptes'],
  ['Rapports', 'Comptes', 'Rapports'],
  ['Ma bourse', 'Comptes', 'Ma bourse'],
  ['Réglages', 'Réglages'],
]

test('a phone reaches every everyday screen in two presses', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize(phone)
  await start(page, server)
  await books(page)
  await page.goto('/')
  await expect(nav(page).getByRole('link')).toHaveText(['Accueil', 'Opérations', '', 'Budget', 'Comptes'])
  for (const [screen, ...presses] of onPhone) {
    await page.goto('/')
    for (const name of presses) await page.getByRole('link', { name: named(name) }).click()
    // The entry screen has a heading of its own.
    await expect(page.getByRole('heading', { level: 1, name: screen })).toBeVisible()
  }


  // The wheel, at the top right of the four screens of the menu only.
  for (const path of ['/', '/operations', '/budgets', '/accounts']) {
    await page.goto(path)
    const wheel = page.getByRole('link', { name: 'Réglages', exact: true })
    const box = (await wheel.boundingBox())!
    expect([path, box.width >= 44 && box.height >= 44, box.x + box.width > 340, box.y < 40]).toEqual([path, true, true, true])
    await accessible(page, `wheel ${path}`)
    await page.setViewportSize(phone)
  }
  await page.goto('/schedules')
  await expect(title(page, 'Échéances')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Réglages', exact: true })).toHaveCount(0)
})

test('a computer names every screen in a column that stays', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await page.setViewportSize(computer)
  await start(page, server)
  await books(page)
  await page.goto('/')
  await expect(page.getByRole('navigation')).toHaveCount(1)
  await expect(nav(page).getByRole('link')).toHaveText([column[0], /^À faire/, ...column.slice(2, 9), /^Courant/, ...column.slice(9)])

  // Once the figures are there: the title of the page then takes the focus.
  await page.waitForLoadState('networkidle')
  // In order with the keyboard, the new operation first; the accounts under « Comptes », behind their fold.
  await nav(page).getByRole('link', { name: column[0] }).focus()
  for (const name of column.slice(1)) {
    await page.keyboard.press('Tab')
    await expect(nav(page).getByRole('link', { name: named(name) })).toBeFocused()
    if (name !== 'Comptes') continue
    await page.keyboard.press('Tab')
    await expect(nav(page).getByRole('button', { name: 'Raccourcis des comptes' })).toBeFocused()
    await page.keyboard.press('Tab')
    await expect(nav(page).getByRole('link', { name: /^Courant/ })).toBeFocused()
  }

  const current = nav(page).locator('[aria-current="page"]')
  for (const name of column.slice(1)) {
    await page.goto('/')
    await nav(page).getByRole('link', { name: named(name) }).click()
    await expect(current).toHaveText(name)
  }

  // Objectifs shows the goals of the page of budgets, from there too.
  await page.setViewportSize({ width: 1280, height: 260 })
  await page.goto('/budgets')
  await expect(current).toHaveText('Budget')
  await nav(page).getByRole('link', { name: 'Objectifs' }).click()
  await expect(current).toHaveText('Objectifs')
  await expect(page.getByRole('heading', { name: 'Objectifs d’épargne' })).toBeInViewport()

  // Low, the column scrolls by itself and stays while the page scrolls.
  const bar = page.locator('.sidebar')
  expect(await bar.evaluate((e) => e.scrollHeight > e.clientHeight)).toBe(true)
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  expect((await bar.boundingBox())!.y).toBe(0)

  for (const width of [900, 1280]) {
    for (const path of ['/', '/operations', '/accounts', '/budgets']) {
      await page.setViewportSize({ width, height: 844 })
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1 })).toBeAttached()
      await accessible(page, `${path} at ${width}`)
      await page.setViewportSize({ width, height: 844 })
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
  await expect(title(page, 'Rapports')).toBeVisible()
  await expect(page.locator('.print-head')).toBeAttached()
  await page.emulateMedia({ media: 'print' })
  await expect(bar).toBeHidden()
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
  const shortcuts = nav(page).locator('.shortcuts').getByRole('link')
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
  await expect(nav(page).getByRole('link')).toHaveCount(5)
})

test('a computer gives the width to the page, and the column shows all of itself', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  for (const name of ['Un', 'Deux', 'Trois', 'Quatre', 'Cinq']) await account(page, space, name, 'CHF', '1000')
  for (const width of [1024, 1280, 1920]) {
    await page.setViewportSize({ width, height: 800 })
    for (const path of ['/', '/operations', '/schedules', '/import', '/budgets', '/accounts', '/reports', '/settings']) {
      await page.goto(path)
      await expect(page.locator('.sidebar .shortcuts li')).toHaveCount(5)
      // One gutter beside the column, and as much at the right edge.
      const column = (await page.locator('.sidebar').boundingBox())!
      const head = (await page.locator('.hero').boundingBox())!
      const left = head.x - column.width
      const right = width - head.x - head.width
      expect([path, width, left >= 24 && left <= 32.5, right >= 24 && right <= 48]).toEqual([path, width, true, true])
      expect(await page.locator('.sidebar').evaluate((e) => e.scrollHeight - e.clientHeight), `column at ${width}`).toBe(0)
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

// The font and the place of the menu, chosen in the settings and kept on the device.
import { account, accessible, call, categories, day, operation, spaceId, start } from './app'
import { expect, installed, test, title } from './fixtures'
import type { Page } from '@playwright/test'
import { areas } from '../src/shell/areas'

test.use({ locale: 'fr-CH', viewport: { width: 1280, height: 844 } })

const shots = process.env.TALENT_SHOTS
const shot = async (page: Page, name: string) => {
  if (!shots) return
  await page.waitForLoadState('networkidle')
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: `${shots}/${name}.png` })
}

/** The home, once it is there: its heading takes the focus when it comes. */
async function home(page: Page) {
  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeAttached()
  await page.waitForLoadState('networkidle')
}

async function books(page: Page) {
  const space = await spaceId(page)
  const current = await account(page, space, 'Compte courant du ménage et des dépenses communes', 'CHF', '12345.67')
  await account(page, space, 'Épargne pour les travaux de la toiture', 'CHF', '108000', 'savings')
  await account(page, space, 'Compte euros', 'EUR', '950.10')
  for (const [n, payee] of ['Boulangerie de la Vieille-Ville', 'Assurance responsabilité civile et ménage', 'Kiosque'].entries()) {
    await operation(page, space, current.id, `-${11111 * (n + 1)}.10`.slice(0, 9), 'CHF', { payee, date: day(-n) })
  }
  // Late: something is left to do, and the menu counts it.
  await operation(page, space, current.id, '-45.00', 'CHF', { payee: 'Loyer', date: day(3) })
}

const menuAt = (page: Page, name: string) => page.getByRole('radio', { name }).check()
const nav = (page: Page, name: string | RegExp) => page.getByRole('navigation').getByRole('link', { name })
const overflow = async (page: Page) => {
  await page.waitForLoadState('networkidle')
  return page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
}

test('the menu goes to the top on a computer, and a phone does not change', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  await books(page)
  await page.goto('/')
  await shot(page, 'menu-left-home')
  await page.goto('/settings')
  await menuAt(page, 'En haut')
  await expect(page.locator('header.menubar')).toBeVisible()
  await shot(page, 'menu-top-settings')

  // Kept, and there before the application runs.
  await page.route(/\/assets\/.*\.js$/, (route) => route.abort())
  await page.goto('/')
  await expect(page.locator('html')).toHaveAttribute('data-menu', 'top')
  await page.unroute(/\/assets\/.*\.js$/)
  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect(nav(page, 'Accueil')).toHaveAttribute('aria-current', 'page')

  for (const width of [900, 1280, 1920]) {
    await page.setViewportSize({ width, height: 844 })
    for (const [path, name] of [['/', 'home'], ['/operations', 'operations'], ['/budgets', 'budgets']]) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
      expect(await overflow(page), `${path} ${width}`).toBeLessThanOrEqual(0)
      await shot(page, `menu-top-${name}-${width}`)
    }
  }
  // 200 % on a wide screen: half as many pixels, still a computer.
  await page.setViewportSize({ width: 960, height: 540 })
  await page.goto('/operations')
  await expect(page.locator('header.menubar')).toBeVisible()
  expect(await overflow(page), '200 %').toBeLessThanOrEqual(0)
  await shot(page, 'menu-top-zoom-200')

  // The wide tables: the budget, and the bank beside Talent.
  const space = await spaceId(page)
  const names = await categories(page, space)
  const { accounts } = await call<{ accounts: { id: string; currency: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)
  const current = accounts.find((a) => a.currency === 'CHF')!
  await call(page, 'POST', `/spaces/${space}/budgets`, {
    name: 'Ménage et dépenses communes de la famille',
    currency: 'CHF',
    account_ids: [current.id],
    lines: ['Alimentation', 'Logement'].map((name) => ({
      category_id: names[name],
      side: 'spent',
      every: 1,
      unit: 'month',
      starts_on: `${day().slice(0, 7)}-01`,
      ends_on: null,
      amount: { amount: '108000', currency: 'CHF' },
      carry: false,
    })),
  })
  const statement = await call(page, 'POST', `/spaces/${space}/accounts/${current.id}/statements`, {
    to_on: day(),
    closing: { amount: '950.10', currency: 'CHF' },
  })
  for (const value of ['Habituelle', 'OpenDyslexic, pensée pour la dyslexie']) {
    await page.goto('/settings')
    await page.getByRole('radio', { name: value }).check()
    for (const width of [900, 1280]) {
      await page.setViewportSize({ width, height: 844 })
      for (const [path, name] of [['/budgets', 'table'], [`/accounts/${current.id}/statements/${statement.id}`, 'checking']]) {
        await page.goto(path)
        await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
        expect(await overflow(page), `${name} ${value} ${width}`).toBeLessThanOrEqual(0)
        await shot(page, `wide-${name}-${value.split(',')[0]}-${width}`)
      }
    }
  }
  await page.goto('/settings')
  await page.getByRole('radio', { name: 'Habituelle' }).check()
  await page.setViewportSize({ width: 1280, height: 844 })
  await home(page)

  // The menu of the accounts, by keyboard.
  const button = page.getByRole('button', { name: 'Raccourcis des comptes' })
  const euros = nav(page, /Compte euros/)
  await expect(button).toBeVisible()
  await expect(euros).toBeHidden()
  await nav(page, 'Comptes').focus()
  await page.keyboard.press('Tab')
  await expect(button).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(euros).toBeVisible()
  const panel = page.locator('#menu-accounts')
  await page.keyboard.press('ArrowDown')
  await expect(panel.locator('a').first()).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect(panel.locator('a').last()).toBeFocused()
  const box = (await panel.boundingBox())!
  expect(box.y).toBeGreaterThanOrEqual((await button.boundingBox())!.y + 40)
  expect(box.x + box.width).toBeLessThanOrEqual(1280)
  await shot(page, 'menu-top-accounts-open')
  await page.keyboard.press('Escape')
  await expect(euros).toBeHidden()
  await expect(button).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(panel.locator('a').first()).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(euros).toBeHidden()
  await expect(nav(page, 'Comptes')).toHaveAttribute('aria-current', 'page')
  await button.click()
  // Beside the panel, which may lie over the title.
  await page.mouse.click(4, 700)
  await expect(euros).toBeHidden()

  // accessible() looks at 390 and 1280.
  await home(page)
  await accessible(page, 'home with the menu at the top')
  await button.click()
  await accessible(page, 'the menu of the accounts')

  // The phone keeps its bar, and offers no place to choose.
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.locator('header.topbar')).toBeVisible()
  await expect(page.locator('header.menubar')).toHaveCount(0)
  await page.goto('/settings')
  await expect(page.getByRole('group', { name: 'Police' })).toBeVisible()
  await expect(page.getByRole('group', { name: 'Menu' })).toHaveCount(0)
})

test('a font is downloaded when chosen only, keeps figures aligned, and works without network', async ({ page, context, server, authenticator: _ }) => {
  test.slow()
  const asked: string[] = []
  const refused: string[] = []
  context.on('request', (request) => request.url().endsWith('.woff2') && asked.push(request.url().split('/').pop()!))
  page.on('console', (message) => message.text().includes('Content Security Policy') && refused.push(message.text()))
  await installed(context)
  await start(page, server)
  await books(page)
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  expect(asked).toEqual([])

  /** How far apart the widest and the narrowest figures are, as an amount is written. */
  const uneven = () =>
    page.evaluate(async () => {
      await document.fonts.ready
      const widths = [...'0123456789'].map((figure) => {
        const span = document.createElement('span')
        span.className = 'money'
        span.textContent = figure.repeat(10)
        document.body.append(span)
        const { width } = span.getBoundingClientRect()
        span.remove()
        return width
      })
      return Math.max(...widths) - Math.min(...widths)
    })

  for (const [name, value, family] of [
    ['Atkinson Hyperlegible, très lisible', 'legible', 'atkinson'],
    ['À empattements', 'serif', ''],
    ['OpenDyslexic, pensée pour la dyslexie', 'dyslexic', 'opendyslexic'],
    ['Habituelle', '', ''],
  ]) {
    await page.goto('/settings')
    await page.getByRole('radio', { name }).check()
    if (value) await expect(page.locator('html')).toHaveAttribute('data-font', value)
    else await expect(page.locator('html')).not.toHaveAttribute('data-font')
    if (family) await expect.poll(() => asked.filter((f) => f.startsWith(family)).length).toBeGreaterThanOrEqual(4)
    await shot(page, `font-${value || 'default'}-settings`)
    for (const [path, screen] of [['/', 'home'], ['/operations', 'operations'], ['/budgets', 'budgets']]) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
      expect(await uneven(), `figures, ${value}`).toBeLessThan(0.5)
      expect(await overflow(page), `${path} ${value}`).toBeLessThanOrEqual(0)
      await shot(page, `font-${value || 'default'}-${screen}`)
      for (const width of [900, 390]) {
        await page.setViewportSize({ width, height: 844 })
        expect(await overflow(page), `${path} ${value} ${width}`).toBeLessThanOrEqual(0)
        await shot(page, `font-${value || 'default'}-${screen}-${width}`)
      }
      await page.setViewportSize({ width: 1280, height: 844 })
    }
  }

  // Chosen, then without network.
  await page.goto('/settings')
  await page.getByRole('radio', { name: 'OpenDyslexic, pensée pour la dyslexie' }).check()
  await page.reload()
  await expect.poll(() => page.evaluate(async () => (await (await caches.open('fonts')).keys()).filter((r) => r.url.includes('opendyslexic')).length)).toBeGreaterThanOrEqual(4)
  await context.setOffline(true)
  const cdp = await context.newCDPSession(page)
  await cdp.send('Network.clearBrowserCache')
  await page.reload()
  await expect(title(page, 'Réglages')).toBeVisible()
  expect(await page.evaluate(async () => (await document.fonts.load('16px OpenDyslexic')).map((f) => f.status))).toContain('loaded')
  expect(refused).toEqual([])
})

/** The blocks of the home share its width: every line of them ends at the right edge. */
const filled = (page: Page) =>
  page.evaluate(() => {
    const home = document.querySelector('.home')!
    const edge = home.getBoundingClientRect().right - parseFloat(getComputedStyle(home).paddingRight)
    const lines = new Map<number, number>()
    for (const block of home.children) {
      const box = block.getBoundingClientRect()
      if (box.height) lines.set(Math.round(box.top), Math.max(lines.get(Math.round(box.top)) ?? 0, box.right))
    }
    return [...lines.values()].map((right) => Math.round(edge - right))
  })

test('the home fills its width, and the bar at the top stays without hiding anything', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  await books(page)
  for (const place of ['left', 'top']) {
    await page.evaluate((chosen) => localStorage.setItem('talent.menu', chosen), place)
    for (const width of [900, 1280, 1920]) {
      await page.setViewportSize({ width, height: 844 })
      await home(page)
      for (const gap of await filled(page)) expect(Math.abs(gap), `${place} ${width}`).toBeLessThanOrEqual(1)
      await shot(page, `home-menu-${place}-${width}`)
    }
  }

  await page.setViewportSize({ width: 1280, height: 540 })
  await home(page)
  const bar = page.locator('header.menubar')
  const height = (await bar.boundingBox())!.height
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  expect((await bar.boundingBox())!.y).toBe(0)
  await shot(page, 'menu-top-scrolled')
  // Going back up by keyboard, what takes the focus comes out from under the bar.
  const links = page.getByRole('main').getByRole('link')
  const count = await links.count()
  await links.nth(count - 1).focus()
  for (let n = 0; n < count - 1; n++) {
    await page.keyboard.press('Shift+Tab')
    const top = await page.evaluate(() => document.activeElement!.closest('main') && document.activeElement!.getBoundingClientRect().top)
    if (top !== null) expect(top, `link ${count - 2 - n}`).toBeGreaterThanOrEqual(height - 1)
  }
})

// Their words are longer than the French ones that the screens were drawn with.
for (const language of ['de-CH', 'it-CH']) {
  test(`${language}: every screen of the menus fits a phone, and a computer`, async ({ page, server, authenticator: _ }) => {
    test.slow()
    await start(page, server)
    await books(page)
    await page.evaluate((l) => localStorage.setItem('talent.language', l), language)
    for (const width of [390, 900]) {
      await page.setViewportSize({ width, height: 844 })
      for (const path of ['/', '/check', '/areas', '/accounts', ...areas.flatMap((a) => [a.to, ...a.screens.map((s) => s.to)])]) {
        await page.goto(path)
        await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
        expect(await overflow(page), `${path} ${width}`).toBeLessThanOrEqual(0)
      }
    }
    await expect(page.locator('html')).toHaveAttribute('lang', language)
    // The menu at the top names every area on one line.
    await page.evaluate(() => localStorage.setItem('talent.menu', 'top'))
    await page.goto('/')
    await expect(page.locator('header.menubar')).toBeVisible()
    expect(await overflow(page), 'the menu at the top').toBeLessThanOrEqual(0)
  })
}

test.describe('a browser that cannot anchor', () => {
  // The service worker would serve the style sheet unchanged.
  test.use({ serviceWorkers: 'block' })

  test('opens the menu of the accounts under its button', async ({ page, server, authenticator: _ }) => {
    let rewritten = false
    await page.route(/\/assets\/.*\.css$/, async (route) => {
      const response = await route.fetch()
      const sheet = await response.text()
      rewritten ||= sheet.includes('position-area')
      await route.fulfill({ response, body: sheet.replaceAll('position-area', 'no-position-area') })
    })
    await start(page, server)
    await books(page)
    await page.evaluate(() => localStorage.setItem('talent.menu', 'top'))
    const button = page.getByRole('button', { name: 'Raccourcis des comptes' })
    for (const width of [900, 1280, 1920]) {
      await page.setViewportSize({ width, height: 844 })
      await home(page)
      await button.click()
      const panel = (await page.locator('#menu-accounts').boundingBox())!
      const at = (await button.boundingBox())!
      expect(panel.y, `${width}`).toBeGreaterThanOrEqual(at.y + at.height)
      expect(panel.y, `${width}`).toBeLessThan(at.y + at.height + 8)
      expect(panel.x + panel.width, `${width}`).toBeLessThanOrEqual(width)
      // It covers its button from below, as far as the window lets it.
      expect(panel.x, `${width}`).toBeLessThanOrEqual(at.x)
      expect(panel.x + panel.width, `${width}`).toBeGreaterThanOrEqual(at.x + at.width)
    }
    expect(rewritten).toBe(true)
    await shot(page, 'menu-top-accounts-no-anchor')
  })
})

// The style one chooses for a device: applied at once, kept, there before anything is painted, and legible.
import { expect, title, button, demo as test } from './fixtures'
import { accessible } from './app'

test.use({ locale: 'fr-CH', viewport: { width: 1280, height: 844 } })

const shots = process.env.TALENT_SHOTS
const screens = [['/', 'home'], ['/operations', 'operations'], ['/operations/new', 'entry'], ['/budgets', 'budgets'], ['/reports', 'reports'], ['/settings', 'settings']]

for (const [name, value] of [['Registre', 'ledger'], ['Discret', 'plain']]) {
  test(`${name} is legible on the main screens, and kept`, async ({ page, server }) => {
    test.setTimeout(240_000)
    const chosen = () => page.evaluate(() => document.documentElement.dataset.look)
    const corner = () => page.locator('.card').first().evaluate((e) => getComputedStyle(e).borderTopLeftRadius)
    await page.goto(server.origin)
    await button(page, 'Entrer comme Alix').click()
    await expect(title(page, 'Famille Exemple')).toBeAttached()
    await page.goto('/settings')
    expect(await corner()).toBe('18px')
    await page.getByRole('radio', { name, exact: true }).check({ force: true })
    expect(await chosen()).toBe(value)
    expect(await corner()).toBe(value === 'ledger' ? '0px' : '4.5px')
    for (const [path, screen] of screens) {
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1 })).toBeAttached()
      await page.waitForLoadState('networkidle')
      await accessible(page, `${screen} ${value}`)
      for (const colorScheme of shots ? (['light', 'dark'] as const) : []) {
        for (const width of [390, 1280]) {
          await page.emulateMedia({ colorScheme })
          await page.setViewportSize({ width, height: 844 })
          await page.screenshot({ path: `${shots}/look-${value}-${screen}-${width}-${colorScheme}.png` })
        }
      }
      await page.emulateMedia({ colorScheme: 'light' })
      await page.setViewportSize({ width: 1280, height: 844 })
    }
    // Before the application runs: no flash of the usual style.
    await page.route(/\/assets\/.*\.js$/, (route) => route.abort())
    await page.goto('/')
    expect(await chosen()).toBe(value)
  })
}

// Where the money comes from and where it goes: the Sankey of the reports.
import type { Page } from '@playwright/test'
import { accessible, account, call, categories, operation, spaceId, start } from './app'
import { expect, test, title, type Server } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

/** Amounts as read: any kind of space is a space, any apostrophe too. */
const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))

async function books(page: Page, server: Server) {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  const c = await categories(page, space)
  const charges = (await call(page, 'POST', `/spaces/${space}/categories`, { name: 'Charges', sense: 'expense', parent_id: c['Logement'] })).id
  await operation(page, space, courant, '-1800', 'CHF', { category: c['Logement'] })
  await operation(page, space, courant, '-200', 'CHF', { category: charges })
  await operation(page, space, courant, '-500', 'CHF', { category: c['Alimentation'] })
  await operation(page, space, courant, '5000', 'CHF', { category: c['Salaire'] })
}

const drawing = (page: Page) => page.locator('.sankey-card')
const band = (page: Page, name: string) => drawing(page).getByRole('button', { name: new RegExp(`^${name}`) })
const detail = (page: Page) => drawing(page).locator('.sankey-detail')

test('a band by the finger and by the keyboard, or the bars', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await books(page, server)
  await page.goto('/reports')
  await expect(drawing(page).getByRole('heading', { name: /CHF/ })).toBeVisible()
  await expect(band(page, 'Reste')).toBeVisible()
  await expect(drawing(page)).toContainText('Les virements n’y sont pas')

  await band(page, 'Logement').click()
  await expect(band(page, 'Logement')).toHaveAttribute('aria-pressed', 'true')
  await expect(detail(page)).toContainText(amount('2’000,00 CHF'))
  await expect(detail(page)).toContainText(/40\s?% de l’argent entré/)
  await detail(page).getByRole('link', { name: 'Voir les opérations' }).click()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(page.locator('.summary')).toContainText(amount('−2’000,00 CHF'))
  await page.goBack()

  // A second touch unfolds the subcategories, and all folds back.
  await band(page, 'Logement').click()
  await band(page, 'Logement').click()
  await expect(band(page, 'Charges')).toBeVisible()
  await expect(band(page, 'Sans sous-catégorie')).toHaveAccessibleName(/^Sans sous-catégorie \(Logement\), /)
  // The fixed names read whole beside their band.
  await expect(drawing(page).locator('svg.sankey')).toContainText(/Sans\s*sous-catégorie/)
  await band(page, 'Sans sous-catégorie').click()
  await expect(detail(page)).toContainText('Sans sous-catégorie (Logement)')
  await expect(band(page, 'Logement')).toHaveCount(0)
  await expect(drawing(page).getByRole('group', { name: 'D’où vient l’argent', exact: true }).getByRole('button')).toHaveCount(1)
  await expect(drawing(page).getByRole('group', { name: 'Où il va', exact: true }).getByRole('button', { name: /^Reste/ })).toHaveCount(1)
  await accessible(page, 'sankey')
  await drawing(page).getByRole('button', { name: 'Tout replier' }).click()
  await expect(band(page, 'Charges')).toHaveCount(0)
  await expect(band(page, 'Logement')).toBeFocused()

  // The same by the keyboard.
  await band(page, 'Alimentation').focus()
  await page.keyboard.press('Shift+Tab')
  await expect(band(page, 'Logement')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(detail(page)).toContainText(amount('2’000,00 CHF'))
  await page.keyboard.press('Space')
  await expect(band(page, 'Sans sous-catégorie')).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(band(page, 'Charges')).toBeFocused()

  await page.emulateMedia({ media: 'print' })
  await expect(drawing(page)).toBeHidden()
  await expect(page.locator('.report-rows')).toBeVisible()
  await page.emulateMedia({ media: 'screen' })

  await page.locator('.report-refine summary').click()
  await page.getByRole('radio', { name: 'Barres' }).check()
  await expect(drawing(page)).toHaveCount(0)
  await page.reload()
  await page.locator('.report-refine summary').click()
  await expect(page.getByRole('radio', { name: 'Barres' })).toBeChecked()
  await expect(page.locator('.report-rows')).toBeVisible()
  await expect(drawing(page)).toHaveCount(0)

  // Grouped otherwise or compared, the page is as it was.
  await page.goto('/reports?by=payee')
  await expect(page.locator('.report-rows')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Sankey' })).toHaveCount(0)
})

test('spending more than came in, a band is a share of what went out, on both sides', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  const space = await spaceId(page)
  const [{ id: courant }] = (await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts
  // 10 000 out for 5 000 in.
  await operation(page, space, courant, '-7500', 'CHF', { category: (await categories(page, space))['Santé'] })
  await page.goto('/reports')
  await band(page, 'Santé').press('Enter')
  await expect(detail(page)).toContainText(/75\s?% de l’argent sorti/)
  await band(page, 'Pris sur les réserves').press('Enter')
  await expect(detail(page)).toContainText(/50\s?% de l’argent sorti/)
})

test('a refunded band, the middle of a slanted one, and the drawing kept while loading, but not of another grouping', async ({ page, server, authenticator: _ }) => {
  await books(page, server)
  const space = await spaceId(page)
  const [{ id: courant }] = (await call<{ accounts: { id: string }[] }>(page, 'GET', `/spaces/${space}/accounts`)).accounts
  await operation(page, space, courant, '50', 'CHF', { category: (await categories(page, space))['Santé'] })
  await page.goto('/reports')

  await expect(band(page, 'Remboursé : Santé')).toBeVisible()
  await expect(drawing(page).locator('.figure', { hasText: 'Remboursé' })).toHaveCount(0)
  await band(page, 'Remboursé : Santé').press('Enter')
  await detail(page).getByRole('link', { name: 'Voir les opérations' }).click()
  await expect(page.locator('.summary')).toContainText('1 opération')
  await expect(page.locator('.summary')).toContainText(amount('+50,00 CHF'))
  await page.goBack()

  // Halfway between the name and the bar, where a slanted band is far from both ends.
  const middle = await band(page, 'Alimentation').locator('path').evaluate((path: SVGPathElement) => {
    path.scrollIntoView({ block: 'center' })
    const box = path.getBBox()
    const x = box.x + box.width / 2
    const inside: number[] = []
    for (let y = box.y; y <= box.y + box.height; y += 0.5) if (path.isPointInFill(new DOMPoint(x, y))) inside.push(y)
    const at = new DOMPoint(x, inside[Math.floor(inside.length / 2)]).matrixTransform(path.getScreenCTM()!)
    return { x: at.x, y: at.y }
  })
  await page.mouse.click(middle.x, middle.y)
  await expect(band(page, 'Alimentation')).toHaveAttribute('aria-pressed', 'true')

  // Held back, the answer for another period leaves the drawing there, marked as the list is: nothing jumps.
  let answer = () => {}
  const hold = () => {
    const held = new Promise<void>((resolve) => (answer = resolve))
    return page.route('**/reports/spending?*by=category*', async (route) => {
      await held
      await route.continue()
    })
  }
  await hold()
  await page.getByRole('button', { name: 'Période précédente' }).click()
  await expect(page.locator('.reports.old')).toHaveAttribute('aria-busy', 'true')
  await expect(band(page, 'Alimentation')).toBeVisible()
  answer()
  await expect(drawing(page)).toHaveCount(0)
  await page.unrouteAll({ behavior: 'wait' })

  // But the rows of the payees are never drawn as categories.
  await page.goto('/reports?by=payee')
  await expect(page.locator('.report-rows')).toBeVisible()
  await hold()
  await page.locator('.report-refine summary').click()
  await page.getByRole('radio', { name: 'Catégorie' }).click({ force: true })
  await expect(page.locator('.reports.old')).toBeVisible()
  await expect(drawing(page)).toHaveCount(0)
  answer()
  await expect(band(page, 'Logement')).toBeVisible()
})

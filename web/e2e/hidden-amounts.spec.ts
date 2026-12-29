import { account, operation, spaceId, start } from './app'
import { expect, test, toScreen } from './fixtures'

test.use({ locale: 'fr-CH' })

for (const [device, viewport] of [['phone', { width: 390, height: 844 }], ['computer', { width: 1280, height: 900 }]] as const) {
  test(`the eye hides every amount and shows them again, on a ${device}`, async ({ page, server, authenticator: _ }) => {
    await page.setViewportSize(viewport)
    await start(page, server)
    const space = await spaceId(page)
    const id = (await account(page, space, 'Courant', 'CHF', '4321')).id
    await operation(page, space, id, '-87.65', 'CHF', { payee: 'Exemple SA' })
    await page.reload()
    const eye = page.getByRole('button', { name: 'Masquer les montants' })
    const figures = /4.?233|4.?321|87[.,]65/
    await expect(page.locator('body')).toContainText(figures)
    await eye.click()
    await expect(eye).toHaveAttribute('aria-pressed', 'true')
    for (const path of ['/', '/accounts', `/accounts/${id}`, '/operations', '/reports', '/reports/net-worth']) {
      await toScreen(page, path)
      await expect(page.getByText('•••').first()).toBeVisible()
      await expect(page.locator('body')).not.toContainText(figures)
    }
    // Remembered by the device, from the first paint.
    await page.reload()
    await expect(page.getByText('•••').first()).toBeVisible()
    await expect(page.locator('body')).not.toContainText(figures)
    await eye.click()
    await expect(page.locator('body')).toContainText(figures)
  })
}

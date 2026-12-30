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

test('a curve open on the page loses its scale and its peaks with the eye, and takes them back', async ({ page, server, authenticator: _ }) => {
  await page.setViewportSize({ width: 1280, height: 900 })
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courant', 'CHF', '4321')).id
  await operation(page, space, id, '-87.65', 'CHF', { date: new Date(Date.now() - 100 * 86_400_000).toLocaleDateString('sv') })
  await page.goto('/reports/net-worth')
  const card = page.locator('.history-card')
  await expect(card.locator('text.peak')).toHaveCount(2)
  const scale = await card.locator('text.tick').count()
  expect(scale).toBeGreaterThanOrEqual(3)
  const eye = page.getByRole('button', { name: 'Masquer les montants' })
  await eye.click()
  await expect(card.locator('text.tick')).toHaveCount(0)
  await expect(card.locator('text.peak')).toHaveCount(0)
  expect(await card.locator('text.month').count()).toBeGreaterThanOrEqual(2)
  // No figure of an amount: the digits left are those of the dates.
  await expect(card.locator('svg')).not.toContainText(/4.?[23]\d\d/)
  await expect(card).not.toContainText(/4.?[23]\d\d[.,]|87[.,]65/)
  await expect(card.getByRole('slider')).not.toHaveAttribute('aria-valuetext', /4.?233|4.?321/)
  await eye.click()
  await expect(card.locator('text.tick')).toHaveCount(scale)
  await expect(card.locator('text.peak')).toHaveCount(2)
})

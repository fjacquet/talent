// The export, by the real form: the browser takes the file to its downloads.
import { readFileSync } from 'node:fs'
import { accessible, account, operation, spaceId, start } from './app'
import { button, demo, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH' })

test('export my data', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-5', 'CHF', { payee: 'Marché' })
  // The passkey is asked again, however recent the last time is.
  server.sql("UPDATE talent.session SET verified_at = now() - interval '1 hour'")

  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await page.getByRole('link', { name: 'Exporter mes données' }).click()
  await expect(title(page, 'Exporter mes données')).toBeVisible()
  await accessible(page, 'export')

  const download = page.waitForEvent('download')
  await button(page, 'Exporter').click()
  const file = await download
  expect(file.suggestedFilename()).toMatch(/^talent-export-\d{4}-\d\d-\d\d\.zip$/)
  const path = await file.path()
  const zip = readFileSync(path)
  expect(zip.subarray(0, 2).toString()).toBe('PK')
  // The directory is at the end: the file is whole.
  expect(zip.subarray(-22, -18).toString('latin1')).toBe('PK\x05\x06')
  expect(zip.includes('comptes/Courant.csv')).toBe(true)
  await expect(page.getByRole('status').filter({ hasText: 'Le téléchargement commence' })).toBeVisible()
  await expect(title(page, 'Exporter mes données')).toBeVisible()

  // The command reads the file, and refuses a family that this server already holds.
  expect(() => server.talent('import-export', path)).toThrow(/already on this server/)

  const out = process.env.TALENT_SHOTS
  if (out) {
    for (const [name, width, height] of [
      ['desktop', 1280, 900],
      ['phone', 390, 844],
    ] as const) {
      await page.setViewportSize({ width, height })
      for (const scheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme: scheme })
        await page.screenshot({ path: `${out}/export-${name}-${scheme}.png`, fullPage: true })
      }
    }
    await page.emulateMedia({ colorScheme: 'light' })
    await page.goto('/settings/export?error=rate_limited')
    await expect(page.getByRole('alert')).toBeVisible()
    await page.screenshot({ path: `${out}/export-phone-busy.png`, fullPage: true })
    await page.goto('/settings')
    await page.screenshot({ path: `${out}/settings-phone.png`, fullPage: true })
  }
})

demo.use({ locale: 'fr-CH' })

// Who entered without a key is asked for none.
demo('export on a demonstration server', async ({ page }) => {
  await page.goto('/')
  await button(page, 'Entrer comme Alix').click()
  await page.getByRole('navigation').getByRole('link', { name: 'Réglages' }).click()
  await page.getByRole('link', { name: 'Exporter mes données' }).click()
  const download = page.waitForEvent('download')
  await button(page, 'Exporter').click()
  expect((await download).suggestedFilename()).toMatch(/\.zip$/)
})

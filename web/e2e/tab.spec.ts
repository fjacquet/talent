// In a browser tab the device keeps nothing: what Talent holds there goes with the page.
import { account, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('a tab keeps nothing, and a failed sending leaves what was typed', async ({ page, server, context, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie' })
  await page.goto('/accounts')
  await expect(page.getByRole('main')).toContainText('Courant')

  await context.route('**/api/v1/spaces/*/operations', (route) => (route.request().method() === 'POST' ? route.abort() : route.continue()))
  await page.getByRole('navigation').getByRole('link', { name: 'Nouvelle opération' }).click()
  await page.getByLabel('Montant', { exact: true }).fill('12,50')
  await page.getByLabel('Chez qui ?').fill('Kiosque')
  await button(page, 'Enregistrer').click()
  await expect(page.getByText('Le serveur ne répond pas.')).toBeVisible()
  await expect(title(page, 'Nouvelle opération')).toBeVisible()
  await expect(page.getByLabel('Montant', { exact: true })).toHaveValue('12,50')
  await expect(page.getByLabel('Chez qui ?')).toHaveValue('Kiosque')

  // No database at all, or nothing in it.
  const held = await page.evaluate(async () => {
    if (!(await indexedDB.databases()).some((d) => d.name === 'talent')) return 0
    return new Promise<number>((resolve) => {
      const open = indexedDB.open('talent')
      open.onsuccess = () => {
        const tx = open.result.transaction(['copy', 'queue'])
        const copies = tx.objectStore('copy').getAll()
        const entries = tx.objectStore('queue').getAll()
        tx.oncomplete = () => {
          open.result.close()
          // The count of sign-outs says nothing of anyone.
          resolve(copies.result.filter((c) => c.key !== 'erased').length + entries.result.length)
        }
      }
    })
  })
  expect(held).toBe(0)

  await context.unrouteAll({ behavior: 'ignoreErrors' })
  await page.goto('/settings')
  await expect(page.getByText('Dans le navigateur, rien n’est gardé sur cet appareil')).toBeVisible()
})

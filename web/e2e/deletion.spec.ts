// Deleting a family, what its people see, the way back, the erasure, then one's own account.
import { accessible, account, call, member, spaceId, start } from './app'
import { button, expect, installed, test, title } from './fixtures'
import type { Page } from '@playwright/test'

test.use({ locale: 'fr-CH' })

// Set to a folder to keep a picture of each screen, on a phone and a computer, light and dark.
const shots = process.env.TALENT_SHOTS

async function check(page: Page, screen: string) {
  await accessible(page, screen)
  if (!shots) return
  const size = page.viewportSize()!
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [device, width, height] of [['phone', 390, 844], ['desktop', 1280, 900]] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await page.screenshot({ path: `${shots}/${screen}-${device}-${colorScheme}.png`, fullPage: true })
    }
  }
  await page.setViewportSize(size)
  await page.emulateMedia({ colorScheme: 'light' })
}

const gone = /^«\sFamille Exemple\s» a été supprimée le \d/

test('delete a family, take it back, erase it, then delete an account', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const other = await member(page, server, browser)

  const erase = async () => {
    await page.goto('/settings/family')
    await page.getByRole('link', { name: 'Supprimer la famille' }).click()
    await expect(title(page, 'Supprimer la famille')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Exporter' })).toBeVisible()
    await expect(page.getByText('Perdent aussi l’accès : Noé.')).toBeVisible()
    await expect(page.getByText(`talent restore-space ${space}`)).toBeVisible()
    await expect(page.getByText('12 mois après son effacement')).toBeVisible()
    await expect(button(page, 'Supprimer la famille')).toBeDisabled()
    await page.getByLabel('Tapez « Famille Exemple » pour confirmer').fill('Famille Exemple')
  }
  await erase()
  await check(page, 'delete-family')
  await button(page, 'Supprimer la famille').click()
  await expect(title(page, gone)).toBeVisible()
  await expect(page.getByText(`talent restore-space ${space}`)).toBeVisible()
  await check(page, 'deleted-admin')

  // A page still open: what it asks for next shows the sentence, and nothing else.
  await other.page.getByRole('navigation').getByRole('link', { name: 'Opérations' }).click()
  await expect(title(other.page, gone)).toBeVisible()
  await expect(other.page.getByRole('navigation')).toHaveCount(0)
  await expect(other.page.getByText('restore-space')).toHaveCount(0)
  await expect(other.page.getByRole('button', { name: 'Supprimer mon compte' })).toHaveCount(0)
  await expect(other.page.getByText('une fois la famille effacée, dans 30 jours au plus')).toBeVisible()
  await check(other.page, 'deleted-member')

  server.talent('restore-space', space)
  await page.goto('/')
  await expect(title(page, 'Famille Exemple')).toBeVisible()

  await erase()
  await button(page, 'Supprimer la famille').click()
  await expect(title(page, gone)).toBeVisible()
  server.sql(`UPDATE talent.space SET deleted_at = now() - interval '721 hours' WHERE id = '${space}'`)
  expect(server.talent('purge')).toBe('families erased: 1')

  await other.page.reload()
  await expect(title(other.page, 'Aucune famille')).toBeVisible()
  await button(other.page, 'Supprimer mon compte').click()
  await expect(other.page.getByRole('dialog')).toContainText('Votre prénom reste')
  await check(other.page, 'delete-account')
  await other.page.getByRole('dialog').getByRole('button', { name: 'Supprimer mon compte' }).click()
  await expect(title(other.page, 'Budget familial')).toBeVisible()
  expect((await other.page.request.get('/api/v1/me')).status()).toBe(401)
  await other.context.close()
})

test('someone with another family is told once, then goes there', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await call(page, 'POST', '/invitations/join', {
    token: server.talent('invite-space').split('#')[1],
    space_name: 'Autre famille',
    timezone: 'Europe/Zurich',
    language: 'fr',
  })
  await call(page, 'DELETE', `/spaces/${space}`, { name: 'Famille Exemple' })
  await page.goto('/')
  await expect(title(page, gone)).toBeVisible()
  await button(page, 'Continuer').click()
  await expect(title(page, 'Autre famille')).toBeVisible()
  await page.reload()
  await expect(title(page, 'Autre famille')).toBeVisible()
})

// The installed app holds a copy of the books, and entries that wait for the network.
test('a family deleted while the app was without network: the copy goes, what was not sent is shown', async ({ page, server, context, authenticator: _ }) => {
  await installed(context)
  await page.setViewportSize({ width: 390, height: 844 })
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Courant', 'CHF', '1000')
  const stored = (store: 'copy' | 'queue') =>
    page.evaluate(
      (store) =>
        new Promise<{ space?: string }[]>((resolve, reject) => {
          const open = indexedDB.open('talent', 1)
          open.onerror = () => reject(open.error)
          open.onsuccess = () => {
            const all = open.result.transaction(store).objectStore(store).getAll()
            all.onsuccess = () => {
              open.result.close()
              resolve(all.result.filter((e) => e.key !== 'erased'))
            }
          }
        }),
      store,
    )
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await expect.poll(async () => JSON.stringify(await stored('copy'))).toContain('Courant')

  await context.setOffline(true)
  await page.reload()
  await page.getByRole('navigation').getByRole('link', { name: 'Nouvelle opération' }).click()
  await page.getByLabel('Montant', { exact: true }).fill('12,50')
  await page.getByLabel('Chez qui ?').fill('Kiosque')
  await button(page, 'Enregistrer').click()
  await expect(page.locator('.waiting li')).toHaveCount(1)
  // Somebody else deletes the family meanwhile.
  server.sql(`UPDATE talent.space SET deleted_at = now() WHERE id = '${space}'`)

  await context.setOffline(false)
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
  await expect(title(page, gone)).toBeVisible()
  await expect(page.getByRole('navigation')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Pas envoyé' })).toBeVisible()
  await expect(page.locator('.waiting li')).toContainText('Kiosque')
  await expect.poll(() => stored('copy')).toEqual([])
  expect(await stored('queue')).toHaveLength(1)
  expect((await page.request.get(`/api/v1/spaces/${space}/copy`)).status()).toBe(410)
  await check(page, 'deleted-unsent')
})

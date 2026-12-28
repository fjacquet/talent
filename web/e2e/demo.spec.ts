import { button, demo as test, expect, installed, register, signOut, title } from './fixtures'

test.use({ locale: 'fr-CH' })

test('enters the demonstration without a key', async ({ page, server }) => {
  await page.goto(server.origin)
  await button(page, 'Entrer comme Alix').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte euros')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte de Sacha')).toHaveCount(0)

  await page.reload()
  await signOut(page)
  await button(page, 'Entrer comme Sacha').click()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  // The home names it several times: not before the list of accounts is there.
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte de Sacha')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte euros')).toHaveCount(0)
})

test('someone registers next to the demonstration', async ({ page, server, authenticator: _ }) => {
  await register(page, server, 'Noé', 'Famille Vraie')
  await page.getByLabel('J’ai mis ces codes en lieu sûr').check({ force: true })
  await button(page, 'Ouvrir Talent').click()
  await expect(title(page, 'Famille Vraie')).toBeVisible()
  await signOut(page)
  await expect(button(page, 'Entrer comme Alix')).toBeVisible()
  await button(page, 'Se connecter avec ma clé d’accès').click()
  await expect(title(page, 'Famille Vraie')).toBeVisible()
})

test('leaving as one person and entering as the other shows nothing of the first on the device', async ({ page, context, server }) => {
  /** The copies kept, as text. */
  const copies = () =>
    page.evaluate(
      () =>
        new Promise<string>((resolve) => {
          const open = indexedDB.open('talent', 1)
          open.onsuccess = () => {
            const all = open.result.transaction('copy').objectStore('copy').getAll()
            all.onsuccess = () => {
              open.result.close()
              resolve(JSON.stringify(all.result))
            }
          }
        }),
    )
  const nav = (name: string) => page.getByRole('navigation').getByRole('link', { name })
  await installed(context)
  await page.goto(server.origin)
  await button(page, 'Entrer comme Alix').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect.poll(copies).toContain('Compte euros')
  await signOut(page)
  await button(page, 'Entrer comme Sacha').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await expect.poll(copies).toContain('Compte de Sacha')
  expect(await copies()).not.toContain('Compte euros')

  await page.evaluate(() => navigator.serviceWorker.ready)
  await context.setOffline(true)
  await page.reload()
  await nav('Comptes').click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte de Sacha')).toBeVisible()
  await expect(page.getByRole('main').getByText('Compte euros')).toHaveCount(0)
})

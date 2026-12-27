import { button, demo as test, expect, register, signOut, title } from './fixtures'

test.use({ locale: 'fr-CH' })

test('enters the demonstration without a key', async ({ page, server }) => {
  await page.goto(server.origin)
  await button(page, 'Entrer comme Alix').click()
  await expect(title(page, 'Famille Exemple')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(page.getByText('Compte euros')).toBeVisible()
  await expect(page.getByText('Compte de Sacha')).toHaveCount(0)

  await page.reload()
  await signOut(page)
  await button(page, 'Entrer comme Sacha').click()
  await page.getByRole('navigation').getByRole('link', { name: 'Comptes' }).click()
  await expect(title(page, 'Comptes')).toBeVisible()
  await expect(page.getByText('Compte de Sacha')).toBeVisible()
  await expect(page.getByText('Compte euros')).toHaveCount(0)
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

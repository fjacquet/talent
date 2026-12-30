// Checking an account against the statement of its bank, from the account to the lock.
import { accessible, account, call, day, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const shots = process.env.TALENT_SHOTS

test('check, adjust, validate, unlock', async ({ page, server, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-120', 'CHF', { payee: 'Boulangerie Dubois', date: day(-3) })
  await operation(page, space, courant, '-8.50', 'CHF', { payee: 'Café Exemple', date: day(-1) })

  const shot = async (name: string) => {
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true })
  }
  const check = async (screen: string) => {
    await accessible(page, screen)
    await page.setViewportSize({ width: 390, height: 844 })
    await shot(screen)
  }

  await page.goto(`/accounts/${courant}`)
  await page.getByRole('link', { name: 'Contrôler avec la banque' }).click()
  await expect(title(page, 'Contrôler avec la banque')).toBeVisible()
  await page.getByLabel('Solde final selon la banque (CHF)').fill('875')
  await check('start')
  await button(page, 'Commencer le contrôle').click()

  const gap = page.locator('.statement-gap')
  await expect(gap).toContainText('−125,00')
  await expect(button(page, 'Valider le relevé')).toBeDisabled()

  // By tap, and by keyboard, keeping the focus.
  const baker = page.getByRole('checkbox', { name: /Dubois/ })
  await baker.check()
  await expect(gap).toContainText('−5,00')
  const coffee = page.getByRole('checkbox', { name: /Café/ })
  await coffee.focus()
  await page.keyboard.press('Space')
  await expect(gap).toContainText('+3,50')
  await expect(coffee).toBeFocused()
  await page.keyboard.press('Space')
  await expect(gap).toContainText('−5,00')

  // Search inside, without case nor accents.
  const search = page.getByRole('searchbox', { name: 'Chercher dans le relevé' })
  await search.fill('cafe')
  await expect(page.locator('.statement-item')).toHaveCount(1)
  await search.fill('')
  await check('draft')

  // The ticks are kept.
  await page.reload()
  await expect(baker).toBeChecked()
  await expect(coffee).not.toBeChecked()

  await page.getByRole('button', { name: /^Créer un ajustement de/ }).click()
  await check('adjust')
  await page.getByRole('dialog').getByRole('button', { name: /^Créer un ajustement de/ }).click()
  await expect(gap).toContainText('Aucun écart')
  await expect(page.getByRole('checkbox', { name: /Ajustement de solde/ })).toBeChecked()
  await check('no-gap')
  await button(page, 'Valider le relevé').click()
  await expect(title(page, /^Relevé validé/)).toBeVisible()
  await check('validated')

  // Locked in the list and in the detail.
  await page.goto(`/accounts/${courant}`)
  await expect(page.locator('li.op').filter({ hasText: 'Dubois' })).toContainText('Verrouillée')
  await check('account-locked')
  await page.locator('li.op').filter({ hasText: 'Dubois' }).getByRole('link').click()
  await expect(page.getByText('Verrouillée par un relevé validé')).toBeVisible()
  await expect(button(page, 'Supprimer')).toHaveCount(0)
  await check('detail-locked')

  await page.goto(`/accounts/${courant}/statements`)
  await expect(title(page, 'Contrôler avec la banque')).toBeVisible()
  await check('list')
  await page.getByRole('list', { name: 'Relevés validés' }).getByRole('link').click()
  await button(page, 'Déverrouiller').click()
  await check('unlock')
  await page.getByRole('dialog').getByRole('button', { name: 'Déverrouiller' }).click()
  await expect(button(page, 'Valider le relevé')).toBeVisible()
  await button(page, 'Abandonner ce relevé').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Abandonner ce relevé' }).click()
  await expect(page.getByText('Aucun relevé validé pour ce compte.')).toBeVisible()
  expect((await call<{ statements: unknown[] }>(page, 'GET', `/spaces/${space}/accounts/${courant}/statements`)).statements).toEqual([])
})

test('an account of securities has no check with the bank, but what exists is still undone', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const id = (await account(page, space, 'Courtier', 'CHF', '1000')).id
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { type: 'invest' })
  const link = page.getByRole('link', { name: 'Contrôler avec la banque' })
  const sentence = page.getByText('Un compte de titres ne se contrôle pas avec la banque')

  await page.goto(`/accounts/${id}`)
  await expect(title(page, 'Courtier')).toBeVisible()
  await expect(link).toHaveCount(0)
  await page.goto('/bank/control')
  await expect(title(page, 'Contrôler')).toBeVisible()
  await expect(page.locator('main').getByText('Courtier')).toHaveCount(0)
  await page.goto(`/accounts/${id}/statements`)
  await expect(sentence).toBeVisible()
  await expect(button(page, 'Commencer le contrôle')).toHaveCount(0)

  // One begun before the account was of securities.
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { type: 'current' })
  await call(page, 'POST', `/spaces/${space}/accounts/${id}/statements`, { to_on: day(0), closing: { amount: '900', currency: 'CHF' } })
  await call(page, 'PATCH', `/spaces/${space}/accounts/${id}`, { type: 'invest' })
  await page.goto(`/accounts/${id}`)
  await link.click()
  await page.getByRole('link', { name: 'Reprendre le relevé' }).click()
  await expect(page.locator('.statement-gap')).toContainText('−100,00')
  await expect(page.getByRole('button', { name: /^Créer un ajustement/ })).toHaveCount(0)
  await button(page, 'Abandonner ce relevé').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Abandonner ce relevé' }).click()
  await expect(sentence).toBeVisible()
})

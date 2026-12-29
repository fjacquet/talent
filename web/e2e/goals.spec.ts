// Goals that share an account are divided by the person: no franc counts twice.
import { accessible, account, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const amount = (text: string) => new RegExp(text.replace(/ /g, '\\s').replace(/’/g, '.'))

test('two goals on one account are divided, and what is left is taken in one press', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Livret', 'CHF', '10000', 'savings')
  const add = async (name: string, aside?: string) => {
    await page.goto('/goals/new')
    await page.getByLabel('Nom').fill(name)
    await page.getByLabel(/^Montant à atteindre/).fill('8000')
    if (aside) await page.getByLabel(/^Mis de côté/).fill(aside)
    await button(page, 'Enregistrer').click()
    await expect(page).toHaveURL(/\/budgets$/)
  }
  const row = (name: string) => page.getByRole('link', { name: new RegExp(`^${name}`) })
  const line = page.getByRole('main').getByRole('listitem').filter({ hasText: /^Livret :/ })

  await add('Vacances')
  await expect(row('Vacances')).toContainText('Atteint')
  await expect(line).toBeHidden()

  await add('Voiture', '7000')
  await expect(row('Vacances')).toContainText('À répartir')
  await expect(line).toContainText(amount('reste 3’000,00 CHF'))
  await expect(line).toContainText(amount('solde 10’000,00 CHF, réparti 7’000,00 CHF'))

  await row('Vacances').click()
  await expect(page.getByText(/^Reste à répartir/)).toContainText(amount('3’000,00 CHF'))
  await page.getByRole('button', { name: /^Prendre\s3.000,00\sCHF/ }).focus()
  await page.keyboard.press('Enter')
  await expect(page.getByLabel(/^Mis de côté/)).toHaveValue(/^3.?000/)
  await expect(page.getByLabel(/^Mis de côté/)).toBeFocused()
  await expect(page.getByText(/^Reste à répartir/)).toContainText(amount('0,00 CHF'))
  // No more than the goal lacks: of 3 000 left, 500.
  await page.getByLabel(/^Mis de côté/).fill('')
  await page.getByLabel(/^Montant à atteindre/).fill('500')
  await page.getByRole('button', { name: /^Prendre\s500,00\sCHF/ }).click()
  await expect(page.getByLabel(/^Mis de côté/)).toHaveValue(/^500/)
  await page.getByLabel(/^Montant à atteindre/).fill('8000')
  await page.getByRole('button', { name: /^Prendre\s2.500,00\sCHF/ }).click()
  await expect(page.getByLabel(/^Mis de côté/)).toHaveValue(/^3.?000/)
  await accessible(page, 'goal with what is left')
  await page.setViewportSize({ width: 390, height: 844 })
  await button(page, 'Enregistrer').click()
  await expect(line).toContainText(amount('reste 0,00 CHF'))

  await row('Voiture').click()
  await page.getByLabel(/^Mis de côté/).fill('7300')
  await button(page, 'Enregistrer').click()
  await expect(line).toContainText(amount('il manque 300,00 CHF sur le compte'))
  await expect(page.getByText('Atteint')).toBeHidden()
  await accessible(page, 'goals that share an account')
  await page.setViewportSize({ width: 390, height: 844 })
  if (process.env.TALENT_SHOTS) await page.screenshot({ path: `${process.env.TALENT_SHOTS}/goals.png`, fullPage: true })
})

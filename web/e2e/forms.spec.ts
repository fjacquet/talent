// What a person typed in the budget and goal forms is never lost, nor read in another currency.
import { accessible, account, categories, operation, spaceId, start } from './app'
import { button, expect, test } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

/** A day of the month `back` months ago. */
const monthsAgo = (back: number) => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - back, 1).toLocaleDateString('sv')
}

test('a proposal goes with its accounts and its currency, what was typed stays said', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  await account(page, space, 'Épargne', 'CHF', '1200', 'savings')
  await account(page, space, 'Voyage', 'EUR', '100')
  const c = await categories(page, space)
  for (const back of [1, 2, 3]) {
    await operation(page, space, courant, '-100', 'CHF', { category: c['Alimentation'], date: monthsAgo(back) })
    await operation(page, space, courant, '-60', 'CHF', { category: c['Restaurants'], date: monthsAgo(back) })
  }
  await page.goto('/budgets/new')
  const amount = (n: number) => page.getByRole('group', { name: `Ligne ${n}` }).getByLabel('Montant')
  const said = page.getByRole('status').filter({ hasText: '3 derniers mois' })
  const propose = button(page, 'Proposer d’après les mois passés')
  await propose.click()
  await expect(said).toBeVisible()
  await amount(1).fill('150')

  // Other accounts: the untouched line and the sentence go, the line changed by hand stays.
  await page.getByRole('checkbox', { name: 'Épargne' }).uncheck()
  await expect(said).toBeHidden()
  await expect(amount(1)).toHaveValue('150')
  await expect(amount(2)).toHaveCount(0)
  await propose.click()
  await expect(amount(1)).toHaveValue('150')
  await expect(amount(2)).toHaveValue('60,00')
  await expect(amount(3)).toHaveCount(0)

  // Another currency: nothing converted.
  await page.getByLabel('Devise').selectOption('EUR')
  await expect(said).toBeHidden()
  await expect(amount(2)).toHaveCount(0)
  await expect(amount(1)).toHaveValue('')
  await expect(page.getByText('était 150 CHF')).toBeVisible()
  await accessible(page, 'budget in another currency')

  await page.goto('/goals/new')
  const target = page.getByLabel(/^Montant à atteindre/)
  const chosen = page.getByRole('main').getByLabel('Compte')
  await target.fill('3000')
  await chosen.selectOption({ label: 'Courant (CHF)' })
  await expect(target).toHaveValue('3000')
  await chosen.selectOption({ label: 'Voyage (EUR)' })
  await expect(target).toHaveValue('')
  await expect(page.getByText('était 3000 CHF')).toBeVisible()
  await accessible(page, 'goal in another currency')
})

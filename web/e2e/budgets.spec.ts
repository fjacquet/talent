// A budget made from past months, what its lines count, an excluded line, the warning on the home,
// sharing, and a savings goal.
import { accessible, account, categories, day, member, operation, share, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

const amount = (text: string) => new RegExp(text.replace(/[+.()]/g, '\\$&').replace(/ /g, '\\s').replace(/’/g, '.'))
/** A day of the month `back` months ago. */
const monthsAgo = (back: number) => {
  const d = new Date()
  return new Date(d.getFullYear(), d.getMonth() - back, 1).toLocaleDateString('sv')
}
const shots = process.env.TALENT_SHOTS

test('budget and goal, from the past months to the operations of a line', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '5000')).id
  await account(page, space, 'Épargne', 'CHF', '1200', 'savings')
  const c = await categories(page, space)
  for (const back of [1, 2, 3]) {
    await operation(page, space, courant, '-100', 'CHF', { category: c['Alimentation'], date: monthsAgo(back), payee: 'Marché' })
    await operation(page, space, courant, '-60', 'CHF', { category: c['Restaurants'], date: monthsAgo(back) })
  }
  await operation(page, space, courant, '-90', 'CHF', { category: c['Alimentation'], date: day(), payee: 'Marché' })
  await operation(page, space, courant, '-70', 'CHF', { category: c['Restaurants'], date: day(), payee: 'Brasserie' })
  await operation(page, space, courant, '-15', 'CHF', { category: c['Sport'], date: day() })
  // As the phone shows it: accessible() leaves the width of a computer.
  const shot = async (name: string, width = 390) => {
    await page.setViewportSize({ width, height: 844 })
    if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true })
  }

  // From the home screen: the phone has no tab for budgets.
  await page.goto('/')
  await expect(page.getByRole('navigation').getByRole('link', { name: 'Budgets' })).toBeHidden()
  await page.getByRole('main').getByRole('link', { name: 'Budgets' }).click()
  await expect(title(page, 'Budgets')).toBeVisible()
  await page.getByRole('link', { name: 'Nouveau budget' }).click()
  await page.getByLabel('Nom').fill('Ménage')
  await page.getByRole('checkbox', { name: 'Épargne' }).uncheck()
  await button(page, 'Proposer d’après les mois passés').click()
  await expect(page.getByRole('status').filter({ hasText: '3 derniers mois' })).toBeVisible()
  await expect(page.getByRole('group', { name: 'Ligne 1' }).getByLabel('Montant')).toHaveValue('100,00')
  await accessible(page, 'new budget')
  await shot('new-budget')
  await button(page, 'Créer le budget').click()

  const budget = page.getByRole('region', { name: 'Ménage' })
  const line = (name: string) => budget.getByRole('link', { name: new RegExp(`^${name}`) })
  await expect(line('Alimentation')).toContainText(amount('90,00 CHF / 100,00 CHF'))
  await expect(line('Restaurants')).toContainText('Dépassé de')
  await expect(line('Hors budget')).toContainText(amount('15,00 CHF'))
  await accessible(page, 'budgets')

  // A line opens what it counts.
  await line('Alimentation').click()
  await expect(title(page, 'Toutes les opérations')).toBeVisible()
  await expect(page.locator('.summary')).toContainText('1 opération')
  await expect(page.locator('.summary')).toContainText(amount('−90,00 CHF'))
  await expect(page.getByRole('button', { name: 'Retirer le filtre : Ligne de budget' })).toBeVisible()

  // Out of reports and budgets, from the detail of the operation.
  await page.getByRole('link', { name: /Marché/ }).first().click()
  await page.getByText('Plus de détails').click()
  await page.getByLabel('Période de budget').selectOption({ label: 'Hors des rapports et des budgets' })
  await expect(page.getByRole('list', { name: 'Catégorie' })).toContainText('Hors rapports et budgets')
  await accessible(page, 'operation options')
  await page.goto('/budgets')
  await expect(line('Alimentation')).toContainText(amount('0,00 CHF / 100,00 CHF'))

  await page.getByRole('link', { name: 'Nouvel objectif' }).click()
  await page.getByLabel('Nom').fill('Vacances')
  await page.getByLabel(/^Montant à atteindre/).fill('3000')
  const due = new Date()
  await page.getByLabel('Pour le').fill(new Date(due.getFullYear(), due.getMonth() + 6, due.getDate()).toLocaleDateString('sv'))
  await accessible(page, 'new goal')
  await button(page, 'Enregistrer').click()
  await expect(page.getByRole('link', { name: /^Vacances/ })).toContainText(amount('300,00 CHF par mois, sur 6 mois'))
  await shot('budgets')

  // The warning of the home screen.
  await page.goto('/')
  await expect(page.getByRole('link', { name: /Restaurants : dépassé/ })).toBeVisible()
  await accessible(page, 'home with a warning')
  await shot('home')

  // Shared with who reads the account, and gone with the right.
  const other = await member(page, server, browser)
  await share(page, space, courant, other.id, 'read')
  await page.goto('/budgets')
  await page.getByRole('link', { name: 'Modifier : Ménage' }).click()
  await page.getByRole('checkbox', { name: 'Noé' }).click()
  await expect(page.getByRole('checkbox', { name: 'Noé' })).toBeChecked()
  await expect(page.getByRole('status').filter({ hasText: 'Enregistré' })).toBeVisible()
  await accessible(page, 'budget')
  await shot('budget-edit')
  await other.page.goto('/budgets')
  await expect(other.page.getByRole('region', { name: 'Ménage' })).toBeVisible()
  await share(page, space, courant, other.id, 'balance')
  await other.page.reload()
  await expect(other.page.getByText('Aucun budget.')).toBeVisible()
  await other.context.close()

  // On a computer, its own entry.
  await page.setViewportSize({ width: 1280, height: 844 })
  await page.goto('/')
  await page.getByRole('navigation').getByRole('link', { name: 'Budgets' }).click()
  await expect(title(page, 'Budgets')).toBeVisible()
  await shot('budgets-wide', 1280)
  await page.emulateMedia({ colorScheme: 'dark' })
  await shot('budgets-dark')
})

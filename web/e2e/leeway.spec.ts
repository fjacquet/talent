// What is left to spend until the next income, on the home page, and the calculation behind it.
import { accessible, account, call, day, operation, spaceId, start } from './app'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('what is left until the next income, and why', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
  await operation(page, space, courant, '-200', 'CHF', { payee: 'Loyer', date: day(3) })
  await operation(page, space, courant, '4000', 'CHF', { payee: 'Salaire', date: day(10) })
  const money = (amount: string) => ({ amount, currency: 'CHF' })
  await call(page, 'POST', `/spaces/${space}/goals`, { name: 'Vacances', account_id: courant, target: money('900'), set_aside: money('100') })

  await page.goto('/')
  const card = page.getByRole('link', { name: /Reste à vivre jusqu.au / })
  await expect(card).toContainText(/700,00\sCHF/)
  await expect(card).toContainText(/70,00\sCHF par jour/)
  await card.click()

  await expect(title(page, 'Reste à vivre')).toBeVisible()
  const main = page.getByRole('main')
  await expect(main.getByRole('listitem')).toHaveText([
    /Solde : Courant.*1.000,00/,
    /Prévu : Loyer.*−200,00/,
    /Mis de côté : Vacances.*−100,00/,
  ])
  await expect(main.locator('.total')).toContainText(/700,00\sCHF/)
  await accessible(page, 'leeway')
  await main.getByRole('link', { name: /Prévu : Loyer/ }).click()
  await expect(title(page, 'Loyer')).toBeVisible()
})

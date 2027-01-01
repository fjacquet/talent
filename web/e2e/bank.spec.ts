// The two lists of the bank area: what is left to check and to link, only on accounts one may change.
import { accessible, account, call, member, share, spaceId, start } from './app'
import { camt, iban } from './bank-files'
import { expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', viewport: { width: 390, height: 844 } })

test('the bank area leads to what is left to check', async ({ page, server, browser, authenticator: _ }) => {
  test.slow()
  await start(page, server)
  const space = await spaceId(page)
  await account(page, space, 'Espèces')
  const courant = (
    await call(page, 'POST', `/spaces/${space}/accounts`, {
      name: 'Courant', type: 'current', currency: 'CHF', iban,
      opening_balance: { amount: '1000', currency: 'CHF' }, opening_date: '2020-01-01',
    })
  ).id
  // A line of the last day of last month, then detached: a month to check and a line to link.
  const file = camt('file', iban, [[new Date().getDate(), '-49.50', 'Epicerie du Coin']])
  await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64') })
  const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
  await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
  const { operations } = await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations?account=${courant}`)
  await call(page, 'POST', `/spaces/${space}/operations/${operations[0].id}/detach`, { version: operations[0].version })

  await page.goto('/areas/bank')
  await page.getByRole('link', { name: 'Contrôler', exact: true }).last().click()
  await expect(title(page, 'Contrôler')).toBeVisible()
  const rows = page.locator('.account-link')
  // The one that waits comes first.
  await expect(rows).toHaveText([/Courant.*n’est pas contrôlé/, /Espèces/])
  // A name that nothing follows is in sight too.
  await expect(rows.last().locator('.name')).toBeVisible()
  await accessible(page, 'bank control')
  await page.setViewportSize({ width: 390, height: 844 })
  await rows.first().click()
  await expect(page).toHaveURL(new RegExp(`/accounts/${courant}/statements`))
  await page.goto('/bank/lines')
  await expect(rows).toHaveText([/Courant.*1 ligne/])
  await accessible(page, 'bank lines')
  await page.setViewportSize({ width: 390, height: 844 })
  await rows.first().click()
  await expect(page).toHaveURL(new RegExp(`/accounts/${courant}/lines`))

  // A balance alone, or reading alone: in neither list. The right to change brings it in.
  const noe = await member(page, server, browser)
  for (const level of ['balance', 'read']) {
    await share(page, space, courant, noe.id, level)
    await noe.page.goto('/bank/control')
    await expect(noe.page.getByText('Aucun compte à contrôler.')).toBeVisible()
    await noe.page.goto('/bank/lines')
    await expect(noe.page.getByText('Aucune ligne de la banque à relier.')).toBeVisible()
    await expect(noe.page.locator('.page-body')).not.toContainText('Courant')
  }
  await share(page, space, courant, noe.id, 'edit')
  await noe.page.goto('/bank/control')
  await expect(noe.page.locator('.account-link')).toHaveText([/Courant/])
  await noe.page.goto('/bank/lines')
  await expect(noe.page.locator('.account-link')).toHaveText([/Courant/])
  await noe.context.close()
})

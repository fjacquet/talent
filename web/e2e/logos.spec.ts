// The screen of the sites and logos. The server of the tests reaches no web site, so the search itself is
// played here (internal/httpapi/logosearch_test.go runs it); only the empty one is the server's.
import { join } from 'node:path'
import { accessible, account, drawnPng, operation, spaceId, start } from './app'
import { button, expect, test, title } from './fixtures'

test.use({ locale: 'fr-CH', serviceWorkers: 'block' })

test('sites and logos', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  const space = await spaceId(page)
  const { id } = await account(page, space, 'Courant')
  // Without a category, a name is looked up only if the list knows it: nothing leaves.
  await operation(page, space, id, '-5', 'CHF', { payee: 'Zorblat Quimper' })
  await page.goto('/settings/categories')
  // The menu has a link of the same name.
  await page.locator('a.link-row', { hasText: 'Sites et logos' }).click()
  await expect(title(page, 'Sites et logos')).toBeVisible()
  await expect(page.getByText('Le serveur visitera les sites trouvés. Aucun nom n’est envoyé ailleurs.')).toBeVisible()
  await button(page, 'Chercher les sites et logos').click()
  await expect(page.getByText('Aucun nom à chercher.')).toBeVisible()

  const items = Array.from({ length: 130 }, (_, i) => ({
    id: `00000000-0000-7000-8000-${String(i).padStart(12, '0')}`,
    name: `Enseigne ${i + 1}`,
    site: `www.enseigne-${i + 1}.example`,
    sure: i < 2,
    operations: 130 - i,
  }))
  let view = { state: 'running', total: 140, done: 20, items: items.slice(0, 1) }
  const sent: unknown[] = []
  const picture = drawnPng(64, 64, [40, 110, 200])
  await page.route('**/logos/search**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path.endsWith('/image')) return route.fulfill({ body: picture, contentType: 'image/png' })
    if (path.endsWith('/apply')) {
      const body = request.postDataJSON() as { apply: string[]; refuse: string[] }
      sent.push(body)
      view = { ...view, items: view.items.filter((p) => !body.apply.includes(p.id) && !body.refuse.includes(p.id)) }
      return route.fulfill({ json: { applied: body.apply.length, refused: body.refuse.length } })
    }
    if (request.method() === 'PUT') {
      const { site } = request.postDataJSON() as { site: string }
      const found = { ...view.items.find((p) => path.endsWith(p.id))!, site, sure: true }
      view = { ...view, items: view.items.map((p) => (p.id === found.id ? found : p)) }
      return route.fulfill({ json: found })
    }
    if (request.method() === 'DELETE') {
      view = { ...view, state: 'stopped' }
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({ status: request.method() === 'POST' ? 202 : 200, json: view })
  })
  await button(page, 'Chercher les sites et logos').click()
  await expect(page.getByText('20 sur 140 noms')).toBeVisible()
  view = { ...view, done: 60, items }
  await expect(page.getByText('60 sur 140 noms')).toBeVisible()
  await button(page, 'Arrêter').click()
  await expect(page.getByText('Recherche arrêtée. Propositions : 130')).toBeVisible()

  // Sure ones ticked, guesses not; sixty a page.
  const grid = page.getByRole('list', { name: 'Propositions' })
  await expect(grid.getByRole('listitem')).toHaveCount(60)
  await expect(grid.getByRole('checkbox', { name: /Enseigne 1 / })).toBeChecked()
  await expect(grid.getByRole('checkbox', { name: /Enseigne 3 / })).not.toBeChecked()
  await expect(grid.getByRole('listitem').nth(2)).toContainText('à vérifier')
  await grid.getByRole('checkbox', { name: /Enseigne 3 / }).check()
  await grid.getByRole('button', { name: 'Changer l’adresse : Enseigne 4', exact: true }).click()
  await page.getByRole('dialog').getByLabel('Adresse du site').fill('www.autre.example')
  await page.getByRole('dialog').getByRole('button', { name: 'Chercher le logo' }).click()
  await expect(grid.getByRole('checkbox', { name: /Enseigne 4 .*autre/ })).toBeChecked()
  await accessible(page, 'sites and logos')
  const shots = process.env.TALENT_SHOTS
  if (shots) {
    for (const colorScheme of ['light', 'dark'] as const) {
      for (const [device, width] of [['phone', 390], ['computer', 1280]] as const) {
        await page.emulateMedia({ colorScheme })
        await page.setViewportSize({ width, height: 844 })
        await page.evaluate(() => scrollTo(0, 0))
        await page.screenshot({ path: join(shots, `logos-${device}-${colorScheme}.png`) })
      }
    }
    await page.emulateMedia({ colorScheme: 'light' })
  }

  await button(page, 'Suivant').click()
  await expect(page.getByText('Page 2 sur 3')).toBeVisible()
  await button(page, 'Précédent').click()
  await grid.getByRole('button', { name: 'Ne plus proposer : Enseigne 2', exact: true }).click()
  await expect(grid.getByRole('checkbox', { name: /Enseigne 2 / })).toHaveCount(0)
  await button(page, 'Appliquer la sélection (3)').click()
  await expect(page.getByText('Noms mis à jour : 3')).toBeVisible()
  expect(sent).toEqual([
    { apply: [], refuse: [items[1].id] },
    { apply: [items[0].id, items[2].id, items[3].id], refuse: [] },
  ])
})

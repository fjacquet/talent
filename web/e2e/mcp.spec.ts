// The personal tokens of /mcp in the settings, with the real server.
import { accessible, start } from './app'
import { button, expect, test, title, withMCP } from './fixtures'

test.use({ locale: 'fr-CH' })

test('off: no token card', async ({ page, server, authenticator: _ }) => {
  await start(page, server)
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await expect(page.getByRole('list', { name: 'Clés d’accès' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Assistant IA (MCP)' })).toHaveCount(0)
})

withMCP('a token is created, used and removed', async ({ page, server, request, authenticator: _ }) => {
  await start(page, server)
  // The key was verified an hour ago: creating a token asks for it again.
  server.sql("UPDATE talent.session SET verified_at = now() - interval '1 hour'")
  await page.getByRole('link', { name: 'Réglages', exact: true }).click()
  await expect(title(page, 'Réglages')).toBeVisible()
  await expect(page.getByText('montants compris, partent chez le service d’IA')).toBeVisible()

  await button(page, 'Créer un jeton').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Nom du jeton').fill('ordinateur')
  await button(page, 'Créer').click()
  const command = await dialog.locator('.command').innerText()
  expect(command).toContain(`claude mcp add --transport http --scope user talent ${server.origin}/mcp --header "Authorization: Bearer talent_mcp_`)
  await accessible(page, 'token shown')

  const token = /Bearer (talent_mcp_[\w-]+)/.exec(command)![1]
  const ask = () =>
    request.post('/mcp', {
      headers: { Authorization: `Bearer ${token}`, Accept: 'application/json, text/event-stream' },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'accounts', arguments: {} } },
    })
  expect((await ask()).status()).toBe(200)

  await button(page, 'J’ai copié, fermer').click()
  const rows = page.getByRole('list', { name: 'Assistant IA (MCP)' }).getByRole('listitem')
  await expect(rows).toHaveText([/ordinateur/])
  await expect(page.locator('body')).not.toContainText(token)
  await accessible(page, 'settings with a token')

  await rows.getByRole('button', { name: 'Retirer : ordinateur' }).click()
  await button(page, 'Retirer le jeton').click()
  await expect(rows).toHaveCount(0)
  expect((await ask()).status()).toBe(401)
})

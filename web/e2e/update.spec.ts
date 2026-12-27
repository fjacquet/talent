// An update taken in one window leaves the others as they are. The built files, served as they are, then
// with another version of the service worker; no server of Talent behind them.
import { expect, test } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const dist = fileURLToPath(new URL('../dist', import.meta.url))
const types: Record<string, string> = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.svg': 'image/svg+xml' }

test('« Mettre à jour » reloads the window where it was pressed only', async ({ browser }) => {
  let version = 1
  const server = createServer(async (request, response) => {
    const path = new URL(request.url!, 'http://x').pathname
    if (path.startsWith('/api/')) {
      const signedOut = path === '/api/v1/me'
      response.writeHead(signedOut ? 401 : 200, { 'Content-Type': signedOut ? 'application/problem+json' : 'application/json' })
      return response.end(signedOut ? '{"status":401,"code":"unauthenticated"}' : '{"people":[]}')
    }
    const file = await readFile(join(dist, path)).catch(() => undefined)
    const body = file ?? (await readFile(join(dist, 'index.html')))
    response.writeHead(200, { 'Content-Type': types[file ? extname(path) : '.html'] ?? 'application/octet-stream', 'Cache-Control': 'no-store' })
    response.end(path === '/sw.js' ? `${body}\n// ${version}` : body)
  })
  await new Promise<void>((resolve) => server.listen(0, resolve))
  const context = await browser.newContext({ baseURL: `http://localhost:${(server.address() as { port: number }).port}`, locale: 'fr-CH' })
  try {
    const first = await context.newPage()
    await first.goto('/')
    await first.evaluate(() => navigator.serviceWorker.ready)
    await first.reload()
    const second = await context.newPage()
    await second.goto('/')
    await second.getByRole('button', { name: 'Utiliser un code de secours' }).click()
    await second.getByLabel('Code de secours').fill('ABCD-EFGH')

    version = 2
    await first.evaluate(async () => (await navigator.serviceWorker.getRegistration())!.update())
    const update = (page: typeof first) => page.getByRole('button', { name: 'Mettre à jour' })
    await expect(update(second)).toBeVisible()
    const reloaded = first.waitForEvent('load')
    await update(first).click()
    await reloaded
    // The time for the other window to be told of its new worker.
    await second.waitForTimeout(1500)
    await expect(second.getByLabel('Code de secours')).toHaveValue('ABCD-EFGH')
  } finally {
    await context.close()
    server.close()
  }
})

import { expect, test } from '@playwright/test'

test.use({ locale: 'fr-CH' })

const heading = (name: string) => ({ name, level: 1 })

test('opens in French, switches to English', async ({ page }) => {
  await page.goto('/')
  await expect(page.locator('html')).toHaveAttribute('lang', 'fr')
  await expect(page.getByRole('heading', heading('Budget familial'))).toBeVisible()

  await page.getByLabel('Langue').selectOption('en')
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.getByRole('heading', heading('Family budget'))).toBeVisible()

  await page.reload()
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.getByRole('heading', heading('Family budget'))).toBeVisible()
})

test('works offline after first load', async ({ page, context }) => {
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await context.setOffline(true)
  await page.reload()
  await expect(page.getByRole('heading', heading('Budget familial'))).toBeVisible()
})

test('no third-party request', async ({ page, context, baseURL }) => {
  const urls: string[] = []
  context.on('request', (request) => urls.push(request.url()))
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await page.waitForLoadState('networkidle')
  expect(urls.length).toBeGreaterThan(0)
  expect(urls.filter((url) => new URL(url).origin !== baseURL)).toEqual([])
})

test('no CSP violation', async ({ page }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    // Without a session the profile is refused, which the browser logs as a failed resource.
    if (message.type() === 'error' && !message.text().includes('status of 401')) errors.push(message.text())
  })
  await page.goto('/operations')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await expect(page.getByRole('heading', heading('Budget familial'))).toBeVisible()
  await page.waitForLoadState('networkidle')
  expect(errors).toEqual([])
})

test('works with storage blocked', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', {
      get: () => {
        throw new DOMException('blocked', 'SecurityError')
      },
    })
  })
  await page.goto('/')
  await expect(page.getByRole('heading', heading('Budget familial'))).toBeVisible()
  await page.getByLabel('Langue').selectOption('en')
  await expect(page.getByRole('heading', heading('Family budget'))).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
})

// The server of these tests cannot reach its database: it says so, rather than that it broke.
test('an unreachable database is said to be unavailable', async ({ request }) => {
  const answer = await request.get('/api/v1/me', { headers: { Cookie: 'talent=x' } })
  expect(answer.status()).toBe(503)
  expect(await answer.json()).toMatchObject({ code: 'unavailable' })
})

test.describe('a language that does not arrive', () => {
  // The service worker would have it.
  test.use({ serviceWorkers: 'block' })

  test('is said, at the opening and when chosen', async ({ page }) => {
    await page.route(/\/assets\/en-.*\.js$/, (route) => route.abort())
    await page.goto('/')
    await page.getByLabel('Langue').selectOption('en')
    await expect(page.getByRole('alert')).toHaveText('Cela demande le réseau.')
    await expect(page.locator('html')).toHaveAttribute('lang', 'fr')

    await page.route(/\/assets\/fr-.*\.js$/, (route) => route.abort())
    await page.reload()
    await expect(page.getByText('Talent n’a pas pu s’ouvrir. Vérifiez le réseau, puis rechargez la page.')).toBeVisible()
  })
})

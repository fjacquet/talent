// A signed-in person with books, entered through the API as the screens of this jalon cannot all do it yet.
import AxeBuilder from '@axe-core/playwright'
import { crc32, deflateSync } from 'node:zlib'
import { expect, openApp, register, type Server } from './fixtures'
import type { Page } from '@playwright/test'

export async function start(page: Page, server: Server) {
  await register(page, server)
  await openApp(page)
}

export async function call<T = { id: string }>(page: Page, method: string, path: string, data?: unknown): Promise<T> {
  const response = await page.request.fetch(`/api/v1${path}`, { method, data })
  expect(response.ok(), `${method} ${path}: ${response.status()} ${await response.text()}`).toBe(true)
  return response.status() === 204 ? (undefined as T) : response.json()
}

export const spaceId = async (page: Page): Promise<string> =>
  (await call<{ spaces: { id: string }[] }>(page, 'GET', '/me')).spaces[0].id

const day = (offset = 0) => {
  const d = new Date()
  d.setDate(d.getDate() + offset)
  return d.toLocaleDateString('sv')
}
export { day }

export const account = (page: Page, space: string, name: string, currency = 'CHF', opening = '0', type = 'current') =>
  call(page, 'POST', `/spaces/${space}/accounts`, {
    name,
    type,
    currency,
    opening_balance: { amount: opening, currency },
    opening_date: '2020-01-01',
  })

export const categories = async (page: Page, space: string) =>
  Object.fromEntries(
    (await call<{ categories: { id: string; name: string }[] }>(page, 'GET', `/spaces/${space}/categories`)).categories.map((c) => [c.name, c.id]),
  )

export function operation(
  page: Page,
  space: string,
  account_id: string,
  amount: string,
  currency: string,
  more: { payee?: string; category?: string; date?: string } = {},
) {
  const money = { amount, currency }
  return call<{ id: string; version: number; payee_id?: string }>(page, 'POST', `/spaces/${space}/operations`, {
    id: crypto.randomUUID(),
    account_id,
    amount: money,
    operated_on: more.date ?? day(),
    payee: more.payee ?? '',
    splits: [{ category_id: more.category ?? null, amount: money }],
  })
}

/** A plain drawn picture: a disc on a transparent ground. */
export function drawnPng(width: number, height: number, [r, g, b]: [number, number, number]): Buffer {
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type), data])
    const out = Buffer.alloc(body.length + 8)
    out.writeUInt32BE(data.length)
    body.copy(out, 4)
    out.writeUInt32BE(crc32(body), body.length + 4)
    return out
  }
  const header = Buffer.alloc(13)
  header.writeUInt32BE(width)
  header.writeUInt32BE(height, 4)
  header.set([8, 6, 0, 0, 0], 8)
  const radius = Math.min(width, height) * 0.42
  const rows = Buffer.alloc(height * (1 + width * 4))
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const d = Math.hypot(x - width / 2, y - height / 2)
      if (d < radius && d > radius * 0.35) rows.set([r, g, b, 255], y * (1 + width * 4) + 1 + x * 4)
    }
  }
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', header),
    chunk('IDAT', deflateSync(rows)),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

/** No violation of axe and no sideways scroll, light and dark, on a phone and on a computer. */
export async function accessible(page: Page, screen: string) {
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const width of [390, 1280]) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 844 })
      // React Aria's announcer keeps an unnamed image for a few seconds after a pending button.
      const { violations } = await new AxeBuilder({ page }).exclude('[data-live-announcer]').analyze()
      const found = violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
      expect(found, `${screen} ${colorScheme} ${width}`).toEqual([])
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
      expect(overflow, `${screen} ${width} scrolls sideways`).toBeLessThanOrEqual(0)
    }
  }
  await page.emulateMedia({ colorScheme: 'light' })
}

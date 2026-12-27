import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'

const rows = vi.hoisted(() => new Map<string, Record<string, unknown>>())
vi.mock('./db', () => ({
  installed: () => true,
  all: async () => [...rows.values()],
  remove: async (_: string, key: string) => void rows.delete(key),
  transaction: async (_: string, __: string, work: (s: object) => { result: unknown } | void) => {
    const reads: { result: unknown; onsuccess?: () => void }[] = []
    const request = work({
      get: (key: string) => reads[reads.push({ result: rows.get(key) }) - 1],
      put: (value: { key: string }) => void rows.set(value.key, value),
      clear: () => rows.clear(),
    })
    for (let i = 0; i < reads.length; i++) reads[i].onsuccess?.()
    return request ? request.result : undefined
  },
}))
vi.mock('./queue', () => ({ sentBefore: async () => [], confirmSent: async () => {}, forgetSent: async () => {} }))

/** Each GET waits until the test answers it. */
const gets = vi.hoisted(() => [] as ((date: string, name?: string, error?: unknown) => void)[])
vi.mock('../api/client', async (actual) => ({
  ...(await actual<typeof import('../api/client')>()),
  api: {
    GET: () =>
      new Promise((resolve, reject) =>
        gets.push((date, name, error) =>
          error
            ? reject(error)
            : resolve({ data: { user: 'u', name }, response: new Response(null, { headers: { Date: date, ETag: '"1"' } }) }),
        ),
      ),
  },
}))

const { copyOf, expire, forget, refresh, renew } = await import('./copy')

const me = { id: 'u', spaces: [{ id: 's' }] } as never
const asked = (n: number) => vi.waitFor(() => expect(gets).toHaveLength(n))
const names = async () => ((await copyOf('u', 's'))?.data as unknown as { name: string } | undefined)?.name
const later = 'Sun, 27 Dec 2026 10:00:00 GMT'
const earlier = 'Sun, 27 Dec 2026 09:00:00 GMT'

beforeEach(() => {
  rows.clear()
  gets.length = 0
})

describe('the copy', () => {
  it('is never replaced by an older answer of the server', async () => {
    for (const [date, name] of [[later, 'new'], [earlier, 'old']]) {
      const done = refresh(me, 's')
      await asked(gets.length + 1)
      gets.at(-1)!(date, name)
      await done
    }
    expect(await names()).toBe('new')
  })

  it('asked before a sign-out is not kept after it, and the next one is, whatever the clock says', async () => {
    const before = refresh(me, 's')
    await asked(1)
    await forget()
    gets[0](later, 'before')
    await before
    expect(await names()).toBeUndefined()
    vi.setSystemTime(new Date('2020-01-01'))
    const after = refresh(me, 's')
    await asked(2)
    gets[1](later, 'after')
    await after
    expect(await names()).toBe('after')
    vi.useRealTimers()
  })

  it('is asked one at a time, and once more for what was written meanwhile', async () => {
    const all = [renew(me, 's', true), renew(me, 's', true), renew(me, 's', true)]
    await asked(1)
    gets[0](earlier, '1')
    await asked(2)
    gets[1](later, '2')
    await Promise.all(all)
    expect(gets).toHaveLength(2)
    expect(await names()).toBe('2')
  })

  it('stays when the 404 is not the server’s, as a proxy gives during a deployment', async () => {
    const first = refresh(me, 's')
    await asked(1)
    gets[0](later, 'mine')
    await first
    const lost = refresh(me, 's')
    await asked(2)
    gets[1]('', undefined, new ApiError(404, 'bad_answer'))
    await lost
    expect(await names()).toBe('mine')
  })

  it('is erased after thirty days without contact, not only hidden', async () => {
    const day = 24 * 60 * 60 * 1000
    rows.set('u/s', { key: 'u/s', space: 's', at: Date.now() - 29 * day, me })
    rows.set('u/t', { key: 'u/t', space: 't', at: Date.now() - 31 * day, me })
    await expire()
    expect([...rows.keys()]).toEqual(['u/s'])
  })

  it('goes at once when the family is no longer one’s own', async () => {
    const first = refresh(me, 's')
    await asked(1)
    gets[0](later, 'mine')
    await first
    const gone = refresh(me, 's')
    await asked(2)
    gets[1]('', undefined, new ApiError(404, 'not_found'))
    await gone
    expect(await names()).toBeUndefined()
  })
})

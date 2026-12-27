import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'

// The two stores in memory: what is tested is the order of the writings, not IndexedDB.
const rows = vi.hoisted(() => new Map<string, Record<string, unknown>>())
vi.mock('./db', () => ({
  all: async () => [...rows.values()].sort((a, b) => String(a.id).localeCompare(String(b.id))),
  put: async (_: string, value: { id: string }) => void rows.set(value.id, value),
  remove: async (_: string, id: string) => void rows.delete(id),
  change: async (_: string, id: string, next: (current: unknown) => object | null | undefined) => {
    const value = next(rows.get(id))
    if (value === null) rows.delete(id)
    else if (value) rows.set(id, value as Record<string, unknown>)
  },
  transaction: async (_: string, __: string, work: (s: object) => { result: unknown }) => work({ get: (id: string) => ({ result: rows.get(id) }) }).result,
}))

/** Each POST waits until the test answers it. */
const posts = vi.hoisted(() => [] as { id: string; amount: string; answer: (error?: unknown) => void }[])
vi.mock('../api/client', async (actual) => ({
  ...(await actual<typeof import('../api/client')>()),
  api: {
    POST: (_: string, { body }: { body: { id: string; amount: { amount: string } } }) =>
      new Promise((resolve, reject) =>
        posts.push({ id: body.id, amount: body.amount.amount, answer: (error) => (error ? reject(error) : resolve({ data: body })) }),
      ),
  },
}))

const { enter, erase, flush } = await import('./queue')

const input = (id: string, amount: string) => ({ id, account_id: 'a', amount: { amount, currency: 'CHF' } })
const keep = (id: string, amount: string) => rows.set(id, { id, user: 'u', space: 's', rev: 1, input: input(id, amount) })
const sending = (n = 1) => vi.waitFor(() => expect(posts).toHaveLength(n))
const refused = new ApiError(422, 'invalid_amount')

beforeEach(() => {
  rows.clear()
  posts.length = 0
})

describe('an entry being sent', () => {
  it('cannot be erased, and does not come back once erased', async () => {
    keep('1', '-9')
    const done = flush('u')
    await sending()
    expect(await erase('1')).toBe(false)
    posts[0].answer()
    await done
    expect(rows.get('1')).toMatchObject({ sent: true })
  })

  it('erased before the answer of a send that had no lock, stays erased', async () => {
    keep('1', '-9')
    const done = flush('u')
    await sending()
    rows.delete('1')
    posts[0].answer()
    await done
    expect(rows.has('1')).toBe(false)
  })

  it('never writes an older revision over a newer one, sent or refused', async () => {
    for (const answer of [undefined, refused]) {
      rows.clear()
      posts.length = 0
      keep('1', '-9')
      const done = flush('u')
      await sending()
      rows.set('1', { ...rows.get('1')!, rev: 2, input: input('1', '-10') })
      posts[0].answer(answer)
      await done
      expect(rows.get('1')).toMatchObject({ rev: 2, input: { amount: { amount: '-10' } } })
      expect(rows.get('1')).not.toHaveProperty('sent')
      expect(rows.get('1')).not.toHaveProperty('refused')
    }
  })

  it('is corrected only after the answer: a saved first version is said, not overwritten', async () => {
    keep('1', '-9')
    const first = flush('u')
    await sending()
    const corrected = enter('u', 's', input('1', '-10'), { id: '1', rev: 1 })
    posts[0].answer()
    await first
    await sending(2)
    expect(posts[1].amount).toBe('-10')
    posts[1].answer(new ApiError(409, 'id_reused'))
    await expect(corrected).rejects.toMatchObject({ code: 'id_reused' })
  })
})

describe('a waiting entry corrected twice from the same form', () => {
  // The form holds one object for as long as it is open.
  const twice = async (second?: unknown) => {
    keep('1', '-9')
    const correcting = { id: '1', rev: 1 }
    const first = enter('u', 's', input('1', '-10'), correcting)
    await sending()
    posts[0].answer(refused)
    await expect(first).rejects.toBe(refused)
    const next = enter('u', 's', input('1', '-11'), correcting)
    await sending(2)
    posts[1].answer(second)
    return next
  }

  it('leaves nothing waiting once the second is accepted', async () => {
    await twice()
    expect(rows.get('1')).toMatchObject({ sent: true, input: { amount: { amount: '-11' } } })
    expect(rows.get('1')).not.toHaveProperty('refused')
  })

  it('keeps the second when it cannot be sent', async () => {
    expect(await twice(new ApiError(0, 'offline'))).toBeUndefined()
    expect(rows.get('1')).toMatchObject({ input: { amount: { amount: '-11' } } })
    expect(rows.get('1')).not.toHaveProperty('refused')
  })
})

describe('an entry that the server fails on', () => {
  it('lets the others pass after three failures, until the next opening', async () => {
    keep('1', '-9')
    keep('2', '-2')
    const broken = new ApiError(500, 'internal')
    for (let n = 1; n <= 3; n++) {
      const done = flush('u')
      await sending(n)
      posts[n - 1].answer(broken)
      if (n === 3) {
        await sending(4)
        posts[3].answer()
      }
      await done
    }
    expect(posts.map((p) => p.id)).toEqual(['1', '1', '1', '2'])
    await flush('u')
    expect(posts).toHaveLength(4)
  })
})

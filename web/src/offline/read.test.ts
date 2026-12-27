import { describe, expect, it } from 'vitest'
import { answer, fresh, type Stored } from './read'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const operation = (id: string, amount: string, more: object = {}, line: object = {}) => ({
  id,
  account_id: 'a',
  amount: chf(amount),
  operated_on: '2026-02-01',
  state: 'posted',
  splits: [{ id: `${id}l`, kind: 'category', category_id: 'food', amount: chf(amount), refund: false, ...line }],
  ...more,
})
const copy = {
  key: 'u/s',
  space: 's',
  at: 0,
  data: {
    accounts: [],
    totals: [],
    categories: [
      { id: 'food', name: 'Food', sense: 'expense' },
      { id: 'bread', name: 'Bread', sense: 'expense', parent_id: 'food' },
    ],
    payees: [{ id: 'p', name: 'Épicerie', refund: false }],
    operations: [
      operation('4', '-3.00', { payee: 'Épicerie', operated_on: '2026-03-02' }),
      operation('3', '1.00', {}, { refund: true }),
      operation('2', '-2.00', {}, { category_id: 'bread' }),
      operation('1', '50.00', { state: 'planned' }, { category_id: undefined }),
    ],
  },
} as unknown as Stored
const read = (path: string) => {
  const url = new URL(path, 'http://x')
  return answer(copy, url.pathname, url.searchParams) as never as {
    operations: { id: string }[]
    count: number
    totals: object[]
    next_cursor?: string
  }
}

describe('a copy', () => {
  it('lists, filters and adds up like the server', () => {
    expect(read('/spaces/s/operations?limit=2')).toMatchObject({ count: 4, totals: [chf('-4.00')], next_cursor: '3' })
    expect(read('/spaces/s/operations?limit=2&cursor=3').operations.map((o) => o.id)).toEqual(['2', '1'])
    expect(read('/spaces/s/operations?text=epic').count).toBe(1)
    expect(read('/spaces/s/operations?category=food&subcategories=true')).toMatchObject({ count: 3, totals: [chf('-4.00')] })
    expect(read('/spaces/s/operations?category=none').count).toBe(1)
    expect(read('/spaces/s/summary?from=2026-02-01&to=2026-02-28')).toEqual({ currencies: [{ spent: chf('1.00'), received: chf('0.00') }] })
  })
  it('does not give the time of the last backup again', () => {
    const me = { id: 'u', spaces: [{ id: 's', name: 'Home', role: 'admin', last_backup_at: '2026-03-02T10:00:00Z' }] }
    const kept = { ...copy, me } as unknown as Stored
    expect(answer(kept, '/me', new URLSearchParams())).toEqual({ id: 'u', spaces: [{ id: 's', name: 'Home', role: 'admin' }] })
  })
  it('leaves excluded lines out of the summary', () => {
    const excluded = { ...copy, data: { ...copy.data, operations: [operation('5', '-9.00', {}, { excluded: true })] } } as unknown as Stored
    expect(answer(excluded, '/spaces/s/summary', new URLSearchParams())).toEqual({ currencies: [] })
  })

  it('counts the money of a movement of securities neither as spent nor as received', () => {
    const bought = operation('5', '-90.00', {}, { kind: 'trade', category_id: undefined })
    const held = { ...copy, data: { ...copy.data, operations: [...copy.data.operations, bought] } } as Stored
    const url = new URL('/spaces/s/summary?from=2026-02-01&to=2026-02-28', 'http://x')
    expect(answer(held, url.pathname, url.searchParams)).toEqual({ currencies: [{ spent: chf('1.00'), received: chf('0.00') }] })
  })
  it('compares amounts without sign, like the server', () => {
    const found = (query: string) => read(`/spaces/s/operations?${query}`).operations.map((o) => o.id)
    expect(found('amount_gt=2')).toEqual(['4', '1'])
    expect(found('amount_gte=2&amount_lte=3.0')).toEqual(['4', '2'])
    expect(found('amount_lt=2')).toEqual(['3'])
    expect(found('text=epic&amount_gt=3')).toEqual([])
    expect(found('text=2&or_amount=2')).toEqual(['2'])
    expect(found('amount_gte=1&amount_currency=EUR')).toEqual([])
  })
  it('says nothing of what it does not hold', () => {
    expect(read('/spaces/s/operations?only=awaiting')).toBeUndefined()
    expect(read('/spaces/other/operations')).toBeUndefined()
    expect(read('/spaces/s/operations/9')).toBeUndefined()
  })
  it('is shown for thirty days without contact', () => {
    const day = 24 * 60 * 60 * 1000
    expect([fresh(copy, 30 * day), fresh(copy, 30 * day + 1)]).toEqual([true, false])
  })
})

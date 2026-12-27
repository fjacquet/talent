import { describe, expect, test } from 'vitest'
import type { Operation } from './client'
import { merge, resolveConflict, type Wanted } from './conflict'

const money = (amount: string) => ({ amount, currency: 'CHF' })
const read: Operation = {
  id: 'o1',
  account_id: 'a1',
  amount: money('-48.20'),
  operated_on: '2026-12-01',
  payee: 'Market',
  state: 'posted',
  status: 'entered',
  created_by: 'u1',
  version: 1,
  splits: [{ id: 's1', kind: 'category', category_id: 'c1', amount: money('-48.20'), refund: false }],
}
const now = (changes: Partial<Operation>): Operation => ({ ...read, version: 2, ...changes })

describe('already done', () => {
  test.each<[string, Wanted, Partial<Operation>]>([
    ['same amount written otherwise', { amount: money('-50') }, { amount: money('-50.00') }],
    ['payee in the spelling of the server', { payee: '  corner   SHOP ' }, { payee: 'Corner Shop' }],
    ['a removed note', { note: '' }, {}],
    ['a removed date', { operated_on: null, booked_on: '2026-12-02' }, { operated_on: undefined, booked_on: '2026-12-02' }],
    ['lines without their defaults', { splits: [{ amount: money('-48.2'), category_id: 'c2' }] },
      { splits: [{ id: 's9', kind: 'category', category_id: 'c2', amount: money('-48.20'), refund: false }] }],
    ['cancelled twice', { state: 'cancelled' }, { state: 'cancelled' }],
    ['marked twice', { cleared: true }, { cleared_by: 'u1' }],
    ['a field left as it was read, changed by someone else', { note: 'x', payee: 'Market' }, { note: 'x', payee: 'Bakery' }],
  ])('%s', (_, wanted, changes) => {
    expect(resolveConflict(wanted, read, now(changes))).toEqual({ done: true })
  })
})

test('the fields that differ, with both values', () => {
  const wanted: Wanted = { amount: money('-50.00'), note: 'mine', operated_on: '2026-12-01', account_id: 'a2' }
  expect(resolveConflict(wanted, read, now({ amount: money('-60.00'), account_id: 'a2' }))).toEqual({
    done: false,
    differences: [
      { field: 'amount', mine: money('-50.00'), theirs: money('-60.00') },
      { field: 'note', mine: 'mine', theirs: null },
    ],
  })
})

test('lines in another order differ', () => {
  const a = { amount: money('-1.00') }
  const b = { amount: money('-2.00') }
  const splits = [b, a].map((l, i) => ({ id: `s${i}`, kind: 'category' as const, refund: false, ...l }))
  expect(resolveConflict({ splits: [a, b] }, read, now({ splits }))).toMatchObject({ done: false })
})

describe('merge', () => {
  const read = { a: '1', b: '1', c: '1', d: '1' }
  test('asks only where both changed, and differently', () => {
    const mine = { a: '2', b: '2', c: '2', d: '1' }
    const theirs = { a: '3', b: '1', c: '2', d: '9' }
    expect(merge(read, mine, theirs)).toEqual({ ask: ['a'], apply: ['b'] })
  })
})

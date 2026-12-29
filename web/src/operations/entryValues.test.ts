import { expect, test } from 'vitest'
import type { Operation } from '../api/client'
import type { Account } from '../api/queries'
import { entryBody } from './entryValues'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const only = (split: object) => ({ amount: chf('-20.00'), splits: [{ amount: chf('-20.00'), refund: false, ...split }] }) as unknown as Operation
const body = (source: Operation | undefined) =>
  entryBody({
    source,
    side: undefined,
    amount: chf('-20.00'),
    date: '2026-04-15',
    account: { id: 'a' } as Account,
    division: undefined,
    direction: 'expense',
    startWay: 'expense',
    categoryId: null,
    senses: new Map(),
    marks: {},
    flagged: undefined,
    valueOn: '',
    payee: '',
    note: '',
  })?.splits

test('a copied adjustment of a balance stays one, and is no expense', () => {
  expect(body(only({ kind: 'adjustment' }))).toMatchObject([{ kind: 'adjustment', amount: chf('-20.00') }])
})

test('the note of the only line is copied with it', () => {
  expect(body(only({ kind: 'category', category_id: null, note: 'Souvenir' }))).toMatchObject([{ category_id: null, note: 'Souvenir' }])
})

test('a new entry has a category line of its own', () => {
  expect(body(undefined)).toMatchObject([{ category_id: null, amount: chf('-20.00') }])
})

import { expect, test } from 'vitest'
import type { Account } from '../api/queries'
import { entryStart, needsLooking, type Preview, type Row } from './model'

const account = (id: string, currency: string, level = 'edit') => ({ id, currency, level, type: 'card', closed: false }) as unknown as Account

const preview: Preview = { accounts: [{ key: 'a', currency: 'CHF', account_id: 'two' }] }
const row: Row = { position: 2, account_key: '', decision: 'rejected', currency: 'CHF', booked_on: '2026-01-03', amount: { amount: '-19.50', currency: 'CHF' } }

test('a rejected row starts an entry with what was read, on the account of the file', () => {
  expect(entryStart(row, preview, [account('one', 'CHF'), account('two', 'CHF')])).toEqual({
    account_id: 'two',
    amount: { amount: '-19.50', currency: 'CHF' },
    operated_on: '2026-01-03',
    splits: [],
  })
})

test('what was not read is not guessed, and no amount goes into another currency', () => {
  const bare: Row = { position: 1, account_key: '', decision: 'rejected' }
  expect(entryStart(bare, preview, [account('two', 'CHF')])).toEqual({ account_id: 'two', splits: [] })
  expect(entryStart(row, preview, [account('two', 'EUR')])).toEqual({ operated_on: '2026-01-03', splits: [] })
})

test('without an account of the file, neither a loan nor one of several is taken', () => {
  const loan = { ...account('debt', 'CHF'), type: 'loan' } as Account
  expect(entryStart(row, preview, [loan, account('one', 'CHF')]).account_id).toBe('one')
  expect(entryStart(row, preview, [loan]).account_id).toBeUndefined()
  expect(entryStart(row, preview, [account('one', 'CHF'), account('three', 'CHF')]).account_id).toBeUndefined()
})

test('a batch stops at an unproven file', () => {
  expect(needsLooking({ unproven: true })).toBe(true)
  // Proven, but onto an account that is only guessed: not written unseen.
  expect(needsLooking({ accounts: [{ key: '•••• 7890', currency: 'CHF', account_id: 'x', unsure: true }], counts: { new: 1 } })).toBe(true)
})

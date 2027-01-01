import { expect, test } from 'vitest'
import { runway, type Rhythm } from './lasting'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const line = (more: Partial<Rhythm> = {}): Rhythm => ({ currency: 'CHF', months: 12, at_hand: chf('21000'), fixed: chf('2000'), adjustable: chf('900'), loans: chf('100'), rising: [], ...more })

test('the money lasts longer as less of the adjustable is kept', () => {
  expect([100, 50, 0].map((kept) => runway(line(), kept)!.months)).toEqual([7, 8, 10])
  expect(runway(line(), 50)!.month.amount).toBe('2550.00')
})

test('a part of an average is an amount that can be shown', () => {
  const lasts = runway(line({ adjustable: chf('1234.56') }), 90)!
  expect([lasts.adjusted.amount, lasts.month.amount]).toEqual(['1111.10', '3211.10'])
})

test('a debt lasts no month, no expense has no end, and no average gives no figure', () => {
  expect(runway(line({ at_hand: chf('-5') }), 100)!.months).toBe(0)
  expect(runway(line({ fixed: chf('0'), loans: chf('0') }), 0)!.months).toBeUndefined()
  expect(runway(line({ fixed: undefined }), 100)).toBeUndefined()
})

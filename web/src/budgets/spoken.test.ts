import { expect, test } from 'vitest'
import { committed } from './spoken'
import type { BudgetLine } from './queries'

const line = (category_id: string | undefined, amount: string, more: Partial<BudgetLine> = {}) =>
  ({ category_id, side: 'spent', amount: { amount, currency: 'CHF' }, every: 1, unit: 'month', active: true, ...more }) as BudgetLine
const categories = new Map([['rent', { is_fixed: true }], ['tax', { is_fixed: true }], ['food', {}]])
const said = (lines: BudgetLine[]) => {
  const c = committed({ lines }, categories)
  return c && [c.fixed.toFixed(2), c.adjustable.toFixed(2), c.left?.toFixed(2), c.shares.fixed, c.shares.adjustable, c.shares.left]
}

test('each line counts for its month, against the planned income', () => {
  const lines = [line('rent', '1500'), line('tax', '6000', { unit: 'year' }), line('food', '1500', { every: 3 }), line(undefined, '500'), line('pay', '5000', { side: 'received' })]
  expect(said(lines)).toEqual(['2000.00', '1000.00', '2000.00', 0.4, 0.2, 0.4])
})

test('without income, or with less than is spent, the shares are of the spending', () => {
  expect(said([line('rent', '300'), line('food', '100')])).toEqual(['300.00', '100.00', undefined, 0.75, 0.25, undefined])
  expect(said([line('rent', '300'), line('food', '100'), line('pay', '200', { side: 'received' })])).toEqual(['300.00', '100.00', '-200.00', 0.75, 0.25, 0])
})

test('a week is a twelfth of its year, and a line that has ended is out', () => {
  expect(said([line('food', '12', { unit: 'week' }), line('rent', '900', { active: false })])).toEqual(['0.00', '52.00', undefined, 0, 1, undefined])
  expect(said([])).toBeUndefined()
})

import { expect, test } from 'vitest'
import { pairOf, sorted, type Proposal, type Side } from './model'

const side = (id: string, amount: string): Side => ({
  operation_id: id, version: 2, account_id: 'a', date: '2026-01-05', amount: { amount, currency: 'CHF' },
})
const proposal = (more: Partial<Proposal>): Proposal => ({ kind: 'link', sure: false, left: side('l', '-5.00'), right: [side('r', '5.00')], ...more })

test('the sure ones apart from those to confirm', () => {
  const [a, b] = [proposal({ sure: true }), proposal({ kind: 'trade' })]
  expect(sorted([b, a])).toEqual({ sure: [a], doubts: [b] })
})

test('a pair sends what was shown, with the arrival that was chosen', () => {
  const two = proposal({ right: [side('r', '5.00'), { ...side('s', '5.00'), version: 7 }] })
  expect(pairOf(two)).toEqual({ left: 'l', right: 'r', versions: [2, 2] })
  expect(pairOf(two, 's')).toEqual({ left: 'l', right: 's', versions: [2, 7] })
})

import { expect, test } from 'vitest'
import { likely, negated, parseRate } from './model'

test('the capital due is typed positive and kept negative', () => {
  expect(['300000.00', '-12', '0.00', '0'].map(negated)).toEqual(['-300000.00', '12', '0.00', '0'])
})

test('a rate is a percentage with a comma or a point', () => {
  expect(['1,8', ' 2.25 ', '0', '100', '101', '-1', '1.1234567', 'x', ''].map(parseRate)).toEqual(['1.8', '2.25', '0', '100', null, null, null, null, null])
})

test('a transfer of that amount, around that day, is proposed', () => {
  const transfers = [
    { id: 'a', date: '2030-01-02', amount: { amount: '10.00', currency: 'CHF' } },
    { id: 'b', date: '2030-03-02', amount: { amount: '10.00', currency: 'CHF' } },
  ]
  expect(likely(transfers, '2030-03-01', '10.00')?.id).toBe('b')
  expect(likely(transfers, '2030-06-01', '10.00')).toBeUndefined()
  expect(likely(transfers, '2030-03-01', '11.00')).toBeUndefined()
})

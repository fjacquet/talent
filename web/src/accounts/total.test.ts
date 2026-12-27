import { expect, it } from 'vitest'
import { accountTotals } from './total'

const m = (amount: string, currency: string) => ({ amount, currency })

it('adds money and positions per currency, and never across', () => {
  expect(accountTotals({ currency: 'USD', balance: m('4710.20', 'USD'), values: [m('100.00', 'CHF'), m('361.50', 'USD')] })).toEqual([
    { currency: 'CHF', amount: '100.00' },
    { currency: 'USD', amount: '5071.70' },
  ])
})

it('says a total that cannot be one', () => {
  expect(accountTotals({ currency: 'USD', values: [m('1.00', 'USD')] })).toEqual([{ currency: 'USD' }])
  expect(accountTotals({ currency: 'CHF', balance: m('999999999999999.00', 'CHF'), values: [m('999999999999999.00', 'CHF')] })).toEqual([{ currency: 'CHF' }])
})

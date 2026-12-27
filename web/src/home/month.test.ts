import { expect, test } from 'vitest'
import { monthFigures } from './month'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const eur = (amount: string) => ({ amount, currency: 'EUR' })
const accounts = [{ currency: 'EUR' }, { currency: 'CHF' }, { currency: 'JPY', closed: true }]

test('keeps the currencies apart, and lists received money only where there is some', () => {
  const summary = { currencies: [{ spent: chf('42'), received: chf('6200') }, { spent: eur('9.6'), received: eur('0.00') }] }
  expect(monthFigures(summary, accounts)).toEqual({
    spent: [{ currency: 'CHF', amount: '42' }, { currency: 'EUR', amount: '9.6' }],
    received: [{ currency: 'CHF', amount: '6200' }],
  })
})

test('says zero in the currencies of the open accounts when nothing happened', () => {
  expect(monthFigures({ currencies: [] }, accounts)).toEqual({
    spent: [{ currency: 'CHF', amount: '0' }, { currency: 'EUR', amount: '0' }],
    received: [{ currency: 'CHF', amount: '0' }],
  })
})

test('a figure out of range has no amount, not zero', () => {
  const summary = { currencies: [{ spent: eur('1'), received: eur('0') }], out_of_range: ['CHF'] }
  expect(monthFigures(summary, accounts)).toEqual({
    spent: [{ currency: 'CHF', amount: undefined }, { currency: 'EUR', amount: '1' }],
    received: [{ currency: 'CHF', amount: undefined }],
  })
})

import { describe, expect, test } from 'vitest'
import { inCurrency, parseAmountInput, parseBalanceInput } from './amountInput'

describe('accepted', () => {
  test.each([
    ['48.2', 'CHF', 'expense', '-48.20', false, false],
    ['48,2', 'CHF', 'income', '48.20', false, false],
    ["1'234.50", 'CHF', 'income', '1234.50', false, false],
    ['1 234', 'JPY', 'expense', '-1234', false, false],
    ['1.250', 'KWD', 'income', '1.250', false, false],
    ['12,50*3', 'CHF', 'expense', '-37.50', true, false],
    ['100/3', 'CHF', 'expense', '-33.33', true, true],
    ['0.125+0', 'CHF', 'income', '0.12', true, true],
    ['1000*1.077', 'CHF', 'income', '1077.00', true, false],
    ['0', 'CHF', 'expense', '0.00', false, false],
  ] as const)('%j %s %s', (text, currency, direction, amount, calculated, rounded) => {
    expect(parseAmountInput(text, currency, direction)).toEqual({ amount: { amount, currency }, calculated, rounded })
  })
})

describe('refused', () => {
  test.each([
    ['1,200', 'CHF', 'scale'],
    ['1.200', 'CHF', 'scale'],
    ['(1,200)', 'CHF', 'scale'],
    ['1,0', 'JPY', 'scale'],
    ['-5', 'CHF', 'minus'],
    [' −5', 'CHF', 'minus'],
    ['10-20', 'CHF', 'negative'],
    ['48 EUR', 'CHF', 'amount'],
    ['', 'CHF', 'amount'],
    ['1/0', 'CHF', 'zero'],
    ['1000000000000000', 'CHF', 'range'],
    ['5', 'XXX', 'currency'],
  ] as const)('%j %s is %s', (text, currency, error) => {
    expect(parseAmountInput(text, currency, 'expense')).toEqual({ error })
  })
})

test('a balance may be negative, and keeps its sign', () => {
  expect(parseBalanceInput('1’234,50', 'CHF')).toMatchObject({ amount: { amount: '1234.50' } })
  expect(parseBalanceInput("1'234,50", 'CHF')).toMatchObject({ amount: { amount: '1234.50' } })
  expect(parseBalanceInput('−386,20', 'CHF')).toMatchObject({ amount: { amount: '-386.20' } })
  expect(parseBalanceInput('12 EUR', 'CHF')).toHaveProperty('error')
  expect(parseBalanceInput('1200,5', 'JPY')).toEqual({ error: 'scale' })
  expect(parseBalanceInput('', 'CHF')).toHaveProperty('error')
})

test.each([
  ['-100+30', '-70.00'],
  ['−5000+200', '-4800.00'],
  ['-12,50*3', '-37.50'],
  ['100-300', '-200.00'],
  ['-(20+5)', '-25.00'],
  ['-386,20', '-386.20'],
  ['−12', '-12.00'],
  ['0', '0.00'],
])('a balance keeps the sign of what is typed: %s', (text, amount) => {
  expect(parseBalanceInput(text, 'CHF')).toMatchObject({ amount: { amount } })
})

test('a balance that is refused says why', () => {
  expect(parseBalanceInput('999999999999999*10', 'CHF')).toEqual({ error: 'range' })
  expect(parseBalanceInput('1/0', 'CHF')).toEqual({ error: 'zero' })
  expect(parseBalanceInput('1,234.50', 'CHF')).toEqual({ error: 'separators' })
})

test('an amount typed in one currency is emptied in another, and said', () => {
  const typed = { amount: '1 500' }
  expect(inCurrency(typed, 'CHF', 'CHF')).toBe(typed)
  expect(inCurrency(typed, 'CHF', 'EUR')).toEqual({ amount: '', was: '1 500 CHF' })
  // Nothing typed since: what was said first stays.
  expect(inCurrency({ amount: '', was: '1 500 CHF' }, 'EUR', 'USD')).toEqual({ amount: '', was: '1 500 CHF' })
})

import { describe, expect, it } from 'vitest'
import { atPrice, decimalText, parseDecimal } from './format'

describe('parseDecimal', () => {
  it('reads what is typed, with a comma or a point', () => {
    expect(parseDecimal('0,00012345')).toBe('0.00012345')
    expect(parseDecimal(" 1'234.5 ")).toBe('1234.5')
    expect(parseDecimal('1 234')).toBe('1234')
  })
  it('refuses what it would have to guess', () => {
    for (const text of ['', '1,234.5', '-1', '1e3', 'abc', '0.0000000000000000001']) expect(parseDecimal(text)).toBeNull()
    expect(parseDecimal('1.0000000000001', 12)).toBeNull()
  })
})

it('keeps every decimal of a quantity', () => {
  expect(decimalText('0.000000000000000001', 'en')).toBe('0.000000000000000001')
  expect(decimalText('12345.5', 'en', 2)).toBe('12,345.50')
})

it('proposes the amount of a quantity at a price, rounded to the currency', () => {
  expect(atPrice('0.3333', '101.25', 'USD')).toBe('33.75')
  expect(atPrice('0.00012345', '80000', 'CHF')).toBe('9.88')
})

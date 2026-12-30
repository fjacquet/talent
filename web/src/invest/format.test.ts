import { describe, expect, it } from 'vitest'
import { atPrice, averageText, decimalText, firstOf, parseDecimal, priceText, proposed, readAs } from './format'

describe('parseDecimal', () => {
  it('reads what is typed, with a comma or a point', () => {
    expect(parseDecimal('0,00012345')).toBe('0.00012345')
    expect(parseDecimal(" 1'234.5 ")).toBe('1234.5')
    expect(parseDecimal('1 234')).toBe('1234')
    expect(parseDecimal('12\u202f345 678,5')).toBe('12345678.5')
  })
  it('refuses what it would have to guess', () => {
    // "1 5" is a typing mistake, not 15.
    for (const text of ['1 5', '1 23', "0 500", "1'23", '1 2345']) expect(parseDecimal(text)).toBeNull()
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

it('says how a separator was read, as three decimals are ordinary in a quantity', () => {
  expect(readAs('1,200')).toBe('1.200')
  expect(readAs('12.5')).toBe('12.5')
  expect([readAs('12'), readAs(''), readAs('1,2,3')]).toEqual([undefined, undefined, undefined])
})

it('proposes nothing for a day before the split that changed the price', () => {
  const held = { currency: 'CHF', price: '25', split_day: '2026-03-02' }
  expect(proposed('4', held, '2026-03-02')).toBe('100.00')
  expect(proposed('4', held, '2026-03-01')).toBeUndefined()
  expect(proposed(null, held, '2026-03-02')).toBeUndefined()
  expect(proposed('4', { currency: 'CHF' }, '2026-03-02')).toBeUndefined()
  // A quote in another currency proposes no amount in this one.
  expect(proposed('4', { currency: 'CHF', price: '25', price_currency: 'EUR' }, '2026-03-02')).toBeUndefined()
})

it('shows the first lines of a long report and counts the others', () => {
  const lines = Array.from({ length: 53 }, (_, i) => i)
  expect([firstOf(lines).shown.length, firstOf(lines).others]).toEqual([50, 3])
  expect(firstOf([1])).toEqual({ shown: [1], others: 0 })
})

it('shows an average cost with the decimals of a price, and the digits that a small one needs', () => {
  expect(averageText('103.514285714286', 'en')).toBe('103.5143')
  expect(averageText('22542.056074766355', 'en')).toBe('22,542.0561')
  expect(averageText('1', 'en')).toBe('1.00')
  expect(averageText('98.5', 'en')).toBe('98.50')
  expect(averageText('0.000012345678912', 'en')).toBe('0.0000123457')
  expect(averageText('0.5', 'fr')).toBe('0,50')
  expect(averageText('0.999999999999', 'en')).toBe('1.00')
  expect(averageText('0', 'en')).toBe('0.00')
})

it('shows a last price with four decimals at most, hidden amounts or not', () => {
  expect(priceText('74.143333333333', 'en')).toBe('74.1433')
  expect(priceText('96.1', 'en')).toBe('96.10')
  expect(priceText('12345.678901', 'en')).toBe('12,345.6789')
  expect(priceText('0.000012345678912', 'en')).toBe('0.0000123457')
})

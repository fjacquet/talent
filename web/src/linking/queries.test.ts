import { describe, expect, it } from 'vitest'
import { parseAmountInput } from '../lib/amountInput'
import { asTyped } from './queries'

describe('an amount proposed in a field', () => {
  it.each([
    ['-1000', 'JPY', '1000'],
    ['-49.5', 'CHF', '49,50'],
    ['1.234', 'KWD', '1,234'],
  ])('%s %s is one that the field accepts', (amount, currency, typed) => {
    expect(asTyped(amount, currency, 'fr')).toBe(typed)
    expect(parseAmountInput(typed, currency, 'expense')).not.toHaveProperty('error')
  })
})

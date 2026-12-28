import { describe, expect, it } from 'vitest'
import { savingsRate } from './savings'

describe('savings rate', () => {
  it('is what was not spent of what was received, else the excess, and nothing without income', () => {
    expect(savingsRate('4000.00', '3000.00')).toEqual({ share: 0.25 })
    expect(savingsRate('100.00', '100.00')).toEqual({ share: 0 })
    expect(savingsRate('1000.10', '1300.40')).toEqual({ over: '300.3' })
    expect(savingsRate('0', '50.00')).toBeUndefined()
    expect(savingsRate('-20.00', '0')).toBeUndefined()
  })
})

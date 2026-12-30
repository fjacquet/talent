import { describe, expect, it } from 'vitest'
import type { Position } from './queries'
import { markets, share } from './sums'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const usd = (amount: string) => ({ amount, currency: 'USD' })
const position = (name: string, more: Partial<Position>): Position => ({
  id: name,
  account_id: 'a',
  name,
  symbol: name,
  nature: 'security',
  currency: 'CHF',
  quantity: '1',
  ...more,
})
const held = (name: string, cost: string, value: string, gain: string) => position(name, { cost: chf(cost), value: chf(value), unrealised: chf(gain) })
const figures = (list: Position[]) => markets(list).map(({ positions, ...m }) => ({ ...m, names: positions.map((p) => p.name) }))

describe('markets', () => {
  it('adds values and gains, the largest first', () => {
    expect(figures([held('a', '100.00', '130.00', '30.00'), held('b', '200.00', '190.00', '-10.00')])).toEqual([
      { currency: 'CHF', value: '320.00', gain: '20.00', share: 20 / 300, unpriced: 0, withoutGain: 0, names: ['b', 'a'] },
    ])
  })
  it('counts a price in another currency than the cost in the value, not in the gain', () => {
    expect(figures([position('a', { cost: chf('10.00'), value: usd('12.00'), price_currency: 'USD' })])).toEqual([
      { currency: 'USD', value: '12.00', unpriced: 0, withoutGain: 1, names: ['a'] },
    ])
  })
  it('puts what has no price last, out of the value', () => {
    expect(figures([position('a', { cost: chf('5.00') }), held('b', '1.00', '2.00', '1.00')])).toEqual([
      { currency: 'CHF', value: '2.00', gain: '1.00', share: 1, unpriced: 1, withoutGain: 0, names: ['b', 'a'] },
    ])
  })
  it('says the gain of what cost nothing, without a share', () => {
    expect(figures([held('a', '0.00', '2.00', '2.00')])[0]).toMatchObject({ gain: '2.00', share: undefined })
    expect(share('2', '0')).toBeUndefined()
  })
  it('keeps each currency apart', () => {
    expect(figures([held('a', '1.00', '2.00', '1.00'), position('b', { currency: 'USD', value: usd('3.00'), cost: usd('3.00'), unrealised: usd('0.00') })]).map((m) => [m.currency, m.value])).toEqual([
      ['CHF', '2.00'],
      ['USD', '3.00'],
    ])
  })
  it('has no market of what is worth nothing, unless a price is missing', () => {
    expect(figures([position('a', { value: chf('0.00') }), position('b', { currency: 'USD', value: usd('0.00') }), position('c', { currency: 'USD' })]).map((m) => m.currency)).toEqual(['USD'])
    expect(markets([position('a', { value: chf('0.00') })])).toEqual([])
  })
})

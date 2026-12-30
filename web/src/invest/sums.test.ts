import { describe, expect, it } from 'vitest'
import type { Position } from './queries'
import { gains, markets, share, shares } from './sums'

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
const figures = (list: Position[]) => markets(list).map(({ positions, movers, ...m }) => ({ ...m, names: positions.map((p) => p.name) }))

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

describe('the move of a market', () => {
  const moving = (name: string, change: string, before: string, ratio: string, more: Partial<Position> = {}) =>
    position(name, { value: chf('100.00'), move: { change: chf(change), before: chf(before), ratio, day: '2026-01-05' }, ...more })
  const of = (list: Position[]) => {
    const [{ moved, movers }] = markets(list)
    return { moved, movers: movers.map((p) => p.name) }
  }
  it('is the changes over the values before, never a mean of the ratios', () => {
    expect(of([moving('a', '6.00', '300.00', '0.020000'), moving('b', '-2.00', '100.00', '-0.020000')]).moved).toBe(0.01)
  })
  it('names three at most, the largest either way, none that stood still', () => {
    const list = [
      moving('a', '1.00', '100.00', '0.010000'),
      moving('b', '-4.00', '100.00', '-0.040000'),
      moving('c', '0.00', '100.00', '0.000000'),
      moving('d', '3.00', '100.00', '0.030000'),
      moving('e', '-2.00', '100.00', '-0.020000'),
    ]
    expect(of(list).movers).toEqual(['b', 'd', 'e'])
    expect(of([list[2]])).toEqual({ moved: 0, movers: [] })
  })
  it('is absent without a move, over nothing before, and for a move in another currency', () => {
    expect(of([position('a', { value: chf('1.00') })])).toEqual({ moved: undefined, movers: [] })
    expect(of([moving('a', '1.00', '0.00', '0.010000')]).moved).toBeUndefined()
    const other = { change: usd('5.00'), before: usd('10.00'), ratio: '0.500000', day: '2026-01-05' }
    expect(of([position('a', { value: chf('1.00'), move: other })])).toEqual({ moved: undefined, movers: [] })
  })
})

describe('shares', () => {
  const of = (list: Position[]) => shares(markets(list)[0]).map((s) => [s.position?.name ?? s.others, s.share])
  const worth = (name: string, value: string) => position(name, { value: chf(value) })
  it('is over the priced positions alone, the largest first', () => {
    expect(of([worth('a', '25.00'), worth('b', '75.00'), worth('sold', '0.00'), position('c', {})])).toEqual([
      ['b', 0.75],
      ['a', 0.25],
    ])
  })
  it('names ten and puts the others together, to one in all', () => {
    const list = Array.from({ length: 13 }, (_, i) => worth(`p${i}`, `${100 - i}.00`))
    const said = shares(markets(list)[0])
    expect(said).toHaveLength(11)
    expect(said[10]).toMatchObject({ others: 3 })
    expect(said.reduce((total, s) => total + s.share, 0)).toBeCloseTo(1, 12)
  })
  it('is empty with nothing priced', () => {
    expect(of([position('a', {})])).toEqual([])
  })
})

describe('gains', () => {
  const of = (list: Position[]) => gains(markets(list)[0]).map((g) => [g.position.name, g.ratio])
  const gaining = (name: string, gain: string) => held(name, '100.00', '100.00', gain)
  it('goes from the largest gain to the largest loss, on one scale', () => {
    expect(of([gaining('a', '-40.00'), gaining('b', '20.00'), gaining('c', '0.00'), position('d', { value: chf('1.00') })])).toEqual([
      ['b', 0.5],
      ['c', 0],
      ['a', -1],
    ])
  })
  it('takes the largest loss as its scale when all lose, and none when nothing moved', () => {
    expect(of([gaining('a', '-10.00'), gaining('b', '-5.00')])).toEqual([
      ['b', -0.5],
      ['a', -1],
    ])
    expect(of([gaining('a', '0.00')])).toEqual([['a', 0]])
  })
  it('is empty with nothing priced', () => {
    expect(of([position('a', {})])).toEqual([])
  })
})

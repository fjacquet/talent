import { describe, expect, it } from 'vitest'
import { age, byPayer, proposed, sumOf, type Claim } from './order'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const claim = (operation_id: string, on: string, from_name?: string) => ({ operation_id, on, from_name }) as Claim

describe('claims', () => {
  it('are grouped by who pays back, the group of the oldest first, those of nobody last', () => {
    const groups = byPayer([claim('c', '2026-03-01', 'Mutual'), claim('a', '2026-01-01'), claim('b', '2026-02-01', 'Employer'), claim('d', '2026-01-15', 'Mutual')])
    expect(groups.map((g) => [g.from, g.claims.map((c) => c.operation_id)])).toEqual([
      ['Mutual', ['d', 'c']],
      ['Employer', ['b']],
      ['', ['a']],
    ])
  })
  it('age in days', () => expect(age('2026-01-31', '2026-03-02')).toBe(30))
  it('propose the smaller of what is left of the claim and of the entry', () => {
    expect(proposed(chf('150.00'), [chf('100.00')], chf('80.00'))).toEqual(chf('50.00'))
    expect(proposed(chf('150.00'), [], chf('80.00'))).toEqual(chf('80.00'))
    expect(proposed(chf('50.00'), [chf('60.00')], chf('80.00'))).toBeUndefined()
  })
  it('add amounts without floats', () => expect(sumOf('CHF', [chf('0.10'), chf('0.20')])).toEqual(chf('0.30')))
})

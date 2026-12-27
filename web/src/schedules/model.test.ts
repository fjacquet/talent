import { describe, expect, it } from 'vitest'
import type { Operation } from '../api/client'
import { byMonth, due, isLate, ruleBody, ruleDraft } from './model'

const op = (day: string, remind?: number): Operation => ({
  id: day,
  account_id: 'a',
  amount: { amount: '-10.00', currency: 'CHF' },
  operated_on: day,
  state: 'planned',
  status: 'planned',
  created_by: 'u',
  version: 1,
  splits: [],
  ...(remind !== undefined && { schedule: { id: 's', day, remind_days: remind } }),
})

describe('due', () => {
  it('lists the late ones first, then what is within its reminder', () => {
    const list = [op('2027-03-20', 3), op('2027-03-13', 3), op('2027-03-14', 3), op('2027-03-02'), op('2027-03-11')]
    expect(due(list, '2027-03-11').map((o) => o.id)).toEqual(['2027-03-02', '2027-03-11', '2027-03-13', '2027-03-14'])
    expect(isLate(op('2027-03-02'), '2027-03-11')).toBe(true)
    expect(isLate(op('2027-03-11'), '2027-03-11')).toBe(false)
  })

  it('groups what comes by month, the computed days with it', () => {
    const months = byMonth([op('2027-04-05'), op('2027-03-20')], [{ day: '2027-05-05' }, { day: '2027-04-30' }])
    expect(months.map((m) => [m.month, m.operations.length, m.later.map((l) => l.day)])).toEqual([
      ['2027-03', 1, []],
      ['2027-04', 1, ['2027-04-30']],
      ['2027-05', 0, ['2027-05-05']],
    ])
  })
})

describe('ruleBody', () => {
  it('reads the fields, and names the one that cannot be read', () => {
    const draft = { ...ruleDraft(), every: '2', tolerance: '5,50', count: '' }
    expect(ruleBody(draft, 'CHF')).toEqual({
      every: 2,
      unit: 'month',
      tolerance: { amount: '5.50', currency: 'CHF' },
      auto_confirm: false,
      remind_days: 0,
    })
    expect(ruleBody({ ...draft, every: '0' }, 'CHF')).toBe('every')
    expect(ruleBody({ ...draft, count: 'x' }, 'CHF')).toBe('count')
    expect(ruleBody({ ...draft, tolerance: '-1' }, 'CHF')).toBe('tolerance')
  })
})

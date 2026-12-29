import { describe, expect, it } from 'vitest'
import { D } from '../money/money'
import { elapsed, periodsBefore, progress, rest, toTake, warning, proposals, tightest, toSetAside } from './model'

const line = { amount: { amount: '100.00', currency: 'CHF' }, carried: { amount: '-20.00', currency: 'CHF' }, spent: { amount: '64.00', currency: 'CHF' } }

describe('progress of a budget line', () => {
  it('counts what is carried in what there is to spend', () => {
    expect(progress(line)).toBeCloseTo(0.8)
  })
  it('is full when nothing is left to spend and something was', () => {
    expect(progress({ ...line, amount: { amount: '0.00', currency: 'CHF' } })).toBe(Infinity)
    expect(progress({ ...line, amount: { amount: '0.00', currency: 'CHF' }, spent: { amount: '-1.00', currency: 'CHF' } })).toBe(0)
  })
  it('says nothing without figures', () => {
    expect(progress({ amount: line.amount })).toBeUndefined()
  })
  it('warns at 80 % and at 100 %, of what is spent only', () => {
    const at = (spent: string, side = 'spent') => warning({ ...line, carried: undefined, side, active: true, spent: { amount: spent, currency: 'CHF' } })
    expect([at('79.99'), at('80.00'), at('99.99'), at('100.00'), at('150.00', 'received')]).toEqual([undefined, 'near', 'near', 'over', undefined])
  })
})

describe('time elapsed in a period', () => {
  it('counts whole days, today included', () => {
    expect(elapsed('2026-04-01', '2026-04-30', '2026-04-15')).toBeCloseTo(0.5)
    expect(elapsed('2026-04-01', '2026-04-30', '2026-04-30')).toBe(1)
  })
  it('has no mark outside the period', () => {
    expect(elapsed('2026-04-01', '2026-04-30', '2026-05-01')).toBeUndefined()
    expect(elapsed('2026-04-01', '2026-04-30', '2026-03-31')).toBeUndefined()
  })
})

describe('what a goal takes of what is left on its account', () => {
  const take = (left: string, target: string | undefined, aside: string) =>
    toTake(new D(left), target === undefined ? undefined : new D(target), new D(aside))?.toString()
  it('takes all that is left of a goal that lacks more', () => {
    expect(take('3000', '8000', '0')).toBe('3000')
  })
  it('takes no more than the goal lacks', () => {
    expect(take('3000.10', '8000', '7000.05')).toBe('999.95')
    expect(take('3000', '2000', '0')).toBe('2000')
  })
  it('takes all that is left while no target is typed', () => {
    expect(take('3000', undefined, '10')).toBe('3000')
  })
  it('offers nothing when nothing is left or lacking', () => {
    expect([take('0', '8000', '0'), take('-300', '8000', '0'), take('300', '8000', '8000'), take('300', '8000', '9000')]).toEqual([undefined, undefined, undefined, undefined])
  })
})

describe('the figures of the table', () => {
  const chf = (amount: string) => ({ amount, currency: 'CHF' })
  it('leaves what is carried and takes the spent and the planned from what is allowed', () => {
    const figures = { amount: chf('700'), carried: chf('20'), spent: chf('420'), planned: chf('180') }
    expect(rest(figures).toFixed()).toBe('120')
    expect(rest({ ...figures, carried: chf('-400'), planned: undefined }).toFixed()).toBe('-120')
  })
  it('asks the three periods before at a day well inside each, the oldest first', () => {
    expect(periodsBefore({ from: '2026-12-01', every: 1, unit: 'month' })).toEqual(['2026-09-15', '2026-10-15', '2026-11-15'])
    // A start on the 31st drifts by a few days, and stays inside.
    expect(periodsBefore({ from: '2026-04-30', every: 1, unit: 'month' })).toEqual(['2026-02-13', '2026-03-14', '2026-04-13'])
    expect(periodsBefore({ from: '2026-12-28', every: 1, unit: 'week' })).toEqual(['2026-12-07', '2026-12-14', '2026-12-21'])
    expect(periodsBefore({ from: '2026-01-01', every: 1, unit: 'year' })).toEqual(['2023-06-18', '2024-06-17', '2025-06-18'])
  })
})

describe('the lines, the tightest first', () => {
  const chf = (amount: string) => ({ amount, currency: 'CHF' })
  const line = (id: string, amount: string, spent: string, more: object = {}) =>
    ({ id, amount: chf(amount), spent: chf(spent), side: 'spent', active: true, ...more })
  const order = (lines: ReturnType<typeof line>[]) => tightest(lines).map((l) => l.id)

  it('orders by the share used', () => {
    expect(order([line('d', '800', '515.65'), line('b', '450', '426'), line('a', '1900', '1850'), line('c', '80', '64')])).toEqual(['a', 'b', 'c', 'd'])
  })
  it('puts what is over first, the furthest over before, planned and carried included', () => {
    const lines = [
      line('near', '100', '99'),
      line('planned', '100', '90', { planned: chf('20') }),
      line('carried', '100', '90', { carried: chf('-40') }),
      line('forty', '200', '240'),
    ]
    expect(order(lines)).toEqual(['forty', 'carried', 'planned', 'near'])
  })
  it('leaves income and inactive lines last, in their own order', () => {
    const lines = [line('salary', '5000', '6000', { side: 'received' }), line('old', '10', '50', { active: false }), line('a', '100', '1')]
    expect(order(lines)).toEqual(['a', 'salary', 'old'])
  })
})

describe('provisions', () => {
  const goal = (asked?: string, currency = 'CHF') => ({ asked_this_month: asked ? { amount: asked, currency } : undefined })

  it('adds what the goals ask this month, per currency', () => {
    const list = [goal('10.10'), goal('20.20'), goal('5', 'JPY'), goal()]
    expect(toSetAside(list)).toEqual([
      { amount: '30.3', currency: 'CHF' },
      { amount: '5', currency: 'JPY' },
    ])
  })

  const series = (more: object) => ({
    id: 's',
    account_id: 'a',
    amount: { amount: '-120.00', currency: 'CHF' },
    payee: 'Assurance',
    every: 1,
    unit: 'year' as const,
    start: '2024-01-31',
    ended: false,
    ...more,
  })

  it('proposes the expenses that come back every two months or more, under their next day', () => {
    expect(proposals([series({})], [], '2026-02-01')).toEqual([
      { id: 's', name: 'Assurance', every: 12, due: '2027-01-31', account: 'a', amount: { amount: '120', currency: 'CHF' } },
    ])
    expect(proposals([series({ every: 2, unit: 'month', start: '2026-12-31' })], [], '2027-01-01')[0].due).toBe('2027-02-28')
  })

  it('proposes nothing monthly, received, transferred, ended, nameless or already provided for', () => {
    const none = [
      series({ unit: 'month' }),
      series({ unit: 'week', every: 2 }),
      series({ amount: { amount: '10.00', currency: 'CHF' } }),
      series({ to_account_id: 'b' }),
      series({ ended: true }),
      series({ payee: undefined }),
      series({ payee: 'impôts ' }),
      series({ count: 1 }),
    ]
    expect(proposals(none, [{ name: 'Impôts', every_months: 12 }], '2026-02-01')).toEqual([])
  })
})

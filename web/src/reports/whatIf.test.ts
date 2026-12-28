import { describe, expect, test } from 'vitest'
import { withHypotheses, type Hypothesis } from './whatIf'

const at = (date: string, amount: string) => ({ date, balance: { amount, currency: 'CHF' } })
/** The server's line: its lowest, on the first point unless said, and its first day under the minimum. */
const line = (points: [string, string][], minimum?: string, server: { lowest?: [string, string]; below?: string } = {}) => ({
  currency: 'CHF',
  points: points.map((p) => at(...p)),
  minimum: minimum ? { amount: minimum, currency: 'CHF' } : undefined,
  lowest: at(...(server.lowest ?? points[0])),
  below: server.below,
})
const h = (amount: string, from: string, monthly = false): Hypothesis => ({ amount: { amount, currency: 'CHF' }, from, monthly })
const balances = (points: { day: string; value?: string }[]) => Object.fromEntries(points.map((p) => [p.day, p.value]))

describe('what if', () => {
  // Straight between two points of the server: one in thirty a day.
  const flat = line([['2026-02-15', '10000.00'], ['2026-04-16', '10000.00']], '5000.00')

  test('a monthly amount and a single one, with points of their own and the minimum crossed', () => {
    const got = withHypotheses(flat, [h('-400.00', '2026-03-01', true), h('-5000.00', '2026-03-10')])
    expect(balances(got.points)).toEqual({
      '2026-02-15': '10000.00',
      '2026-02-28': '10000.00',
      '2026-03-01': '9600.00',
      '2026-03-09': '9600.00',
      '2026-03-10': '4600.00',
      '2026-03-31': '4600.00',
      '2026-04-01': '4200.00',
      '2026-04-16': '4200.00',
    })
    expect(got.lowest).toEqual({ date: '2026-04-01', balance: { amount: '4200.00', currency: 'CHF' } })
    expect(got.below).toBe('2026-03-10')
  })

  test('a 31st falls on the last day of a shorter month, and comes back to the 31st', () => {
    const got = withHypotheses(line([['2026-01-15', '0.00'], ['2026-04-15', '0.00']]), [h('100.00', '2026-01-31', true)])
    expect(got.points.filter((p, i) => i > 0 && p.value !== got.points[i - 1].value).map((p) => p.day)).toEqual(['2026-01-31', '2026-02-28', '2026-03-31'])
  })

  test('a day between two points of the server is on the straight line between them', () => {
    const got = withHypotheses(line([['2026-01-01', '100.00'], ['2026-01-11', '0.00']]), [h('-1.00', '2026-01-05')])
    expect(balances(got.points)).toMatchObject({ '2026-01-04': '70.00', '2026-01-05': '59.00' })
  })

  test('before the first imagined day the figures of the server stand, computed on exact balances', () => {
    // Rounded points that would say another lowest and another day than the server did.
    const rounded = line([['2026-01-01', '100.00'], ['2026-01-11', '0.00'], ['2026-01-31', '90.00']], '50.00', {
      lowest: ['2026-01-10', '3.20'],
      below: '2026-01-05',
    })
    const got = withHypotheses(rounded, [h('-1.00', '2026-01-20')])
    expect(got.lowest).toEqual(at('2026-01-10', '3.20'))
    expect(got.below).toBe('2026-01-05')
  })

  test('nothing is counted on today or before, and without a hypothesis nothing moves', () => {
    const slope = line([['2026-01-01', '100.00'], ['2026-01-11', '0.00']], '50.00', { lowest: ['2026-01-11', '0.00'], below: '2026-01-07' })
    const got = withHypotheses(slope, [h('-1.00', '2026-01-01')])
    expect(balances(got.points)).toEqual({ '2026-01-01': '100.00', '2026-01-11': '0.00' })
    expect(got.lowest.date).toBe('2026-01-11')
    expect(got.below).toBe('2026-01-07')
  })
})

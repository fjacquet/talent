import { describe, expect, it } from 'vitest'
import type { Budget, BudgetLine } from './queries'
import { verdict } from './verdict'

const chf = (amount: string) => ({ amount, currency: 'CHF' })

function line(id: string, amount: string, spent: string, planned = '0', more: Partial<BudgetLine> = {}): BudgetLine {
  return {
    id, side: 'spent', every: 1, unit: 'month', starts_on: '2026-01-01', carry: false, active: true, from: '2026-12-01', to: '2026-12-31',
    amount: chf(amount), carried: chf('0'), spent: chf(spent), planned: chf(planned), left: chf('0'), ...more,
  }
}

function budget(lines: BudgetLine[], month?: [amount: string, spent: string, planned: string, left: string]): Budget {
  return {
    id: 'b', name: 'Home', currency: 'CHF', owner_id: 'u', mine: true, account_ids: [], lines,
    ...(month && {
      month: { from: '2026-12-01', to: '2026-12-31', lines: [], amount: chf(month[0]), spent: chf(month[1]), planned: chf(month[2]), left: chf(month[3]) },
    }),
  }
}

/** The verdict as plain text, each excess with its line. */
const said = (b: Budget) => {
  const v = verdict(b)
  if (v.kind === 'within') return ['within']
  const over = v.over.map((o) => `${o.line.id} ${o.by.amount} ${o.by.currency}`)
  return v.kind === 'above' ? ['above', v.by?.amount, ...over] : ['except', ...over]
}

describe('verdict', () => {
  it('is within when nothing is over', () => {
    expect(said(budget([line('all', '4500', '3100', '900')], ['4500', '3100', '900', '500']))).toEqual(['within'])
  })
  it('names the lines that spent and planned take over their amount, while the whole holds', () => {
    const lines = [line('all', '4300', '2900', '900'), line('restaurants', '160', '150', '50')]
    expect(said(budget(lines, ['4460', '3050', '950', '460']))).toEqual(['except', 'restaurants 40 CHF'])
  })
  it('counts what is carried in what a line allows', () => {
    expect(said(budget([line('a', '100', '110', '0', { carried: chf('10') })], ['110', '110', '0', '0']))).toEqual(['within'])
    expect(said(budget([line('a', '100', '90', '0', { carried: chf('-20') })]))).toEqual(['above', undefined, 'a 10 CHF'])
  })
  it('says by how much the month is above', () => {
    expect(said(budget([line('all', '4500', '4000', '620')], ['4500', '4000', '620', '-120']))).toEqual(['above', '120', 'all 120 CHF'])
  })
  it('says above without a sum when there is no month', () => {
    const yearly = line('insurance', '1200', '1300', '0', { unit: 'year' })
    expect(said(budget([yearly]))).toEqual(['above', undefined, 'insurance 100 CHF'])
    expect(said(budget([line('a', '10', '10')]))).toEqual(['within'])
  })
  it('leaves out income and inactive lines', () => {
    const lines = [line('salary', '10', '20', '0', { side: 'received' }), line('ended', '10', '20', '0', { active: false })]
    expect(said(budget(lines))).toEqual(['within'])
  })
})

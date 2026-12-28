import { expect, test } from 'vitest'
import type { components } from '../api/schema'
import { D } from '../money/money'
import { flows, place, wrap, type Band } from './flows'

type Row = components['schemas']['ReportRow']

const money = (amount: string) => ({ amount, currency: 'CHF' })
const row = (name: string, amount: string, more: Partial<Row> = {}): Row => ({ id: name, name, total: money(amount), count: 1, ...more })
const section = (amounts: Record<string, string>) => {
  const rows = Object.entries(amounts).map(([name, amount]) => row(name, amount))
  return { total: money(rows.reduce((sum, r) => sum.plus(r.total.amount), new D(0)).toFixed(2)), rows }
}
const report = (received: Record<string, string>, spent: Record<string, string>) => ({
  currency: 'CHF',
  received: section(received),
  spent: section(spent),
})
const sum = (bands: Band[]) => bands.reduce((s, b) => s.plus(b.amount), new D(0)).toFixed(2)
const nine = Object.fromEntries(Array.from('ABCDEFGHI', (name, i) => [name, String(900 - 100 * i)]))

test('balances with what is left', () => {
  const { left, right, total } = flows(report({ Salaire: '6500', Autres: '500' }, { Logement: '1800', Courses: '900' }))
  expect(right.at(-1)).toMatchObject({ kind: 'rest', amount: '4300.00' })
  expect([sum(left), sum(right), total]).toEqual(['7000.00', '7000.00', '7000.00'])
})

test('takes from the reserves when more is spent', () => {
  expect(flows(report({ Salaire: '1000' }, { Voyage: '1500' })).left.at(-1)).toMatchObject({ kind: 'reserves', amount: '500.00' })
})

test('moves a category of net refunds to the other side', () => {
  const { left, right } = flows(report({ Salaire: '1000' }, { Courses: '300', Habits: '-50' }))
  expect(left.at(-1)).toMatchObject({ kind: 'refunded', amount: '50.00' })
  expect(sum(left)).toBe(sum(right))
})

test('keeps seven bands a side, the smallest together', () => {
  const { right } = flows(report({}, nine))
  expect(right).toHaveLength(7)
  expect(right.at(-1)).toMatchObject({ kind: 'others', amount: '600.00' })
  expect(right.at(-1)!.within).toHaveLength(3)
})

test('counts what is left among the seven', () => {
  const { right } = flows(report({ Salaire: '9000' }, nine))
  expect(right.map((b) => b.kind).slice(-2)).toEqual(['others', 'rest'])
  expect(right).toHaveLength(7)
})

test('has nothing to show of nothing', () => {
  expect(flows(report({}, { Courses: '0' }))).toEqual({ left: [], right: [], total: '0.00' })
})

test('unfolds a category only when its parts add up to its band', () => {
  const under = (...amounts: string[]) => amounts.map((a, i) => row(`sub${i}`, a))
  const spent = { total: money('90'), rows: [row('Food', '90', { children: under('70', '20', '0') }), row('Mixed', '10', { children: under('15', '-5') })] }
  const { right } = flows({ currency: 'CHF', received: section({ S: '100' }), spent })
  expect(right[0].within?.map((r) => r.total.amount)).toEqual(['70', '20'])
  expect(right[1].within).toBeUndefined()
})

test('gives the smallest band a size that a finger finds, inside the height', () => {
  const placed = place(flows(report({}, { A: '99999', B: '1' })).right, 300, 4, 24)
  expect(placed.at(-1)!.size).toBe(24)
  expect(placed.at(-1)!.y + placed.at(-1)!.size).toBeLessThanOrEqual(300)
})

test('writes a name on two lines at a word, and cuts only what still does not fit', () => {
  expect(wrap('Logement')).toEqual(['Logement'])
  expect(wrap('Pris sur les réserves')).toEqual(['Pris sur les', 'réserves'])
  expect(wrap('Sans sous-catégorie')).toEqual(['Sans', 'sous-catégorie'])
  expect(wrap('Taken from reserves')).toEqual(['Taken from', 'reserves'])
  expect(wrap('Without subcategory')).toEqual(['Without', 'subcategory'])
  expect(wrap('Charges de copropriété et conciergerie')).toEqual(['Charges de', 'copropriété et…'])
  expect(wrap('Anticonstitutionnellement')).toEqual(['Anticonstitutio', 'nnellement'])
})

test('gives each band the size that its own lines need', () => {
  const [a, b] = place(flows(report({}, { A: '99999', B: '1' })).right, 300, 4, (band) => (band.row!.name === 'B' ? 49 : 34))
  expect([b.size, a.size + 4 + b.size <= 300]).toEqual([49, true])
})

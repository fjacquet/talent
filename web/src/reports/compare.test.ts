import { expect, test } from 'vitest'
import type { components } from '../api/schema'
import { compare, ungrouped } from './compare'

type Report = components['schemas']['SpendingReport']
type Row = components['schemas']['ReportRow']

const money = (amount: string, currency = 'CHF') => ({ amount, currency })
const row = (id: string, amount: string, more: Partial<Row> = {}): Row => ({ id, name: id, total: money(amount), count: 1, ...more })
const report = (currency: string, total: string, rows: Row[]): Report => ({
  currencies: [{ currency, spent: { total: money(total, currency), rows }, received: { total: money('0.00', currency), rows: [] } }],
})

test('both sides row by row, what is on one alone, a refund', () => {
  const now = report('CHF', '50.00', [row('food', '70.00'), row('refunded', '-20.00')])
  const before = report('CHF', '100.10', [row('food', '40.10'), row('gone', '60.00')])
  const [chf] = compare(now, before, 'spent').currencies
  expect(chf.total).toEqual({ now: '50.00', before: '100.10', difference: '-50.1' })
  expect(chf.rows.map((r) => [r.row.id, r.now, r.before, r.difference])).toEqual([
    ['food', '70.00', '40.10', '29.9'],
    ['refunded', '-20.00', undefined, '-20'],
    ['gone', undefined, '60.00', '-60'],
  ])
})

test('each currency apart, one side only included', () => {
  const out = compare(report('CHF', '1.00', [row('a', '1.00')]), report('EUR', '2.00', [{ ...row('a', '2.00'), total: money('2.00', 'EUR') }]), 'spent')
  expect(out.currencies.map((c) => [c.currency, c.total.now, c.total.before])).toEqual([
    ['CHF', '1.00', undefined],
    ['EUR', undefined, '2.00'],
  ])
})

test('subcategories on one side only: what was direct on the other is said so', () => {
  const now = report('CHF', '30.00', [row('food', '30.00', { children: [row('bio', '20.00'), row('food', '10.00', { direct: true })] })])
  const before = report('CHF', '5.00', [row('food', '5.00')])
  const [food] = compare(now, before, 'spent').currencies[0].rows
  expect(food.children!.map((r) => [r.row.id, r.row.direct ?? false, r.now, r.before])).toEqual([
    ['bio', false, '20.00', undefined],
    ['food', true, '10.00', '5.00'],
  ])
})

test('subcategories before only: the row still takes them with it', () => {
  const now = report('CHF', '5.00', [row('food', '5.00')])
  const before = report('CHF', '40.00', [row('food', '40.00', { children: [row('bio', '30.00'), row('food', '10.00', { direct: true })] })])
  expect(compare(now, before, 'spent').currencies[0].rows[0].row.children).toBeDefined()
})

test('a currency that no figure holds on one side is only named', () => {
  const out = compare({ currencies: [], out_of_range: ['CHF'] }, report('CHF', '1.00', [row('a', '1.00')]), 'spent')
  expect(out).toEqual({ currencies: [], outOfRange: ['CHF'] })
})

test('an alias that took one payee alone is shown as that payee, else with its payees', () => {
  const alias = (amount: string, children: Row[]) => row('coop', amount, { alias: true, children })
  const now = report('CHF', '30.00', [alias('30.00', [row('sion', '30.00')])])
  expect(compare(now, now, 'spent').currencies[0].rows.map((r) => r.row.id)).toEqual(['sion'])
  const before = report('CHF', '5.00', [alias('5.00', [row('bulle', '5.00')])])
  const [both] = compare(now, before, 'spent').currencies[0].rows
  expect([both.row.id, both.now, both.before, both.children?.map((c) => c.row.id)]).toEqual(['coop', '30.00', '5.00', ['sion', 'bulle']])
})

test('without the aliases, each payee has its row, by size', () => {
  const rows = [row('coop', '30.00', { alias: true, children: [row('sion', '25.00'), row('bulle', '5.00')] }), row('kiosk', '10.00'), row('food', '2.00', { children: [row('fruit', '2.00')] })]
  expect(ungrouped(rows).map((r) => r.id)).toEqual(['sion', 'kiosk', 'bulle', 'food'])
})

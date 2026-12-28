import { describe, expect, test } from 'vitest'
import { bankRows, likely, nextToLink } from './sides'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const on = (op: string, lines: [string, string, string][]) => ({
  operation: { id: op },
  lines: lines.map(([id, date, amount]) => ({ id, date, amount: chf(amount), text: id })),
})

describe('the lines of the bank of a statement', () => {
  const view = {
    items: [
      on('a', [['whole', '2026-01-05', '-20.00']]),
      // One line on two operations, and part of an open one.
      on('b', [['shared', '2026-01-09', '-100.00'], ['open', '2026-01-02', '-10.00']]),
      on('c', [['shared', '2026-01-09', '-50.00']]),
    ],
    unlinked: [
      { id: 'open', date: '2026-01-02', amount: chf('-30.00'), left: chf('-20.00'), text: 'open' },
      { id: 'alone', date: '2026-01-07', amount: chf('-7.00'), left: chf('-7.00'), text: 'alone' },
    ],
  }
  const rows = bankRows(view)

  test('one row for a line, those to link first, each latest first', () => {
    expect(rows.map((r) => [r.id, r.amount.amount, r.left?.amount, r.operations.join()])).toEqual([
      ['alone', '-7.00', '-7.00', ''],
      ['open', '-30.00', '-20.00', 'b'],
      ['shared', '-150', undefined, 'b,c'],
      ['whole', '-20', undefined, 'a'],
    ])
  })

  test('the line to link after one, around the end, and none when it was the last', () => {
    expect(nextToLink(rows, 'alone')).toBe('open')
    expect(nextToLink(rows, 'open')).toBe('alone')
    expect(nextToLink(rows.slice(1), 'open')).toBeUndefined()
  })
})

test('likely: what is left of the line, at most three days away', () => {
  const candidate = (id: string, left: string, date: string) => ({ operation: { id, operated_on: date }, left: chf(left) })
  const line = { date: '2026-01-10', left: chf('-7.00') }
  const found = likely(line, [
    candidate('near', '-7.00', '2026-01-07'),
    candidate('far', '-7.00', '2026-01-06'),
    candidate('other', '-7.50', '2026-01-10'),
    candidate('same', '-7', '2026-01-13'),
  ])
  expect(found.map((c) => c.operation.id)).toEqual(['near', 'same'])
})

import { expect, test } from 'vitest'
import type { Operation } from '../api/client'
import { fits, tickable } from './filing'

const op = (more: Partial<Operation> = {}) =>
  ({ state: 'posted', amount: { amount: '-1', currency: 'CHF' }, splits: [{ kind: 'category' }], ...more }) as Operation
const mine = { level: 'edit', closed: false } as const

test('what cannot be changed with others is not offered', () => {
  expect(tickable(op(), mine)).toBe(true)
  expect(tickable(op({ status: 'locked' }), mine)).toBe(true)
  expect(tickable(op(), { ...mine, level: 'read' })).toBe(false)
  expect(tickable(op(), { ...mine, closed: true })).toBe(false)
  expect(tickable(op(), undefined)).toBe(false)
  expect(tickable(op({ transfer: {} as Operation['transfer'] }), mine)).toBe(false)
  expect(tickable(op({ trade: {} as Operation['trade'] }), mine)).toBe(false)
  expect(tickable(op({ state: 'cancelled' }), mine)).toBe(false)
  const schedule = { id: 'x', day: '2026-01-01', remind_days: 0 }
  expect(tickable(op({ state: 'planned', schedule }), mine)).toBe(false)
  expect(tickable(op({ state: 'planned', schedule: { ...schedule, apart: true } }), mine)).toBe(true)
  expect(tickable(op({ schedule }), mine)).toBe(true)
})

test('several lines have no single category, and a project has one currency', () => {
  const several = op({ splits: [{ kind: 'category' }, { kind: 'category' }] as Operation['splits'] })
  expect(fits(op(), 'category')).toBe(true)
  expect(fits(several, 'category')).toBe(false)
  expect(fits(several, { currency: 'CHF' })).toBe(true)
  expect(fits(op(), { currency: 'EUR' })).toBe(false)
  // Out of any project, whatever the currency.
  expect(fits(op(), {})).toBe(true)
})

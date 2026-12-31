import { expect, test } from 'vitest'
import type { Operation } from '../api/client'
import { fits, movable, tickable, unfiled } from './filing'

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

test('what cannot become a transfer with an account is left out', () => {
  const to = { id: 'savings', currency: 'CHF' }
  const from = (more: Partial<Operation> = {}) => op({ account_id: 'current', ...more })
  expect(movable(from(), to)).toBe(true)
  expect(movable(from({ state: 'planned' }), to)).toBe(false)
  expect(movable(from({ status: 'locked' }), to)).toBe(false)
  expect(movable(from({ project_id: 'p' }), to)).toBe(false)
  expect(movable(from({ account_id: 'savings' }), to)).toBe(false)
  expect(movable(from({ amount: { amount: '-1', currency: 'EUR' } }), to)).toBe(false)
  expect(movable(from({ splits: [{ kind: 'category' }, { kind: 'category' }] as Operation['splits'] }), to)).toBe(false)
})

test('the known names file only what has no category', () => {
  expect(unfiled(op())).toBe(true)
  expect(unfiled(op({ splits: [{ kind: 'category', category_id: 'c' }] as Operation['splits'] }))).toBe(false)
  expect(unfiled(op({ splits: [{ kind: 'category' }, { kind: 'category' }] as Operation['splits'] }))).toBe(false)
})

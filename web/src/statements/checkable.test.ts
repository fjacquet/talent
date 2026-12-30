import { expect, test } from 'vitest'
import { checkable } from './checkable'

test('an account of securities is not checked with the bank, the others are', () => {
  expect(checkable({ type: 'invest' })).toBe(false)
  for (const type of ['current', 'savings', 'cash', 'card', 'asset', 'loan'] as const) expect(checkable({ type })).toBe(true)
})

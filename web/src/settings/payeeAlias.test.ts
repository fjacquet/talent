import { expect, test } from 'vitest'
import { begins, startsOf } from './payeeAlias'

test('the starts are read by line or comma, once each', () => {
  expect(startsOf("Coop, COOP-\nMcDonald's\n\n,")).toEqual(['coop', 'mcdonald s'])
})

test('a name begins with whole words', () => {
  const taken = ['COOP-2231 Montreux', 'Coop', 'Coop Prontò', 'Coopérative du Lac', 'Pharmacie Coop'].map((n) => begins(n, ['coop']))
  expect(taken).toEqual([true, true, true, false, false])
  expect(begins('Coop', [])).toBe(false)
  expect(begins('Coop Vitality Sion', ['coop'], ['coop vitality'])).toBe(false)
  expect(begins('Coop Vitality Sion', ['coop vitality'], ['coop'])).toBe(true)
})

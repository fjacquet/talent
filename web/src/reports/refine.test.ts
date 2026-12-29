import { expect, test } from 'vitest'
import { refinements } from './refine'

test('the folded panel says what is chosen, and only that', () => {
  expect(refinements('category', '', undefined)).toEqual([])
  expect(refinements('payee', 'previous', undefined)).toEqual([['refinedByPayee'], ['refinedPrevious']])
  expect(refinements('account', 'year', 2)).toEqual([['refinedByAccount'], ['refinedYear'], ['chosenAccounts', { count: 2 }]])
})

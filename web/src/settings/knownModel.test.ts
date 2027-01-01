import { expect, test } from 'vitest'
import { decisions, doubtKey, firstChanges, otherwise, pastOffered, searching, type Doubt, type Label, type Selection } from './knownModel'

const doubt = (more: Partial<Doubt> = {}): Doubt => ({
  payee_id: 'p',
  name: 'Kiosque Exemple',
  sense: 'expense',
  known_category_id: 'was',
  chosen_category_id: 'now',
  count: 1,
  total: 3,
  ...more,
})

test('past operations go along, unless unticked, once only, or none is left behind', () => {
  expect(decisions([doubt()], 'all', new Set())).toEqual([
    { payee_id: 'p', sense: 'expense', category_id: 'now', known_category_id: 'was', once: false, back: false, past: true },
  ])
  expect(decisions([doubt()], 'all', new Set([doubtKey(doubt())]))[0].past).toBe(false)
  expect(decisions([doubt()], 'once', new Set())[0]).toMatchObject({ once: true, back: false, past: false })
  expect(decisions([doubt()], 'back', new Set())[0]).toMatchObject({ once: false, back: true, past: false })
  expect(pastOffered(doubt({ count: 3 }))).toBe(false)
  expect(decisions([doubt({ count: 3 })], 'all', new Set())[0].past).toBe(false)
})

test('the ticked names are dropped when the search changes', () => {
  const label: Label = { kind: 'name', sense: 'expense', label: 'Kiosque Exemple', category_id: 'c' }
  const selection: Selection = { search: 'kio', ticked: new Map([['k', label]]) }
  expect(searching(selection, 'kio ').ticked.size).toBe(1)
  expect(searching(selection, 'kios')).toEqual({ search: 'kios', ticked: new Map() })
})

test('a preview writes out its first changes and counts the others', () => {
  const changes = Array.from({ length: 23 }, () => ({ count: 2 }))
  expect(otherwise(changes)).toBe(46)
  expect(firstChanges(changes).first).toHaveLength(20)
  expect(firstChanges(changes).more).toBe(3)
  expect(firstChanges(changes.slice(0, 2)).more).toBe(0)
})

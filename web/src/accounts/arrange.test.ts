import { expect, test } from 'vitest'
import { arrangement, moved, sections } from './arrange'

const account = (id: string, more = {}) => ({ id, position: 0, hidden: false, closed: false, in_total: true, ...more })
const list = [account('a', { group: 'x' }), account('b'), account('c', { group: 'x' }), account('d', { closed: true })]

test('sections: groups in the order met, then hidden, then closed', () => {
  const hidden = account('h', { hidden: true, group: 'x' })
  expect(sections([...list, hidden]).map((s) => [s.kind, s.group, s.accounts.map((a) => a.id)])).toEqual([
    ['group', 'x', ['a', 'c']],
    ['group', '', ['b']],
    ['hidden', '', ['h']],
    ['closed', '', ['d']],
  ])
})

test('moving swaps with the neighbour of the same section, and the whole view is renumbered', () => {
  expect(moved(list, 'c', -1).map((a) => a.id)).toEqual(['c', 'b', 'a', 'd'])
  expect(moved(list, 'a', -1)).toBe(list)
  expect(arrangement(moved(list, 'c', -1))[0]).toEqual({ account_id: 'c', group: 'x', position: 0, hidden: false, in_total: true })
  expect(arrangement(list).map((a) => a.position)).toEqual([0, 1, 2, 3])
})

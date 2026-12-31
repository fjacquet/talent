import { describe, expect, it } from 'vitest'
import type { Budget } from '../budgets/queries'
import { countTodo, overLines, uncategorisedPath, type Todo } from './model'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const line = (id: string, spent: string) =>
  ({ id, side: 'spent', active: true, amount: chf('100'), spent: chf(spent), from: '2026-01-01', to: '2026-01-31' }) as Budget['lines'][number]
const budget = (id: string, mine: boolean, ...lines: Budget['lines']) => ({ id, mine, lines }) as Budget

const nothing: Todo = { imports: [], uncategorised: { count: 0, from: '2025-03-15', account_ids: ['a', 'b'] }, statements: [], lines: [], late: [], loans: [], claims: [], transfers: 0, names: 0 }

describe('what is left to do', () => {
  const budgets = [budget('mine', true, line('over', '140'), line('within', '100')), budget('theirs', false, line('other', '900'))]

  it('names the lines over of the budgets that one may change', () => {
    expect(overLines(budgets).map((o) => [o.budget.id, o.line.id, o.by.amount])).toEqual([['mine', 'over', '40']])
  })

  it('counts one thing per line of the page', () => {
    expect(countTodo(nothing, [])).toBe(0)
    const todo: Todo = {
      ...nothing,
      imports: [{ account_id: 'a', last: '2026-01-01' }],
      uncategorised: { ...nothing.uncategorised, count: 12 },
      lines: [{ account_id: 'a', count: 3 }, { account_id: 'b', count: 1 }],
      transfers: 9,
      names: 2,
    }
    expect(countTodo(todo, budgets)).toBe(7)
  })

  it('opens the list that the server counted', () => {
    expect(uncategorisedPath(nothing.uncategorised)).toBe('/operations?only=uncategorised&state=posted&from=2025-03-15&among=a%2Cb')
  })
})

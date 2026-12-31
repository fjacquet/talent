// What the page « À faire » and its number are made of: the reading of the server, and the budget lines over.
import type { components } from '../api/schema'
import type { Budget } from '../budgets/queries'
import { verdict } from '../budgets/verdict'

export type Todo = components['schemas']['Todo']

/** The lines over, as the home page judges them, of the budgets that one may change. */
export const overLines = (budgets: Budget[]) =>
  budgets
    .filter((budget) => budget.mine)
    .flatMap((budget) => {
      const said = verdict(budget)
      return said.kind === 'within' ? [] : said.over.map((over) => ({ budget, ...over }))
    })

export const countTodo = (todo: Todo, budgets: Budget[]) =>
  todo.imports.length +
  (todo.uncategorised.count ? 1 : 0) +
  todo.statements.length +
  todo.lines.length +
  todo.late.length +
  todo.loans.length +
  todo.claims.length +
  (todo.transfers ? 1 : 0) +
  (todo.names ? 1 : 0) +
  overLines(budgets).length

/** The list of operations that the server counted. */
export const uncategorisedPath = ({ from, account_ids }: Todo['uncategorised']) =>
  `/operations?${new URLSearchParams({ only: 'uncategorised', state: 'posted', from, among: account_ids.join(',') })}`

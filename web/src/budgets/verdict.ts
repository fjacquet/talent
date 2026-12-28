// Whether a budget holds, spent and still planned together. Pure: the home page and its tests read it.
import { D } from '../money/money'
import type { Budget, BudgetLine } from './queries'

type Money = BudgetLine['amount']
export type Over = { line: BudgetLine; by: Money }
export type Verdict = { kind: 'within' } | { kind: 'except'; over: Over[] } | { kind: 'above'; by?: Money; over: Over[] }

const money = (amount: InstanceType<typeof D>, currency: string): Money => ({ amount: amount.toFixed(), currency })

/** By how much a spending line is above what it allows, carried included; nothing when it holds. */
function excess(line: BudgetLine): Over[] {
  if (line.side !== 'spent' || !line.active || !line.spent) return []
  const by = new D(line.spent.amount)
    .plus(line.planned?.amount ?? '0')
    .minus(line.amount.amount)
    .minus(line.carried?.amount ?? '0')
  return by.gt(0) ? [{ line, by: money(by, line.amount.currency) }] : []
}

export function verdict({ lines, month }: Budget): Verdict {
  const over = lines.flatMap(excess)
  if (month && new D(month.left.amount).lt(0)) return { kind: 'above', by: money(new D(month.left.amount).neg(), month.left.currency), over }
  if (!over.length) return { kind: 'within' }
  // Without monthly lines there is no whole that could still hold.
  return month ? { kind: 'except', over } : { kind: 'above', over }
}

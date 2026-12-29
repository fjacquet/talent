// What of a budget is spoken for before one chooses anything. Pure.
import type { Category } from '../api/queries'
import { D } from '../money/money'
import type { Budget, BudgetLine } from './queries'

const zero = new D(0)

/** The amount of a line for a month, whatever its period. */
export function monthly({ amount, every, unit }: Pick<BudgetLine, 'amount' | 'every' | 'unit'>) {
  const value = new D(amount.amount).div(every)
  return unit === 'week' ? value.times(52).div(12) : unit === 'year' ? value.div(12) : value
}

/**
 * The spending lines a month, fixed or not by the mark of their category, and what the planned income leaves:
 * absent without a line of income. Shares are of the income, or without one, or when it is short, of the spending.
 */
export function committed({ lines }: Pick<Budget, 'lines'>, categories: Map<string, Pick<Category, 'is_fixed'>>) {
  const sum = (kept: (l: BudgetLine) => boolean) => lines.filter((l) => l.active && kept(l)).reduce((all, l) => all.plus(monthly(l)), zero)
  const isFixed = (l: BudgetLine) => !!categories.get(l.category_id ?? '')?.is_fixed
  const fixed = sum((l) => l.side === 'spent' && isFixed(l))
  const adjustable = sum((l) => l.side === 'spent' && !isFixed(l))
  const income = sum((l) => l.side === 'received')
  const spending = fixed.plus(adjustable)
  if (spending.isZero()) return undefined
  const left = income.isZero() ? undefined : income.minus(spending)
  const whole = D.max(income, spending)
  const share = (part: typeof zero) => part.div(whole).toNumber()
  return { fixed, adjustable, left, shares: { fixed: share(fixed), adjustable: share(adjustable), left: left && share(D.max(left, 0)) } }
}

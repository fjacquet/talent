// What the entry screens compute before anything is sent: lines, transfers and the order of categories.
import type Decimal from 'decimal.js'
import type { components } from '../api/schema'
import { parseAmountInput, type AmountError, type Direction } from '../lib/amountInput'
import { evaluate } from '../money/expression'
import { add, D, MoneyError, parseMoney, rate, split, type Money } from '../money/money'

export type SplitInput = components['schemas']['SplitInput']

export type Line = { category: string | null; text: string; kind?: 'category' | 'adjustment'; refund?: boolean; note?: string }

export type Mode = 'amounts' | 'percent'

export const negate = (m: Money) => parseMoney(m.amount.startsWith('-') ? m.amount.slice(1) : `-${m.amount}`, m.currency)

export const isZero = (m: Money) => !/[1-9]/.test(m.amount)

/** A line of an operation: of its direction, unless a minus is typed. */
function lineAmount(text: string, currency: string, direction: Direction) {
  const minus = /^\s*[-−]/
  const way: Direction = minus.test(text) === (direction === 'income') ? 'expense' : 'income'
  return parseAmountInput(text.replace(minus, ''), currency, way)
}

function percentage(text: string): Decimal | undefined {
  try {
    const value = evaluate(text)
    return value.gte(0) && value.lte(100) ? value : undefined
  } catch (error) {
    if (error instanceof MoneyError) return undefined
    throw error
  }
}

/** A credit in a category of expense gives money back to that expense. */
export const refunds = (line: Line, direction: Direction, senses?: Map<string, string>) =>
  line.refund ?? (direction === 'income' && senses?.get(line.category ?? '') === 'expense')

export type Division = {
  /** What each line holds, when it can be read. */
  amounts: (Money | undefined)[]
  errors: (AmountError | undefined)[]
  /** In amounts: what is not yet given to a line. */
  rest?: Money
  percentLeft?: Decimal
  /** Only when everything is given: an empty line is left out. */
  splits?: SplitInput[]
}

export function divide(lines: Line[], mode: Mode, total: Money | undefined, direction: Direction, senses?: Map<string, string>): Division {
  const amounts: (Money | undefined)[] = []
  const errors: (AmountError | undefined)[] = []
  const used = lines.map((line, i) => (line.text.trim() ? i : -1)).filter((i) => i >= 0)
  const result = (): Division => ({ amounts, errors })
  const splits = () =>
    used.map((i): SplitInput => {
      const { category, kind, note } = lines[i]
      return {
        ...(kind === 'adjustment' ? { kind } : { category_id: category }),
        amount: amounts[i]!,
        refund: refunds(lines[i], direction, senses),
        ...(note && { note }),
      }
    })

  if (mode === 'percent') {
    const weights = lines.map((line, i) => {
      if (!line.text.trim()) return undefined
      const w = percentage(line.text)
      if (!w) errors[i] = 'amount'
      return w
    })
    const percentLeft = weights.reduce<Decimal>((left, w) => (w ? left.minus(w) : left), new D(100))
    if (!total || errors.some(Boolean) || !percentLeft.isZero()) return { ...result(), percentLeft }
    split(total, used.map((i) => weights[i]!)).forEach((m, n) => (amounts[used[n]] = m))
    return { ...result(), percentLeft, splits: splits() }
  }

  for (const i of used) {
    const parsed = lineAmount(lines[i].text, total?.currency ?? 'CHF', direction)
    if ('error' in parsed) errors[i] = parsed.error
    else amounts[i] = parsed.amount
  }
  if (!total) return result()
  const rest = amounts.reduce<Money>((left, m) => (m ? add(left, negate(m)) : left), total)
  if (errors.some(Boolean) || !isZero(rest) || used.length === 0) return { ...result(), rest }
  return { ...result(), rest, splits: splits() }
}

/** What a transfer moves. All positive; `received` is what the person typed, between two currencies. */
export function transferParts({ sent, fee, to, received }: { sent: Money; fee?: Money; to: string; received?: Money }) {
  const converted = fee ? add(sent, negate(fee)) : sent
  // Nothing left to move: nothing arrives.
  if (converted.amount.startsWith('-') || isZero(converted)) return {}
  if (to === sent.currency) return { converted, received: converted }
  if (!received || isZero(received)) return { converted }
  return { converted, received, rate: rate(converted, received) }
}

/** The most used first; then the main categories, then the others, each in the order they were made. */
export function categoryOrder<C extends { id: string; parent_id?: string }>(
  categories: C[],
  operations: { splits: { category_id?: string }[] }[],
): C[] {
  const uses = new Map<string, number>()
  for (const { category_id } of operations.flatMap((o) => o.splits)) {
    if (category_id) uses.set(category_id, (uses.get(category_id) ?? 0) + 1)
  }
  return [...categories].sort(
    (a, b) =>
      (uses.get(b.id) ?? 0) - (uses.get(a.id) ?? 0) ||
      Number(!!a.parent_id) - Number(!!b.parent_id) ||
      // Ids are made in order.
      a.id.localeCompare(b.id),
  )
}

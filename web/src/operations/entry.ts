// What the entry screens compute before anything is sent: lines, transfers and the order of categories.
import type Decimal from 'decimal.js'
import type { components } from '../api/schema'
import { parseAmountInput, type AmountError, type Direction } from '../lib/amountInput'
import { evaluate } from '../money/expression'
import { add, D, MoneyError, parseMoney, rate, round, split, type Money } from '../money/money'

export type SplitInput = components['schemas']['SplitInput']

export type Line = { category: string | null; text: string; kind?: 'category' | 'adjustment'; refund?: boolean; note?: string } & Flags

/** Out of reports and budgets, or counted in the period before or after. */
export type Flags = Pick<SplitInput, 'excluded' | 'budget_shift'>

/** What is set, and nothing else: a line without them is written as before. */
export const flags = ({ excluded, budget_shift }: Flags): Flags => ({ ...(excluded && { excluded }), ...(budget_shift && { budget_shift }) })

export type Mode = 'amounts' | 'percent'

export const negate = (m: Money) => parseMoney(m.amount.startsWith('-') ? m.amount.slice(1) : `-${m.amount}`, m.currency)

export const isZero = (m: Money) => !/[1-9]/.test(m.amount)

/** A calculation still being typed: not yet a mistake. */
export const unfinished = (text: string) => /[-+−*×/÷(.,]\s*$/.test(text)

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
        ...flags(lines[i]),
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
  let rest = total
  for (const i of used) {
    const m = amounts[i]
    if (!m) continue
    try {
      rest = add(rest, negate(m))
    } catch (error) {
      if (!(error instanceof MoneyError)) throw error
      // Past what an amount holds: said on the line, and no rest that would look complete.
      errors[i] = 'range'
      return result()
    }
  }
  if (errors.some(Boolean) || !isZero(rest) || used.length === 0) return { ...result(), rest }
  return { ...result(), rest, splits: splits() }
}

/** The same split written the other way, without signs; undefined when that would lose something. */
export function convert(lines: Line[], to: Mode, total: Money | undefined, direction: Direction): Line[] | undefined {
  if (lines.every((line) => !line.text.trim())) return lines
  if (!total || isZero(total)) return undefined
  const { amounts, errors, splits } = divide(lines, to === 'percent' ? 'amounts' : 'percent', total, direction)
  if (errors.some(Boolean)) return undefined
  const write = (text: (string | undefined)[]) => lines.map((line, i) => ({ ...line, text: text[i] ?? '' }))

  if (to === 'amounts') {
    return write(
      lines.map((line, i) => {
        if (!line.text.trim()) return undefined
        const m = splits ? amounts[i]! : round(new D(total.amount).times(evaluate(line.text)).div(100), total.currency)
        return (direction === 'expense' ? negate(m) : m).amount
      }),
    )
  }
  const shares = amounts.map((m) => m && new D(m.amount).div(total.amount).times(100))
  if (shares.some((share) => share && (share.lt(0) || share.gt(100)))) return undefined
  if (!splits) return write(shares.map((share) => share?.toDecimalPlaces(2).toString()))
  // Whole: the shares must make 100 exactly.
  const used = shares.flatMap((share, i) => (share ? [i] : []))
  const parts = split({ amount: '100.00', currency: 'CHF' }, used.map((i) => shares[i]!))
  return write(lines.map((_, i) => (used.includes(i) ? new D(parts[used.indexOf(i)].amount).toString() : undefined)))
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

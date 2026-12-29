import type Decimal from 'decimal.js'
import { shiftDate, shiftMonth } from '../lib/dateInput'
import { D } from '../money/money'

type Amount = { amount: string; currency: string }
type Figures = { amount: Amount; carried?: Amount; spent?: Amount }

/** What a period allows, carried included. */
export const room = ({ amount, carried }: Pick<Figures, 'amount' | 'carried'>) => new D(amount.amount).plus(carried?.amount ?? '0')

/** What is left once the planned is paid too: below zero, the line is over. */
export const rest = (line: Figures & { planned?: Amount }) =>
  room(line).minus(line.spent?.amount ?? '0').minus(line.planned?.amount ?? '0')

/** The lines to look at first: the furthest over, then the most used; income and inactive ones last. */
export function tightest<T extends Figures & { planned?: Amount; side: string; active: boolean }>(lines: T[]): T[] {
  const watched = (l: T) => l.side === 'spent' && l.active
  const over = (l: T) => D.max(rest(l).negated(), 0)
  const share = (l: T) => {
    const used = new D(l.spent?.amount ?? '0').plus(l.planned?.amount ?? '0')
    return used.lte(0) ? 0 : used.div(D.max(room(l), 0)).toNumber()
  }
  const ranked = lines.filter(watched).sort((a, b) => over(b).cmp(over(a)) || share(b) - share(a) || 0)
  return [...ranked, ...lines.filter((l) => !watched(l))]
}

/** A day well inside each of the three periods before the one that starts on from, the oldest first. */
export function periodsBefore({ from, every, unit }: { from: string; every: number; unit: string }) {
  const months = unit === 'year' ? 12 * every : every
  return [3, 2, 1].map((back) =>
    // Near the middle: a start at the end of a month drifts by a few days, and stays inside.
    unit === 'week' ? shiftDate(from, -7 * every * back) : shiftDate(shiftMonth(from, -months * back), 14 * months),
  )
}

/** How much of what there is to spend is spent: 1 is all of it. Undefined without figures. */
export function progress({ amount, carried, spent }: Figures) {
  if (!spent) return undefined
  const allowed = room({ amount, carried })
  const used = new D(spent.amount)
  if (used.lte(0)) return 0
  return allowed.lte(0) ? Infinity : used.div(allowed).toNumber()
}

/** 80 % and 100 % of what is spent; what is received is not warned about. */
export function warning(line: Figures & { side: string; active: boolean }): 'near' | 'over' | undefined {
  if (line.side !== 'spent' || !line.active) return undefined
  const share = progress(line)
  if (share === undefined || share < 0.8) return undefined
  return share < 1 ? 'near' : 'over'
}

const days = (from: string, to: string) => (Date.parse(to) - Date.parse(from)) / 86_400_000 + 1

/** The share of the period that is over at the end of today; undefined when today is not in it. */
export function elapsed(from: string, to: string, today: string) {
  return today < from || today > to ? undefined : days(from, today) / days(from, to)
}

/** The amount when there is something to say: neither absent nor zero. */
export const some = <T extends Amount>(value: T | undefined) => (value && !new D(value.amount).isZero() ? value : undefined)

/** The dates of a period that is not the calendar month of the day shown, which is then said. */
export function otherDays(period: { from: string; to: string } | undefined, month: { from: string; to: string }) {
  return period && (period.from !== month.from || period.to !== month.to) ? period : undefined
}

/** What one press adds to what a goal has set aside: what is left on its account, up to what it still lacks. */
export function toTake(left: Decimal, target: Decimal | undefined, aside: Decimal): Decimal | undefined {
  const take = target ? D.min(left, target.minus(aside)) : left
  return take.gt(0) ? take : undefined
}

/** What the provisions and the dated goals still ask for this month, one sum per currency. */
export function toSetAside(goals: { asked_this_month?: Amount }[]): Amount[] {
  const sums = new Map<string, Decimal>()
  for (const { asked_this_month: asked } of goals) {
    if (!asked) continue
    sums.set(asked.currency, (sums.get(asked.currency) ?? new D(0)).plus(asked.amount))
  }
  return [...sums].map(([currency, sum]) => ({ amount: sum.toString(), currency }))
}

type Series = {
  id: string
  account_id: string
  to_account_id?: string
  amount: Amount
  payee?: string
  note?: string
  every: number
  unit: string
  start: string
  until?: string
  count?: number
  ended: boolean
}

/** The expenses that come back every two months or more and have no provision of their name. */
export function proposals(series: Series[], goals: { name: string; every_months?: number }[], today: string) {
  const key = (name: string) => name.trim().toLocaleLowerCase()
  const provided = new Set(goals.filter((g) => g.every_months).map((g) => key(g.name)))
  return series.flatMap((s) => {
    const every = s.unit === 'month' ? s.every : s.unit === 'year' ? 12 * s.every : 0
    const name = (s.payee || s.note || '').trim()
    if (every < 2 || every > 120 || s.ended || s.to_account_id || !name || provided.has(key(name))) return []
    if (!new D(s.amount.amount).isNegative()) return []
    // Each day is counted from the start, so that a 31st stays one after a short month.
    let k = 0
    while (shiftMonth(s.start, k * every) < today) k++
    const due = shiftMonth(s.start, k * every)
    if ((s.until && due > s.until) || (s.count && k >= s.count)) return []
    const amount = { amount: new D(s.amount.amount).abs().toString(), currency: s.amount.currency }
    return [{ id: s.id, name, every, due, account: s.account_id, amount }]
  })
}

export type Proposal = ReturnType<typeof proposals>[number]

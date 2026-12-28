// What the screens of repeating operations compute. Dates are civil days, "2027-03-31".
import type { Operation } from '../api/client'
import type { components } from '../api/schema'
import { parseAmountInput } from '../lib/amountInput'
import { shiftDate } from '../lib/dateInput'
import { dayOf } from '../operations/OperationRow'

export type Schedule = components['schemas']['Schedule']
export type Unit = Schedule['unit']

export const isLate = (o: Operation, today: string) => dayOf(o) < today

const oldestFirst = (a: Operation, b: Operation) => dayOf(a).localeCompare(dayOf(b))

/** The planned operations to speak of today: the late ones, and those within the reminder of their series. */
export const due = (planned: Operation[], today: string) =>
  planned.filter((o) => dayOf(o) <= shiftDate(today, o.schedule?.remind_days ?? 0)).sort(oldestFirst)

/** What is planned up to days from today, the late included. */
export const within = (planned: Operation[], today: string, days: number) =>
  planned.filter((o) => dayOf(o) <= shiftDate(today, days)).sort(oldestFirst)

/** What comes, by month and oldest first: the written operations, then the days only computed. */
export function byMonth<T extends { day: string }>(operations: Operation[], later: T[]) {
  const months = new Set([...operations.map((o) => dayOf(o).slice(0, 7)), ...later.map((l) => l.day.slice(0, 7))])
  return [...months].sort().map((month) => ({
    month,
    operations: operations.filter((o) => dayOf(o).startsWith(month)).sort(oldestFirst),
    later: later.filter((l) => l.day.startsWith(month)).sort((a, b) => a.day.localeCompare(b.day)),
  }))
}

export type RuleDraft = { every: string; unit: Unit; until: string; count: string; tolerance: string; auto: boolean; remind: number }

export function ruleDraft(s?: Schedule, language = 'en'): RuleDraft {
  const tolerance = s && /[1-9]/.test(s.tolerance.amount) ? s.tolerance.amount : ''
  return {
    every: String(s?.every ?? 1),
    unit: s?.unit ?? 'month',
    until: s?.until ?? '',
    count: s?.count ? String(s.count) : '',
    tolerance: language === 'fr' ? tolerance.replace('.', ',') : tolerance,
    auto: s?.auto_confirm ?? false,
    remind: s?.remind_days ?? 0,
  }
}

const whole = (text: string) => (/^\s*\d{1,4}\s*$/.test(text) ? Number(text) : 0)

/** The rule as the API takes it, or the name of the field that cannot be read. */
export function ruleBody(d: RuleDraft, currency: string) {
  const every = whole(d.every)
  if (every < 1 || every > 1000) return 'every' as const
  const count = d.count.trim() ? whole(d.count) : 0
  if (d.count.trim() && (count < 1 || count > 1000)) return 'count' as const
  const tolerance = d.tolerance.trim() ? parseAmountInput(d.tolerance, currency, 'income') : undefined
  if (tolerance && 'error' in tolerance) return 'tolerance' as const
  return {
    every,
    unit: d.unit,
    ...(d.until && { until: d.until }),
    ...(count && { count }),
    ...(tolerance && { tolerance: tolerance.amount }),
    auto_confirm: d.auto,
    remind_days: d.remind,
  }
}

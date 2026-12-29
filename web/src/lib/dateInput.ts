import { short } from '../i18n'

// Civil dates as YYYY-MM-DD. All arithmetic is in UTC, so that no time zone can move a day.

const format = (year: number, month: number, day: number) =>
  `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`

const parts = (date: string) => date.split('-').map(Number) as [number, number, number]

function utc(year: number, month: number, day: number): Date {
  const date = new Date(0)
  date.setUTCFullYear(year, month - 1, day) // Date.UTC would take year 26 for 1926
  return date
}

// Day 0 of the next month is the last of this one.
const daysIn = (year: number, month: number) => utc(year, month + 1, 0).getUTCDate()

/** "18", "1804", "180426", "18.4", "18/04", "18.04.2026"; what is not said is that of today. */
export function parseDateInput(input: string, today: string): string | null {
  const text = input.trim()
  const m =
    /^([0-9]{1,2})()()$/.exec(text) ??
    /^([0-9]{2})([0-9]{2})([0-9]{2})?$/.exec(text) ??
    /^([0-9]{1,2})[.]([0-9]{1,2})(?:[.]([0-9]{2}|[0-9]{4}))?$/.exec(text) ??
    /^([0-9]{1,2})[/]([0-9]{1,2})(?:[/]([0-9]{2}|[0-9]{4}))?$/.exec(text)
  if (!m) return null
  const [thisYear, thisMonth] = parts(today)
  const day = Number(m[1])
  const month = m[2] ? Number(m[2]) : thisMonth
  const year = m[3] ? Number(m[3]) + (m[3].length === 2 ? 2000 : 0) : thisYear
  if (month < 1 || month > 12 || day < 1 || day > daysIn(year, month)) return null
  return format(year, month, day)
}

export function shiftDate(date: string, days: number): string {
  const [year, month, day] = parts(date)
  const d = utc(year, month, day + days)
  return format(d.getUTCFullYear(), d.getUTCMonth() + 1, d.getUTCDate())
}

/** The same day of another month, or its last day when it is shorter. */
export function shiftMonth(date: string, months: number): string {
  const [year, month, day] = parts(date)
  const first = utc(year, month + months, 1)
  const [y, m] = [first.getUTCFullYear(), first.getUTCMonth() + 1]
  return format(y, m, Math.min(day, daysIn(y, m)))
}

/** Today in the person's own time zone. */
export const today = (now = new Date()) => format(now.getFullYear(), now.getMonth() + 1, now.getDate())

/** The first and last day of the month of a date. */
export function monthOf(date: string) {
  const from = `${date.slice(0, 8)}01`
  return { from, to: shiftDate(shiftMonth(from, 1), -1) }
}

/** A civil date in words, such as "Friday 25 December". */
export const dateText = (date: string, language: string, options: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(language, { ...options, timeZone: 'UTC' }).format(new Date(`${date}T00:00:00Z`))

const ordinals: Record<string, string> = { one: 'st', two: 'nd', few: 'rd', other: 'th' }

/** A day of a month in figures, as said after "the": 1st, 2nd; in French 1er, then the number alone; 1. in German; 1° in Italian. */
export function ordinalDay(day: number, language: string) {
  switch (short(language)) {
    case 'fr':
      return `${day}${day === 1 ? 'er' : ''}`
    case 'de':
      return `${day}.`
    case 'it':
      return `${day}${day === 1 ? '°' : ''}`
  }
  return `${day}${ordinals[new Intl.PluralRules('en', { type: 'ordinal' }).select(day)]}`
}

// The scale of a curve: the round values on its side and the months under it.
import { monthOf, shiftMonth } from '../lib/dateInput'
import { amountsHidden } from '../theme'

/** Writes the values of the side of a curve of amounts; none while they are hidden. */
export function moneyTick(language: string): ((value: number) => string) | undefined {
  if (amountsHidden()) return undefined
  const format = new Intl.NumberFormat(language, { maximumFractionDigits: 18 })
  // Written from the text of the number, which says 0.3 where the float holds a hair less.
  return (value) => format.format(String(value) as `${number}`)
}

/** 3 to most round values, 1, 2, 2.5 or 5 times a power of ten apart, that hold low and high. */
export function ticks(low: number, high: number, most = 6): number[] {
  // A flat line gets room on each side of it.
  const pad = low === high ? Math.abs(low) / 10 || 1 : 0
  const [from, to] = [low - pad, high + pad]
  for (let power = Math.floor(Math.log10((to - from) / most)) - 1; ; power++) {
    for (const unit of [10, 20, 25, 50]) {
      const step = unit * 10 ** (power - 1)
      const first = Math.floor(from / step)
      const count = Math.ceil(to / step) - first + 1
      // Written in decimals and read back: a product of floats would say 0.30000000000000004.
      if (count <= most) return Array.from({ length: count }, (_, i) => Number(`${(first + i) * unit}e${power - 1}`))
    }
  }
}

/**
 * The first days of months under a line over days, evenly spaced so that most hold them: every 1, 2, 3, 4
 * or 6 months, then every year or several. Beyond two years, years only.
 */
export function monthMarks(days: string[], most: number): { day: string; label: 'month' | 'year' }[] {
  const [from, to] = [days[0], days[days.length - 1]]
  const firsts: string[] = []
  for (let day = monthOf(from).from; day <= to; day = shiftMonth(day, 1)) if (day >= from) firsts.push(day)
  const month = (day: string) => Number(day.slice(0, 4)) * 12 + Number(day.slice(5, 7)) - 1
  let step = to > shiftMonth(from, 24) ? 12 : 1
  for (;;) {
    const marks = firsts.filter((day) => month(day) % step === 0)
    // A drawing narrower than its scale asks less than none.
    if (marks.length <= Math.max(0, most)) return marks.map((day) => ({ day, label: step < 12 ? 'month' : 'year' }))
    step = step < 4 ? step + 1 : step === 4 ? 6 : step === 6 ? 12 : step + 12
  }
}

/**
 * The middle of words of that width said about at: moved inwards so that they stay between from and to, and
 * never off the drawing on the left when they are wider than that.
 */
export const centred = (at: number, width: number, from: number, to: number) =>
  Math.max(width / 2, Math.min(to - width / 2, Math.max(from + width / 2, at)))

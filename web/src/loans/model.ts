// The pure part of the loan screens.
import type { paths } from '../api/schema'

export type Loan = paths['/spaces/{space}/accounts/{id}/loan']['get']['responses'][200]['content']['application/json']

/** A loan owes: the balance of its account is minus what is typed and shown as due. */
export const negated = (amount: string) => (amount.startsWith('-') ? amount.slice(1) : /[1-9]/.test(amount) ? `-${amount}` : amount)

/** "1,8" or "1.8", percent a year, up to six decimals and 100; null when it is not that. */
export function parseRate(text: string): string | null {
  const rate = text.trim().replace(',', '.')
  return /^\d{1,3}(\.\d{1,6})?$/.test(rate) && Number(rate) <= 100 ? rate : null
}

/** The transfer that has arrived and is likely this instalment: its amount, within a month of its day. */
export const likely = (transfers: Loan['transfers'], day: string, amount: string) =>
  transfers.find((x) => x.amount.amount === amount && Math.abs(Date.parse(x.date) - Date.parse(day)) <= 31 * 86_400_000)

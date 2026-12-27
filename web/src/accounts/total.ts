// The total of one account of securities: its money and its positions.
import { add, parseMoney, type Money } from '../money/money'

/** Per currency, never across; without `amount` when it cannot be known. */
export function accountTotals(account: { currency: string; balance?: Money; values?: Money[] }) {
  const sums = new Map<string, Money | undefined>([[account.currency, account.balance]])
  for (const value of account.values ?? []) {
    const before = sums.has(value.currency) ? sums.get(value.currency) : parseMoney('0', value.currency)
    try {
      sums.set(value.currency, before && add(before, value))
    } catch {
      sums.set(value.currency, undefined)
    }
  }
  return [...sums.keys()].sort().map((currency): { currency: string; amount?: string } => {
    const sum = sums.get(currency)
    return sum ? { currency, amount: sum.amount } : { currency }
  })
}

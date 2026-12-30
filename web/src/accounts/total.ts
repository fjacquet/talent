// What accounts hold, per currency.
import type { Account } from '../api/queries'
import { add, D, parseMoney, type Money } from '../money/money'

/** The currencies in which something is held: the others take no line, no card and no curve. */
export function heldCurrencies(accounts: Account[]): Set<string> {
  // The accounts that the totals count.
  const counted = accounts.filter((a) => !a.closed && a.in_total)
  const held = new Set<string>()
  for (const { currency, balance, values, unpriced } of counted) {
    // A balance that is absent is too large to be an amount, not nothing.
    if (!balance || !new D(balance.amount).isZero()) held.add(currency)
    for (const v of values ?? []) if (!new D(v.amount).isZero()) held.add(v.currency)
    for (const u of unpriced ?? []) held.add(u.currency)
  }
  // With everything at zero, one stays: a page is never empty.
  if (!held.size && counted.length) held.add(counted[0].currency)
  return held
}

/** The totals that the screens say. */
export function heldTotals({ accounts, totals }: { accounts: Account[]; totals: Money[] }) {
  const held = heldCurrencies(accounts)
  return totals.filter((total) => held.has(total.currency))
}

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

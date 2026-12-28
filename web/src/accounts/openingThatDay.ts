// An entry dated before the account begins had already left, or reached, the balance that was given.
import type { Kind } from '../invest/queries'
import { D, round } from '../money/money'

/** Amounts are unsigned decimals. foreign: a security of another currency, then paid is what the account
 * really paid or received, its fee included. */
export type Moving = { kind: 'expense' | 'income' | Kind; amount?: string; fee?: string; foreign?: boolean; paid?: string }

/** The balance of that day that leaves today's as it is. Null: the entry moves no money, the figure stands.
 * Undefined: the amount is not there yet. */
export function openingThatDay(opening: string, currency: string, { kind, amount, fee, foreign, paid }: Moving): string | null | undefined {
  const sign = kind === 'income' || kind === 'sell' || kind === 'dividend' ? 1 : kind === 'expense' || kind === 'buy' ? -1 : 0
  if (!sign) return null
  const value = foreign ? paid : amount
  if (value === undefined) return undefined
  // A fee adds to what a purchase takes and takes from what a sale or a dividend brings.
  const net = foreign || !fee ? new D(value) : sign < 0 ? new D(value).plus(fee) : new D(value).minus(fee)
  return round(new D(opening).minus(net.times(sign)), currency).amount
}

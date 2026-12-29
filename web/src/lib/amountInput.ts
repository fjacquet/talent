// From the text of the amount field to the signed amount that is sent.
import type Decimal from 'decimal.js'
import { evaluate } from '../money/expression'
import { MoneyError, round, scaleOf, type Money, type MoneyErrorCode } from '../money/money'

/** An amount of the server as a person types it: the comma is the French one. */
export const typedAmount = (amount: string, language: string) => (language === 'fr' ? amount.replace('.', ',') : amount)

export type Direction = 'expense' | 'income'
export type AmountError = MoneyErrorCode | 'minus' | 'negative' | 'range' | 'separators'
export type AmountInput = { amount: Money; calculated: boolean; rounded: boolean } | { error: AmountError }

/** Reads what was typed and rounds it, unless `refuse` objects to its value. */
function read(text: string, currency: string, calculated: boolean, refuse: (value: Decimal) => AmountError | undefined, sign = 1): AmountInput {
  // "1,234.50": which of the two is the decimal sign is not ours to guess.
  if (/[0-9][.,][0-9]+[.,][0-9]/.test(text)) return { error: 'separators' }
  let value: Decimal | undefined
  try {
    const scale = scaleOf(currency)
    value = evaluate(text).times(sign)
    // Counted as typed: "1,200" is a thousand to some, and must not quietly become 1.20.
    if (!calculated && (/[.,]([0-9]+)/.exec(text)?.[1].length ?? 0) > scale) return { error: 'scale' }
    const refused = refuse(value)
    if (refused) return { error: refused }
    const amount = round(value, currency)
    return { amount, calculated, rounded: !value.eq(amount.amount) }
  } catch (error) {
    if (!(error instanceof MoneyError)) throw error
    // Read, then refused: it does not fit an amount.
    return { error: value && error.code === 'amount' ? 'range' : error.code }
  }
}

export function parseAmountInput(text: string, currency: string, direction: Direction): AmountInput {
  // The sign comes from the direction, never from the text.
  if (/^\s*[-−]/.test(text)) return { error: 'minus' }
  const sign = direction === 'expense' ? -1 : 1
  return read(text, currency, /[-+−*×/÷]/.test(text), (value) => (value.times(sign).lt(0) ? 'negative' : undefined), sign)
}

/** The balance an account starts with: unlike an operation, its sign is that of what is typed. */
export function parseBalanceInput(text: string, currency: string): AmountInput {
  // A leading minus alone is the sign of a debt, not a calculation.
  return read(text, currency, /[-+−*×/÷(]/.test(text.replace(/^\s*[-−]/, '')), () => undefined)
}

/** An amount typed in one currency says nothing in another: it is emptied, and said beside its field. Nothing is converted. */
export function inCurrency<T extends { amount: string; was?: string }>(typed: T, from: string, to: string): T {
  return from === to || !typed.amount.trim() ? typed : { ...typed, amount: '', was: `${typed.amount} ${from}` }
}

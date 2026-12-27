// From the text of the amount field to the signed amount that is sent.
import type Decimal from 'decimal.js'
import { evaluate } from '../money/expression'
import { MoneyError, round, scaleOf, type Money, type MoneyErrorCode } from '../money/money'

export type Direction = 'expense' | 'income'
export type AmountError = MoneyErrorCode | 'minus' | 'negative' | 'range' | 'separators'
export type AmountInput = { amount: Money; calculated: boolean; rounded: boolean } | { error: AmountError }

export function parseAmountInput(text: string, currency: string, direction: Direction): AmountInput {
  // The sign comes from the direction, never from the text.
  if (/^\s*[-−]/.test(text)) return { error: 'minus' }
  const calculated = /[-+−*×/÷]/.test(text)
  try {
    const scale = scaleOf(currency)
    const value: Decimal = evaluate(text)
    // Counted as typed: "1,200" is a thousand to some, and must not quietly become 1.20.
    if (!calculated && (/[.,]([0-9]+)/.exec(text)?.[1].length ?? 0) > scale) return { error: 'scale' }
    if (value.isNegative() && !value.isZero()) return { error: 'negative' }
    const amount = round(direction === 'expense' ? value.neg() : value, currency)
    return { amount, calculated, rounded: !value.abs().eq(amount.amount.replace('-', '')) }
  } catch (error) {
    if (error instanceof MoneyError) return { error: error.code }
    throw error
  }
}

/** The balance an account starts with: unlike an operation, its sign is that of what is typed. */
export function parseBalanceInput(text: string, currency: string): AmountInput {
  // "1,234.50": which of the two is the decimal sign is not ours to guess.
  if (/[0-9][.,][0-9]+[.,][0-9]/.test(text)) return { error: 'separators' }
  // A leading minus alone is the sign of a debt, not a calculation.
  const calculated = /[-+−*×/÷(]/.test(text.replace(/^\s*[-−]/, ''))
  let value: Decimal | undefined
  try {
    const scale = scaleOf(currency)
    value = evaluate(text)
    if (!calculated && (/[.,]([0-9]+)/.exec(text)?.[1].length ?? 0) > scale) return { error: 'scale' }
    const amount = round(value, currency)
    return { amount, calculated, rounded: !value.eq(amount.amount) }
  } catch (error) {
    if (!(error instanceof MoneyError)) throw error
    // Read, then refused: it does not fit an amount.
    return { error: value && error.code === 'amount' ? 'range' : error.code }
  }
}

// Quantities and prices: exact decimals, as text.
import { D, round } from '../money/money'

/** What was typed as a plain decimal, with a point; null when it cannot be read without guessing. */
export function parseDecimal(text: string, places = 18): string | null {
  const plain = text.replace(/[\s’']/g, '').replace(',', '.')
  const m = /^[0-9]+(?:\.([0-9]+))?$/.exec(plain)
  return m && (m[1]?.length ?? 0) <= places ? plain : null
}

export const decimalText = (value: string, language: string, least = 0) =>
  // A string keeps every digit: a number would be a float.
  new Intl.NumberFormat(language, { minimumFractionDigits: least, maximumFractionDigits: 18 }).format(value as `${number}`)

/** The amount of a quantity at a price, in the currency. */
export const atPrice = (quantity: string, price: string, currency: string) => round(new D(quantity).times(price), currency).amount

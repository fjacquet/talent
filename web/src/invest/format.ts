// Quantities and prices: exact decimals, as text.
import { D, round } from '../money/money'
import { amountsHidden, mask } from '../theme'

/** What was typed as a plain decimal, with a point; null when it cannot be read without guessing. */
export function parseDecimal(text: string, places = 18): string | null {
  const typed = text.trim()
  // "1 5" is a typing mistake, not 15: a space or an apostrophe stands between groups of three only.
  if (/[\s’']/.test(typed) && !/^[1-9][0-9]{0,2}([\s’'][0-9]{3})+([.,][0-9]+)?$/.test(typed)) return null
  const plain = typed.replace(/[\s’']/g, '').replace(',', '.')
  const m = /^[0-9]+(?:\.([0-9]+))?$/.exec(plain)
  return m && (m[1]?.length ?? 0) <= places ? plain : null
}

export const decimalText = (value: string, language: string, least = 0) =>
  // A string keeps every digit: a number would be a float.
  new Intl.NumberFormat(language, { minimumFractionDigits: least, maximumFractionDigits: 18 }).format(value as `${number}`)

/** What one holds or paid, hidden with the amounts; a price is public and stays. */
export const ownText = (value: string, language: string, least = 0) => (amountsHidden() ? mask : decimalText(value, language, least))

/** A price or an average cost, for display: a price's decimals and four at most, or six digits for one below 1. */
export function priceText(value: string, language: string) {
  const small = new D(value).abs().lt(1)
  const options: Intl.NumberFormatOptions = small ? { maximumSignificantDigits: 6, useGrouping: false } : { maximumFractionDigits: 4, useGrouping: false }
  // Cut first, as text, then written as every other price.
  return decimalText(new Intl.NumberFormat('en', options).format(value as `${number}`), language, 2)
}

/** What one paid for one, hidden with the amounts. */
export const averageText = (value: string, language: string) => (amountsHidden() ? mask : priceText(value, language))

/** The amount of a quantity at a price, in the currency. */
export const atPrice = (quantity: string, price: string, currency: string) => round(new D(quantity).times(price), currency).amount

/** What a separator was read as: "1,200" is a thousand to some, so it is said. */
export const readAs = (text: string) => (/[.,]/.test(text) ? (parseDecimal(text) ?? undefined) : undefined)

/** The amount of a quantity at the last price, never for a day before the split that price has taken in. */
export function proposed(quantity: string | null, held: { currency: string; price?: string; price_currency?: string; split_day?: string }, day: string) {
  if (!quantity || !held.price || held.price_currency || (held.split_day && day < held.split_day)) return undefined
  return atPrice(quantity, held.price, held.currency)
}

/** The first of a long list, and how many are not shown. */
export const firstOf = <T>(list: T[], most = 50) => ({ shown: list.slice(0, most), others: Math.max(0, list.length - most) })

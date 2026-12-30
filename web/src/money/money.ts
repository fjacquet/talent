// The money rules of internal/money, for the browser. testdata/money-cases.json checks that both agree.
import Decimal from 'decimal.js'
import csv from '../../../internal/money/currencies.csv?raw'
import { amountsHidden, mask } from '../theme'

/** The wire form, as the API sends it. */
export type Money = { readonly amount: string; readonly currency: string }

export type MoneyErrorCode = 'amount' | 'currency' | 'scale' | 'mismatch' | 'zero'

export class MoneyError extends Error {
  constructor(readonly code: MoneyErrorCode) {
    super(code)
  }
}

export const D = Decimal.clone({ precision: 38, rounding: Decimal.ROUND_HALF_EVEN })
const D12 = D.clone({ precision: 12 })

const maxInput = 32
const maxDigits = 15 // before the point, for every Money these functions return

const decimals = new Map(
  csv
    .trim()
    .split('\n')
    .map((line) => {
      const [code, n] = line.split(',')
      return [code, Number(n)] as const
    }),
)

export const currencies = [...decimals.keys()]

/** What a formatted number reads as, with the minus sign of the amounts, not a hyphen. */
export const written = (parts: Intl.NumberFormatPart[]) => parts.map((p) => (p.type === 'minusSign' ? '−' : p.value)).join('')

export function scaleOf(currency: string): number {
  const d = decimals.get(currency)
  if (d === undefined) throw new MoneyError('currency')
  return d
}

// Amounts are computed as a BigInt count of the currency's smallest unit.
function fromUnits(u: bigint, currency: string): Money {
  const d = scaleOf(currency)
  const abs = u < 0n ? -u : u
  if (abs >= 10n ** BigInt(maxDigits + d)) throw new MoneyError('amount')
  const s = String(abs).padStart(d + 1, '0')
  const amount = (u < 0n ? '-' : '') + (d ? `${s.slice(0, -d)}.${s.slice(-d)}` : s)
  return { amount, currency }
}

function units(amount: string, currency: string): bigint {
  const d = scaleOf(currency)
  const m = amount.length <= maxInput ? /^(-?)([0-9]+)(?:\.([0-9]+))?$/.exec(amount) : null
  if (!m) throw new MoneyError('amount')
  const [, sign, whole, frac = ''] = m
  if (whole.length > maxDigits) throw new MoneyError('amount')
  if (frac.length > d) throw new MoneyError('scale')
  const u = BigInt(whole + frac.padEnd(d, '0'))
  return sign ? -u : u
}

export function parseMoney(amount: string, currency: string): Money {
  return fromUnits(units(amount, currency), currency)
}

export function add(a: Money, b: Money): Money {
  if (a.currency !== b.currency) throw new MoneyError('mismatch')
  return fromUnits(units(a.amount, a.currency) + units(b.amount, b.currency), a.currency)
}

/** Rounds half to even, to the decimals of the currency. */
export function round(d: Decimal, currency: string): Money {
  const n = scaleOf(currency)
  // The first bound keeps toFixed from writing out a huge exponent.
  if (!d.isFinite() || d.e > maxDigits) throw new MoneyError('amount')
  return fromUnits(BigInt(d.toFixed(n, Decimal.ROUND_HALF_EVEN).replace('.', '')), currency)
}

/** Parts truncated toward zero, then the remaining units to the largest remainders, ties in input order. */
export function split(total: Money, weights: Decimal[]): Money[] {
  const t = units(total.amount, total.currency)
  let places = 0
  for (const w of weights) {
    if (!w.isFinite() || w.lt(0) || w.e >= maxDigits || w.decimalPlaces() > 38) throw new MoneyError('amount')
    places = Math.max(places, w.decimalPlaces())
  }
  const scaled = weights.map((w) => BigInt(w.toFixed(places).replace('.', '')))
  const sum = scaled.reduce((a, b) => a + b, 0n)
  if (sum === 0n) throw new MoneyError('zero')

  const abs = t < 0n ? -t : t
  const parts = scaled.map((w) => (abs * w) / sum)
  const rest = scaled.map((w) => (abs * w) % sum)
  const left = Number(parts.reduce((a, b) => a - b, abs))
  const order = rest.map((_, i) => i).sort((a, b) => (rest[b] > rest[a] ? 1 : rest[b] < rest[a] ? -1 : 0))
  for (const i of order.slice(0, left)) parts[i]++
  return parts.map((p) => fromUnits(t < 0n ? -p : p, total.currency))
}

/** |received| ÷ |sent| to 12 significant digits. */
export function rate(out: Money, inn: Money): Decimal {
  if (units(out.amount, out.currency) === 0n || units(inn.amount, inn.currency) === 0n) throw new MoneyError('zero')
  // Back to D: a D12 value would round every later operation on it to 12 digits.
  return new D(new D12(inn.amount).abs().div(new D12(out.amount).abs()))
}

/** The amount with the decimals of its currency, then the currency code. */
export function formatMoney(m: Money, locale: string): string {
  const { amount, currency } = parseMoney(m.amount, m.currency)
  if (amountsHidden()) return `${mask}\u00a0${currency}`
  const d = scaleOf(currency)
  const format = new Intl.NumberFormat(locale, { minimumFractionDigits: d, maximumFractionDigits: d })
  // A string keeps every digit: a number would be a float.
  return `${format.format(amount as `${number}`)}\u00a0${currency}`
}

// What a person types in an amount field: "12,50*3", "1'234.50", "(10+2.5)×2".
import Decimal from 'decimal.js'
import { D, MoneyError } from './money'

const maxLength = 200 // also bounds the recursion

// Thousands separators are ' or ’ and the plain, no-break and narrow no-break spaces; the same one all along.
const number = /[0-9]+(?:(['\u2019 \u00a0\u202f])[0-9]+(?:\1[0-9]+)*)?(?:[.,][0-9]+)?/y

/** The exact value; rounding to a currency is the caller's step. */
export function evaluate(input: string): Decimal {
  if (input.length > maxLength) throw new MoneyError('amount')
  let at = 0

  const take = (chars: string): string | undefined => {
    while (/\s/.test(input[at] ?? '')) at++
    const c = input[at]
    if (c === undefined || !chars.includes(c)) return undefined
    at++
    return c
  }

  const sum = (): Decimal => {
    let v = product()
    for (let op = take('+-−'); op; op = take('+-−')) v = op === '+' ? v.plus(product()) : v.minus(product())
    return v
  }

  const product = (): Decimal => {
    let v = factor()
    for (let op = take('*×/÷'); op; op = take('*×/÷')) {
      const f = factor()
      if (op === '*' || op === '×') v = v.times(f)
      else if (f.isZero()) throw new MoneyError('zero')
      else v = v.div(f)
    }
    return v
  }

  const factor = (): Decimal => {
    if (take('-−')) return factor().neg()
    if (take('(')) {
      const v = sum()
      if (!take(')')) throw new MoneyError('amount')
      return v
    }
    number.lastIndex = at
    const m = number.exec(input)
    if (!m) throw new MoneyError('amount')
    at = number.lastIndex
    const [text, separator] = m
    let plain = text
    if (separator) {
      const groups = text.split(/[.,]/)[0].split(separator)
      // "1 23" is a typing mistake, not 123.
      if (!/^[1-9][0-9]{0,2}$/.test(groups[0]) || groups.slice(1).some((g) => g.length !== 3)) throw new MoneyError('amount')
      plain = text.replaceAll(separator, '')
    }
    return new D(plain.replace(',', '.'))
  }

  const v = sum()
  take('') // skips trailing spaces
  if (at !== input.length) throw new MoneyError('amount')
  return v.isZero() ? new D(0) : v
}

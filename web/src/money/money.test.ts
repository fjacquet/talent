import { createHash } from 'node:crypto'
import Decimal from 'decimal.js'
import { describe, expect, test } from 'vitest'
import shared from '../../../testdata/money-cases.json'
import { add, formatMoney, parseMoney, rate, round, split, type Money } from './money'

type Case = {
  fn: string
  amount?: string
  currency?: string
  value?: string
  a?: string[]
  b?: string[]
  total?: string[]
  out?: string[]
  in?: string[]
  weights?: string[]
  fourDecimals?: string
  want?: unknown
  error?: string
}

const money = ([amount, currency]: string[]) => parseMoney(amount, currency)
const amounts = (parts: Money[]) => parts.map((p) => p.amount)

// Returns the result of a case in the shape of its "want".
function run(c: Case): unknown {
  switch (c.fn) {
    case 'parse':
      return parseMoney(c.amount!, c.currency!).amount
    case 'add':
      return add(money(c.a!), money(c.b!)).amount
    case 'split':
      return amounts(split(money(c.total!), c.weights!.map((w) => new Decimal(w))))
    case 'rate': {
      const r = rate(money(c.out!), money(c.in!))
      expect(r.toFixed(4)).toBe(c.fourDecimals)
      return r.toFixed()
    }
    case 'round':
      return round(new Decimal(c.value!), c.currency!).amount
    default:
      throw new Error(`unknown function ${c.fn}`)
  }
}

// evaluate has its own suite.
const cases = (shared.cases as Case[]).filter((c) => c.fn !== 'evaluate')

describe('shared cases', () => {
  test.each(cases.map((c, i) => [i, c.fn, c] as const))('%i %s', (_, __, c) => {
    if (c.error) expect(() => run(c)).toThrow(expect.objectContaining({ code: c.error }))
    else expect(run(c)).toEqual(c.want)
  })
})

// The same generator and the same digest are in internal/money/money_test.go.
test('random amounts agree with the server', () => {
  let x = shared.random.seed
  const next = () => (x = (x * 48271) % 2147483647)
  const format = (units: number, d: number) => {
    const s = String(Math.abs(units)).padStart(d + 1, '0')
    return (units < 0 ? '-' : '') + (d ? `${s.slice(0, -d)}.${s.slice(-d)}` : s)
  }
  const lines: string[] = []
  for (let n = 0; n < shared.random.count; n++) {
    const i = next() % 3
    const cur = ['CHF', 'JPY', 'KWD'][i]
    const d = [2, 0, 3][i]
    const out = next()
    const inn = (next() % 100000) + 1
    const r = rate(money([format(out, d), cur]), money([format(inn, d), cur]))
    const whole = next() % 100000
    const frac = next() % [100, 1, 1000][i]
    const sign = next() % 2 === 1 ? '-' : ''
    const value = `${sign}${whole}.${d ? String(frac).padStart(d, '0') : ''}5`
    lines.push([cur, r.toFixed(), round(new Decimal(value), cur).amount].join(';'))
  }
  expect(createHash('sha256').update(lines.join('\n')).digest('hex')).toBe(shared.random.sha256)
})

test('split sums to the total', () => {
  let x = shared.random.seed
  const next = () => (x = (x * 48271) % 2147483647)
  for (let n = 0; n < shared.random.count; n++) {
    const units = next() - 1073741824
    const total = money([new Decimal(units).div(100).toFixed(2), 'CHF'])
    const weights = Array.from({ length: (next() % 6) + 1 }, () => new Decimal(next() % 1000).div(100))
    weights[0] = weights[0]!.plus(1)
    const sum = split(total, weights).reduce((a, b) => add(a, b), money(['0', 'CHF']))
    expect(sum.amount).toBe(total.amount)
  }
})

test('rate does not limit the precision of later steps', () => {
  const r = rate(money(['1.00', 'CHF']), money(['1.00', 'CHF']))
  expect(r.plus('1000000000000.5').toFixed()).toBe('1000000000001.5')
})

describe('formatMoney', () => {
  // Above 2^53 cents: a float would lose the last digit.
  test.each([
    ['en', '90071992547409.93', 'CHF', '90,071,992,547,409.93 CHF'],
    ['fr', '-999999999999999.99', 'CHF', '-999 999 999 999 999,99 CHF'],
    ['en', '5', 'CHF', '5.00 CHF'],
    ['en', '1200', 'JPY', '1,200 JPY'],
    ['en', '1.5', 'KWD', '1.500 KWD'],
  ])('%s %s %s', (locale, amount, currency, want) => {
    // Intl separates with no-break spaces, which vary between ICU versions.
    expect(formatMoney(parseMoney(amount, currency), locale).replace(/\s/g, ' ')).toBe(want)
  })

  test('refuses an amount it cannot show exactly', () => {
    expect(() => formatMoney({ amount: '1.005', currency: 'CHF' }, 'en')).toThrow()
  })
})

import { describe, expect, test } from 'vitest'
import shared from '../../../testdata/money-cases.json'
import { evaluate } from './expression'

type Case = { fn: string; expr?: string; want?: unknown; error?: string }
const cases = (shared.cases as Case[]).filter((c) => c.fn === 'evaluate')

describe('evaluate', () => {
  test.each(cases.map((c) => [JSON.stringify(c.expr), c] as const))('%s', (_, c) => {
    if (c.error) expect(() => evaluate(c.expr!)).toThrow(expect.objectContaining({ code: c.error }))
    else expect(evaluate(c.expr!).toFixed()).toBe(c.want)
  })

  test('deep nesting is refused, not a stack overflow', () => {
    expect(() => evaluate('('.repeat(100_000))).toThrow(expect.objectContaining({ code: 'amount' }))
  })
})

import type { components } from '../api/schema'

type Summary = components['schemas']['Summary']

/** Without an amount: too large to be one. */
export type Figure = { currency: string; amount?: string }

/** What the month shows: spent and received, one figure per currency, never added together. */
export function monthFigures(summary: Summary, accounts: { currency: string; closed?: boolean }[]) {
  const out = summary.out_of_range ?? []
  let currencies = [...summary.currencies.map((c) => c.spent.currency), ...out].sort()
  // Nothing happened: zero, in the currencies the person holds.
  if (!currencies.length) currencies = [...new Set(accounts.filter((a) => !a.closed).map((a) => a.currency))].sort()
  const of = (key: 'spent' | 'received'): Figure[] =>
    currencies.map((currency) => ({
      currency,
      amount: out.includes(currency) ? undefined : (summary.currencies.find((c) => c.spent.currency === currency)?.[key].amount ?? '0'),
    }))
  const received = of('received')
  const some = received.filter((f) => f.amount === undefined || /[1-9]/.test(f.amount))
  return { spent: of('spent'), received: some.length ? some : received.slice(0, 1) }
}

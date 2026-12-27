import { api } from '../api/client'
import type { components } from '../api/schema'
import { D, type Money } from '../money/money'

export type OpenLine = components['schemas']['OpenLine']

export const bankLinesQuery = (space: string, account: string) => ({
  queryKey: ['bankLines', space, account],
  queryFn: async () =>
    (await api.GET('/spaces/{space}/accounts/{id}/bank-lines', { params: { path: { space, id: account } } })).data!.lines,
})

/** The sum, and differences with `minus`; amounts of one currency. */
export const sum = (currency: string, ...amounts: (Money | string)[]): Money => ({
  amount: amounts.reduce((total, m) => total.plus(typeof m === 'string' ? m : m.amount), new D(0)).toFixed(),
  currency,
})
export const minus = (m: Money | string) => new D(typeof m === 'string' ? m : m.amount).neg().toFixed()
export const isZero = (m: Money) => new D(m.amount).isZero()

import { expect, it } from 'vitest'
import type { Account } from '../api/queries'
import { accountTotals, heldCurrencies, heldTotals } from './total'

const m = (amount: string, currency: string) => ({ amount, currency })

it('adds money and positions per currency, and never across', () => {
  expect(accountTotals({ currency: 'USD', balance: m('4710.20', 'USD'), values: [m('100.00', 'CHF'), m('361.50', 'USD')] })).toEqual([
    { currency: 'CHF', amount: '100.00' },
    { currency: 'USD', amount: '5071.70' },
  ])
})

it('says a total that cannot be one', () => {
  expect(accountTotals({ currency: 'USD', values: [m('1.00', 'USD')] })).toEqual([{ currency: 'USD' }])
  expect(accountTotals({ currency: 'CHF', balance: m('999999999999999.00', 'CHF'), values: [m('999999999999999.00', 'CHF')] })).toEqual([{ currency: 'CHF' }])
})

const account = (currency: string, amount: string | undefined, more: Partial<Account> = {}): Account => ({
  id: currency + amount,
  name: currency,
  type: 'current',
  currency,
  closed: false,
  level: 'holder',
  position: 0,
  hidden: false,
  in_total: true,
  ...(amount !== undefined && { balance: m(amount, currency) }),
  ...more,
})
const held = (...accounts: Account[]) => [...heldCurrencies(accounts)].sort()

it('leaves out a currency in which nothing is held', () => {
  expect(held(account('CHF', '10.00'), account('EUR', '0.00'), account('GBP', '-0.00'), account('SEK', '0', { values: [m('0.00', 'NOK')] }))).toEqual(['CHF'])
})

it('keeps money and debt that add up to nothing', () => {
  expect(held(account('CHF', '10000.00'), account('CHF', '-10000.00'), account('EUR', '0.00'))).toEqual(['CHF'])
})

it('keeps a holding without a price, a value beside no money, and a balance out of range', () => {
  expect(
    held(
      account('CHF', '0.00', { unpriced: [{ currency: 'USD', name: 'Fonds' }], values: [m('1.00', 'EUR')] }),
      account('GBP', undefined, { balance_out_of_range: true }),
    ),
  ).toEqual(['EUR', 'GBP', 'USD'])
})

it('keeps the currency of the first counted account when all is at zero', () => {
  expect(held(account('USD', '5.00', { closed: true }), account('SEK', '5.00', { in_total: false }), account('EUR', '0.00'), account('CHF', '0.00'))).toEqual(['EUR'])
  expect(held()).toEqual([])
})

it('gives the totals of the currencies held', () => {
  const accounts = [account('CHF', '10.00'), account('EUR', '0.00')]
  expect(heldTotals({ accounts, totals: [m('10.00', 'CHF'), m('0.00', 'EUR')] })).toEqual([m('10.00', 'CHF')])
})

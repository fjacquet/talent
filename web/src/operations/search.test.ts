import { describe, expect, it } from 'vitest'
import { parseSearch } from './search'

describe('what is typed in the search field', () => {
  it.each([
    ['', {}],
    ['  café des  Tilleuls ', { text: 'café des  Tilleuls' }],
    ['> 50', { amount_gt: '50' }],
    ['>= 50', { amount_gte: '50' }],
    ['<50', { amount_lt: '50' }],
    ['<= 49,90', { amount_lte: '49.90' }],
    ['= 50', { amount_gte: '50', amount_lte: '50' }],
    ['50..100', { amount_gte: '50', amount_lte: '100' }],
    ['> 50 < 100', { amount_gt: '50', amount_lt: '100' }],
    ['coop > 50', { text: 'coop', amount_gt: '50' }],
    ['> 50 coop bio', { text: 'coop bio', amount_gt: '50' }],
    ['coop 10..20 marché', { text: 'coop marché', amount_gte: '10', amount_lte: '20' }],
    ['> 50 bio', { text: 'bio', amount_gt: '50' }],
    // An amount alone: the text, or exactly that amount.
    ['49.90', { text: '49.90', or_amount: '49.90' }],
    ['49,90', { text: '49,90', or_amount: '49.90' }],
    ['1\'200', { text: '1\'200', or_amount: '1200' }],
    ['1’200.50', { text: '1’200.50', or_amount: '1200.50' }],
    // A currency, on any of them.
    ['50 eur', { text: '50', or_amount: '50', amount_currency: 'EUR' }],
    ['50EUR', { text: '50', or_amount: '50', amount_currency: 'EUR' }],
    ['coop > 50 chf', { text: 'coop', amount_gt: '50', amount_currency: 'CHF' }],
    ['10..20 usd', { amount_gte: '10', amount_lte: '20', amount_currency: 'USD' }],
    // Not understood: text, never an error.
    ['coop 50', { text: 'coop 50' }],
    ['eur', { text: 'eur' }],
    ['50 bio', { text: '50 bio' }],
    ['>', { text: '>' }],
    ['> coop', { text: '> coop' }],
    ['>50bio', { text: '>50bio' }],
    ['-50', { text: '-50' }],
    ['100..50', { text: '100..50' }],
    ['50..', { text: '50..' }],
    ['1,234.50', { text: '1,234.50' }],
    ['1,200', { text: '1,200' }],
    ['a>50', { text: 'a>50' }],
    ['1234567890123456', { text: '1234567890123456' }],
    ['> 50 > 60', { text: '> 60', amount_gt: '50' }],
    ['> 5 eur < 9 chf', { text: '< 9 chf', amount_gt: '5', amount_currency: 'EUR' }],
  ])('%j', (typed, wanted) => {
    expect(parseSearch(typed)).toEqual(wanted)
  })
})

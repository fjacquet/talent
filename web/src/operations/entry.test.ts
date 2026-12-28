import Decimal from 'decimal.js'
import { describe, expect, test } from 'vitest'
import { categoryOrder, convert, divide, transferParts } from './entry'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const line = (text: string, more = {}) => ({ category: null, text, ...more })

describe('divide in amounts', () => {
  test('says what is left and gives no lines until it is zero', () => {
    const d = divide([line('60'), line('')], 'amounts', chf('-100.00'), 'expense')
    expect(d.rest).toEqual(chf('-40.00'))
    expect(d.splits).toBeUndefined()
  })

  test('signs the lines like the operation, and a typed minus the other way', () => {
    const d = divide([line('12,50*3'), line('-7,50')], 'amounts', chf('-30.00'), 'expense')
    expect(d.rest).toEqual(chf('0.00'))
    expect(d.splits?.map((s) => s.amount.amount)).toEqual(['-37.50', '7.50'])
  })

  test('leaves out an empty line, refuses an unreadable one', () => {
    expect(divide([line('100'), line('')], 'amounts', chf('100.00'), 'income').splits).toHaveLength(1)
    const d = divide([line('100'), line('4 EUR')], 'amounts', chf('100.00'), 'income')
    expect(d.errors[1]).toBe('amount')
    expect(d.splits).toBeUndefined()
  })
})

describe('divide, lines past what an amount holds', () => {
  test('says which line, and gives no rest', () => {
    const d = divide([line('999999999999999'), line('999999999999999')], 'amounts', chf('-10.00'), 'expense')
    expect(d.errors).toEqual([undefined, 'range'])
    expect(d.rest).toBeUndefined()
    expect(d.splits).toBeUndefined()
  })
})

describe('divide in percentages', () => {
  test('shares a third to the cent', () => {
    const third = '100/3'
    const d = divide([line('33,34'), line('33,33'), line('33,33')], 'percent', chf('-100.00'), 'expense')
    expect(d.splits?.map((s) => s.amount.amount)).toEqual(['-33.34', '-33.33', '-33.33'])
    expect(divide([line(third), line(third), line(third)], 'percent', chf('-100.00'), 'expense').splits).toBeUndefined()
  })

  test('says what is left of 100 %', () => {
    const d = divide([line('60'), line('')], 'percent', chf('-10.00'), 'expense')
    expect(d.percentLeft?.toString()).toBe('40')
    expect(d.splits).toBeUndefined()
  })
})

test('a credit in a category of expense is a refund', () => {
  const d = divide([line('5', { category: 'food' })], 'amounts', chf('5.00'), 'income', new Map([['food', 'expense']]))
  expect(d.splits?.[0].refund).toBe(true)
})

describe('transferParts', () => {
  const eur = (amount: string) => ({ amount, currency: 'EUR' })
  test('in one currency the arrival is what is sent less the fee', () => {
    const t = transferParts({ sent: chf('500.00'), fee: chf('2.50'), to: 'CHF' })
    expect(t.received).toEqual(chf('497.50'))
    expect(t.rate).toBeUndefined()
  })

  test('between two currencies the rate comes from what is converted', () => {
    const t = transferParts({ sent: chf('500.00'), fee: chf('2.50'), to: 'EUR', received: eur('532.10') })
    expect(t.converted).toEqual(chf('497.50'))
    expect(t.rate).toBeInstanceOf(Decimal)
    expect(t.rate?.toSignificantDigits(5).toString()).toBe('1.0695')
  })

  test('a fee that takes everything leaves nothing to send', () => {
    expect(transferParts({ sent: chf('2.00'), fee: chf('2.00'), to: 'CHF' }).received).toBeUndefined()
  })
})

test('most used categories first, then the main ones in the order they were made', () => {
  const c = (id: string, parent_id?: string) => ({ id, parent_id })
  const list = [c('c'), c('b', 'a'), c('a'), c('d')]
  const op = (...ids: string[]) => ({ splits: ids.map((category_id) => ({ category_id })) })
  expect(categoryOrder(list, [op('d'), op('d', 'b')]).map((x) => x.id)).toEqual(['d', 'b', 'a', 'c'])
})

describe('convert between amounts and percentages', () => {
  const texts = (lines?: { text: string }[]) => lines?.map((l) => l.text)

  test('a whole split gives shares that make 100', () => {
    expect(texts(convert([line('1'), line('1'), line('1')], 'percent', chf('-3.00'), 'expense'))).toEqual(['33.34', '33.33', '33.33'])
    expect(texts(convert([line('75'), line('25')], 'amounts', chf('-100.00'), 'expense'))).toEqual(['75.00', '25.00'])
  })

  test('an unfinished one keeps what it holds', () => {
    expect(texts(convert([line('60'), line('')], 'percent', chf('-80.00'), 'expense'))).toEqual(['75', ''])
    expect(texts(convert([line('50'), line('')], 'amounts', chf('-80.00'), 'expense'))).toEqual(['40.00', ''])
  })

  test('says it cannot rather than lose a line', () => {
    expect(convert([line('60')], 'percent', undefined, 'expense')).toBeUndefined()
    expect(convert([line('110'), line('-10')], 'percent', chf('-100.00'), 'expense')).toBeUndefined()
    expect(convert([line('4 EUR')], 'percent', chf('-100.00'), 'expense')).toBeUndefined()
    expect(texts(convert([line(''), line('')], 'percent', undefined, 'expense'))).toEqual(['', ''])
  })
})

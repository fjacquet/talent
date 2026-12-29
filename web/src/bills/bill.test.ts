import { describe, expect, it } from 'vitest'
import type { Account } from '../api/queries'
import { billInput, billsIn, parseBill } from './bill'

// SIX, version 0200: one field a line, the first line is 1.
const text = (set: Record<number, string> = {}, end = '\n') => {
  const lines = Array<string>(31).fill('')
  Object.assign(lines, { 0: 'SPC', 1: '0200', 2: '1', 3: 'CH4431999123000889012', 5: 'Exemple SA', 18: '1949.75', 19: 'CHF', 27: 'QRR' })
  Object.assign(lines, { 28: '210000000003139471430009017', 29: 'Facture 1024', 30: 'EPD' })
  for (const [n, value] of Object.entries(set)) lines[Number(n) - 1] = value
  return lines.join(end)
}

const read = {
  iban: 'CH4431999123000889012',
  creditor: 'Exemple SA',
  amount: '1949.75',
  currency: 'CHF',
  reference: '210000000003139471430009017',
  message: 'Facture 1024',
}

describe('parseBill', () => {
  it('reads a bill, whatever the line ends', () => {
    expect(parseBill(text())).toEqual(read)
    expect(parseBill(text({}, '\r\n'))).toEqual(read)
  })
  it('takes a lower-case IBAN and gives it in capitals', () => {
    expect(parseBill(text({ 4: 'ch4431999123000889012' }))).toEqual(read)
  })
  it('leaves an empty or null amount out', () => {
    const { amount: _, ...without } = read
    expect(parseBill(text({ 19: '' }))).toStrictEqual(without)
    expect(parseBill(text({ 19: '0.00' }))).toStrictEqual(without)
  })
  it.each([
    ['another code', text({ 1: 'ABC' })],
    ['another version', text({ 2: '0100' })],
    ['another currency', text({ 20: 'USD' })],
    ['three decimals', text({ 19: '12.345' })],
    ['a sign', text({ 19: '-12.00' })],
    ['no trailer', text({ 31: 'END' })],
    ['a bad IBAN', text({ 4: 'CH44 3199 9123 0008 8901 2' })],
    ['too long', text({ 30: 'x'.repeat(2000) })],
    ['an address', 'https://example.org'],
  ])('refuses %s', (_, t) => expect(parseBill(t)).toBeUndefined())
  it('takes the text as data: no control characters, no more than the API accepts', () => {
    const bill = parseBill(text({ 6: ` Ex\u0000emple\t${'é'.repeat(200)} `, 30: 'a\rb\u007f' }))!
    expect(bill.creditor).toBe(`Exemple${'é'.repeat(93)}`)
    expect(bill.message).toBe('ab')
    // SIX allows the soft hyphen, the API does not.
    expect(parseBill(text({ 6: 'Exem\u00adple\u200b SA' }))!.creditor).toBe('Exemple SA')
  })
})

describe('billsIn', () => {
  it('keeps the bills among other codes, each once', () => {
    const other = text({ 6: 'Autre SA' })
    expect(billsIn(['02:abc#1', text(), 'https://example.org', text(), other]).map((b) => b.creditor)).toEqual(['Exemple SA', 'Autre SA'])
  })
  it('says why there is none', () => {
    expect(() => billsIn([])).toThrow('billUnreadable')
    expect(() => billsIn(['https://example.org'])).toThrow('billNotABill')
  })
})

describe('billInput', () => {
  const account = (id: string, more: Partial<Account> = {}) => ({ id, currency: 'CHF', type: 'current', level: 'holder', closed: false, ...more }) as Account
  const bill = parseBill(text())!

  it('starts an expense on an account of its currency', () => {
    expect(billInput(bill, [account('euro', { currency: 'EUR' }), account('seen', { level: 'read' }), account('debt', { type: 'loan' }), account('main')], null)).toStrictEqual({
      account_id: 'main',
      amount: { amount: '-1949.75', currency: 'CHF' },
      payee: 'Exemple SA',
      note: 'Facture 1024',
      splits: [],
    })
  })
  it('prefers the account asked for, when it can take it', () => {
    const accounts = [account('a'), account('b'), account('closed', { closed: true }), account('euro', { currency: 'EUR' })]
    expect(billInput(bill, accounts, 'b')?.account_id).toBe('b')
    expect(billInput(bill, accounts, 'closed')?.account_id).toBe('a')
    expect(billInput(bill, accounts, 'euro')?.account_id).toBe('a')
  })
  it('takes the reference for a note when there is no message', () => {
    expect(billInput(parseBill(text({ 30: '' }))!, [account('a')], null)?.note).toBe('210000000003139471430009017')
  })
  it('has no amount when the bill has none', () => {
    expect(billInput(parseBill(text({ 19: '' }))!, [account('a')], null)).not.toHaveProperty('amount')
  })
  it('has no account for another currency', () => {
    expect(billInput(parseBill(text({ 20: 'EUR' }))!, [account('a')], null)).toBeUndefined()
  })
})

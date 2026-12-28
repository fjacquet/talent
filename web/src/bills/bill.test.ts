import { describe, expect, it } from 'vitest'
import { parseBill } from './bill'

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
  })
})

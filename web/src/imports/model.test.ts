import { describe, expect, it } from 'vitest'
import { answer, answered, choiceValue, fromValue, ibanIn, inOrder, booked, singleTransfers, mappingReady, readAmount, readDate, readRow, toImport } from './model'

describe('import', () => {
  it('reads files in the order of their names, numbers as numbers', () => {
    expect(inOrder([{ name: 'b10.csv' }, { name: 'b9.csv' }, { name: 'a.xml' }]).map((f) => f.name)).toEqual(['a.xml', 'b9.csv', 'b10.csv'])
  })

  it('keeps the category when the answer changes, and lets a category alone be no answer', () => {
    const changed = answer({ link: 'x', category_id: 'c' }, { new: true })
    expect(changed).toEqual({ new: true, category_id: 'c' })
    expect(answered({ category_id: 'c' })).toBe(false)
    expect(answered(changed)).toBe(true)
    for (const value of ['new', 'ignore', 'link:a', 'transfer:b']) expect(choiceValue(fromValue(value))).toBe(value)
  })

  it('finds the IBAN of the file that a masked key stands for', () => {
    const text = '<IBAN>CH9300762011623852957</IBAN> <IBAN>DE89370400440532013000</IBAN> XX00000000000003000'
    expect(ibanIn(text, '•••• 3000')).toBe('DE89370400440532013000')
    expect(ibanIn(text, '•••• 2957 (2)')).toBe('CH9300762011623852957')
    expect(ibanIn(text, '•••• 1111')).toBeUndefined()
    expect(ibanIn(text, '')).toBeUndefined()
  })

  it('a row that moves a position is written as a movement, unless left out or joined', () => {
    const row = { position: 1, account_key: '', decision: 'new' as const, trade: { kind: 'buy' as const, name: 'X', quantity: '1' } }
    expect(booked(row)).toBe('trade')
    expect(booked({ ...row, choice: { ignore: true } })).toBe('none')
    expect(booked({ ...row, decision: 'link' as const })).toBe('link')
  })

  it('answers at once the transfers that have one candidate each, and no other doubt', () => {
    const target = { kind: 'transfer' as const, operation_id: 'o', amount: { amount: '1', currency: 'CHF' } }
    const row = { position: 1, account_key: '', decision: 'check' as const, reason: 'same_amount' as const, targets: [target] }
    const rows = [
      row,
      { ...row, position: 2, choice: { new: true } },
      { ...row, position: 3, targets: [target, { ...target, operation_id: 'p' }] },
      { ...row, position: 4, reason: 'shared_target' as const },
    ]
    expect(singleTransfers(rows)).toEqual([{ position: 1, choice: { transfer: 'o' } }])
  })

  it('counts what will be written', () => {
    expect(toImport({ new: 36, link: 3, check: 1, known: 2, rejected: 4, left_out: 1 })).toBe(39)
  })

  it('reads a day under a format, and nothing that is not one', () => {
    expect(readDate('24.12.2026', '02.01.2006')).toBe('2026-12-24')
    expect(readDate('12/01/2026', '01/02/2006')).toBe('2026-12-01')
    expect(readDate('12/01/26', '02/01/06')).toBe('2026-01-12')
    expect(readDate('31.02.2026', '02.01.2006')).toBeNull()
    expect(readDate('2026-12-24', '02.01.2006')).toBeNull()
  })

  it('reads an amount under a decimal sign, never guessing', () => {
    expect(readAmount('-1’234.50', '.')).toBe('-1234.50')
    expect(readAmount('1.234,50', ',')).toBe('1234.50')
    expect(readAmount('12.4O', '.')).toBeNull()
  })

  it('reads a row of the sample, a debit as money going out', () => {
    const mapping = { date: 1, debit: 2, credit: 3, text: 4, date_format: '2006-01-02', decimal: '.', money: 'CHF' }
    expect(readRow(mapping, ['2026-01-05', '12.50', '', 'Shop'])).toMatchObject({
      date: '2026-01-05',
      amount: { amount: '-12.50', currency: 'CHF' },
      label: 'Shop',
    })
    expect(readRow(mapping, ['2026-01-05', '', '7', 'Shop']).amount?.amount).toBe('7.00')
    // Some banks write a zero in the column that does not move.
    expect(readRow(mapping, ['2026-01-05', '0.00', '50.00', 'Shop']).amount?.amount).toBe('50.00')
    expect(readRow(mapping, ['2026-01-05', '-3.00', '0.00', 'Shop']).amount?.amount).toBe('-3.00')
    expect(readRow(mapping, ['2026-01-05', '3.00', '50.00', 'Shop']).amount).toBeNull()
    expect(mappingReady(mapping)).toBe(true)
    expect(mappingReady({ ...mapping, money: '' })).toBe(false)
  })
})

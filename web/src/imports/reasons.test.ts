import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import de from '../i18n/de.json'
import en from '../i18n/en.json'
import fr from '../i18n/fr.json'
import it from '../i18n/it.json'
import { booked, doubtful, patched, reasonKeys, type Row } from './model'

const contract = readFileSync(new URL('../../../api/openapi.yaml', import.meta.url), 'utf8')
const enumOf = (name: string) => new RegExp(`\\n    ${name}:.*enum: \\[([^\\]]*)\\]`).exec(contract)![1].split(', ')

const sentence = (words: Record<string, string>, key: string) => words[key] ?? words[`${key}_one`]

test('every reason and decision of the server has its sentence in the four languages', () => {
  expect(Object.keys(reasonKeys).sort()).toEqual(enumOf('ImportReason').sort())
  const shown = enumOf('Decision').filter((d) => d !== 'check').map((d) => `importShow_${d}`)
  for (const words of [fr, en, de, it] as Record<string, string>[])
    for (const key of [...Object.values(reasonKeys), ...shown]) expect(sentence(words, key), key).toBeTruthy()
})

test('a row says what will be written', () => {
  const row = (more: Partial<Row>) => booked({ position: 1, account_key: '', decision: 'new', ...more })
  const target = { kind: 'transfer' as const, amount: { amount: '1', currency: 'CHF' } }
  expect(row({ kind: 'transfer' })).toBe('transfer')
  expect(row({ kind: 'transfer', choice: { new: true } })).toBe('category')
  expect(row({ kind: 'transfer', kept: true, choice: { new: true } })).toBe('transfer')
  expect(row({ targets: [target] })).toBe('transfer')
  expect(row({ parts: 2 })).toBe('parts')
  expect(row({ parts: 2, choice: { category_id: null } })).toBe('category')
  expect(row({ decision: 'link' })).toBe('link')
  expect(row({ decision: 'link', choice: { new: true } })).toBe('category')
  expect(row({ decision: 'known', reason: 'edge_day' })).toBe('none')
})

test('a trade whose bank line is missing may be added all the same', () => {
  expect(Object.keys(reasonKeys)).toEqual(expect.arrayContaining(['no_bank_line', 'bank_amount']))
  expect(doubtful({ position: 1, account_key: '', decision: 'ignored', reason: 'no_bank_line' as Row['reason'] })).toBe(true)
})

test('an answer takes the place of its rows, but not of one still being answered', () => {
  const row = (position: number, more: Partial<Row> = {}): Row => ({ position, account_key: '', decision: 'new', ...more })
  const shown = [row(1), row(2, { choice: { ignore: true } }), row(3)]
  const rows = patched(shown, [row(1, { decision: 'rejected' }), row(2, { decision: 'rejected' })], new Set([2]))
  expect(rows.map((r) => [r.decision, !!r.choice?.ignore])).toEqual([['rejected', false], ['rejected', true], ['new', false]])
})

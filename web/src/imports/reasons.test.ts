import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import en from '../i18n/en.json'
import fr from '../i18n/fr.json'
import { booked, reasonKeys, type Row } from './model'

const contract = readFileSync(new URL('../../../api/openapi.yaml', import.meta.url), 'utf8')
const enumOf = (name: string) => new RegExp(`\\n    ${name}:.*enum: \\[([^\\]]*)\\]`).exec(contract)![1].split(', ')

const sentence = (words: Record<string, string>, key: string) => words[key] ?? words[`${key}_one`]

test('every reason and decision of the server has its sentence in both languages', () => {
  expect(Object.keys(reasonKeys).sort()).toEqual(enumOf('ImportReason').sort())
  const shown = enumOf('Decision').filter((d) => d !== 'check').map((d) => `importShow_${d}`)
  for (const words of [fr, en] as Record<string, string>[])
    for (const key of [...Object.values(reasonKeys), ...shown]) expect(sentence(words, key), key).toBeTruthy()
})

test('a row says what will be written', () => {
  const row = (more: Partial<Row>) => booked({ position: 1, account_key: '', decision: 'new', ...more })
  const target = { kind: 'transfer' as const, amount: { amount: '1', currency: 'CHF' } }
  expect(row({ kind: 'transfer' })).toBe('transfer')
  expect(row({ kind: 'transfer', choice: { new: true } })).toBe('category')
  expect(row({ targets: [target] })).toBe('transfer')
  expect(row({ parts: 2 })).toBe('parts')
  expect(row({ parts: 2, choice: { category_id: null } })).toBe('category')
  expect(row({ decision: 'link' })).toBe('link')
  expect(row({ decision: 'link', choice: { new: true } })).toBe('category')
  expect(row({ decision: 'known', reason: 'edge_day' })).toBe('none')
})

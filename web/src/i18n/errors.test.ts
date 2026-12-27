import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import en from './en.json'
import fr from './fr.json'

const contract = readFileSync(new URL('../../../api/openapi.yaml', import.meta.url), 'utf8')

// The other words that the contract writes between backticks. A new one is either listed here or translated.
const notCodes = new Set(['code', 'field', 'current', 'balance', 'read', 'edit', 'holder', 'not_shared', 'awaited', 'admin', 'member'])
// What the client itself reports.
const local = ['offline', 'bad_answer', 'changed_meanwhile', 'own_accounts']

const codes = [...new Set([...contract.matchAll(/`([a-z_]+)`/g)].map((m) => m[1]))].filter((c) => !notCodes.has(c))

test('every error of the contract has its sentence in both languages', () => {
  expect(codes.length).toBeGreaterThan(50)
  const keys = [...codes, ...local].map((c) => `error_${c}`).sort()
  for (const sentences of [fr, en]) expect(Object.keys(sentences).filter((k) => k.startsWith('error_')).sort()).toEqual(keys)
})

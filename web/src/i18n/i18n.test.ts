import { describe, expect, test } from 'vitest'
import en from './en.json'
import fr from './fr.json'
import enText from './en.json?raw'
import frText from './fr.json?raw'
import { pickLanguage } from './index'

test('same keys in both languages', () => {
  expect(Object.keys(en).sort()).toEqual(Object.keys(fr).sort())
  for (const value of [...Object.values(en), ...Object.values(fr)]) expect(value.trim()).not.toBe('')
})

describe('pickLanguage', () => {
  test.each([
    [null, ['fr-CH'], 'fr'],
    [null, ['en-GB', 'fr'], 'en'],
    [null, ['de-CH', 'en'], 'en'],
    [null, ['de-CH'], 'fr'],
    [null, [], 'fr'],
    ['en', ['fr-CH'], 'en'],
    ['fr', ['en-US'], 'fr'],
    ['de', ['en-US'], 'en'],
  ])('stored %s, browser %j gives %s', (stored, preferred, expected) => {
    expect(pickLanguage(stored, preferred)).toBe(expected)
  })
})

// JSON keeps the last of two equal keys without a word: the first sentence would silently change.
test.each([['fr', frText], ['en', enText]])('%s: no key is written twice', (_, text) => {
  const keys = [...text.matchAll(/^\s*"([^"]+)":/gm)].map((m) => m[1])
  expect(keys.filter((k, i) => keys.indexOf(k) !== i)).toEqual([])
})

import { describe, expect, test } from 'vitest'
import en from './en.json'
import fr from './fr.json'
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

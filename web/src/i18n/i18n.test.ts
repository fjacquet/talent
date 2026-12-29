import { describe, expect, test } from 'vitest'
import de from './de.json'
import en from './en.json'
import fr from './fr.json'
import it from './it.json'
import deText from './de.json?raw'
import enText from './en.json?raw'
import frText from './fr.json?raw'
import itText from './it.json?raw'
import { inSentence, pickLanguage } from './index'

type Texts = Record<string, string>
const variables = (text: string) => [...new Set(text.match(/\{\{.*?\}\}/g))].sort()

describe.each<[string, Texts]>([['en', en], ['de', de], ['it', it]])('%s beside French', (_, texts) => {
  test('the same keys, none blank', () => {
    expect(Object.keys(texts).sort()).toEqual(Object.keys(fr).sort())
    expect(Object.entries(texts).filter(([, text]) => !text.trim())).toEqual([])
  })
  // A variable that is not filled, or misspelt, would show its name.
  test('no variable that French does not know', () => {
    const unknown = Object.entries(texts).filter(([key, text]) => variables(text).some((v) => !(fr as Texts)[key]?.includes(v)))
    expect(unknown).toEqual([])
  })
})

test('German is that of Switzerland: ss, never ß', () => {
  expect(Object.entries(de).filter(([, text]) => text.includes('ß'))).toEqual([])
})

test('inside a sentence, German keeps its capitals', () => {
  expect(inSentence('Dépenses', 'fr')).toBe('dépenses')
  expect(inSentence('Ausgaben', 'de-CH')).toBe('Ausgaben')
})

describe('pickLanguage', () => {
  test.each([
    [null, ['fr-CH'], 'fr'],
    [null, ['en-GB', 'fr'], 'en'],
    [null, ['de-AT', 'en'], 'de-CH'],
    [null, ['rm-CH', 'it'], 'it-CH'],
    [null, ['es-ES'], 'fr'],
    [null, [], 'fr'],
    ['en', ['fr-CH'], 'en'],
    ['fr', ['en-US'], 'fr'],
    ['it-CH', ['en-US'], 'it-CH'],
    ['es', ['en-US'], 'en'],
  ])('stored %s, browser %j gives %s', (stored, preferred, expected) => {
    expect(pickLanguage(stored, preferred)).toBe(expected)
  })
})

// JSON keeps the last of two equal keys without a word: the first sentence would silently change.
test.each([['fr', frText], ['en', enText], ['de', deText], ['it', itText]])('%s: no key is written twice', (_, text) => {
  const keys = [...text.matchAll(/^\s*"([^"]+)":/gm)].map((m) => m[1])
  expect(keys.filter((k, i) => keys.indexOf(k) !== i)).toEqual([])
})

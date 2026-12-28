import { expect, test } from 'vitest'
import { ruleText } from './ruleText'

test('a renamed payee leaves the rule on the text of the bank, which comes back next month', () => {
  expect(ruleText('Kiosque du Lac', 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  expect(ruleText('Coop', 'PMT CARTE COOP-2231 MONTREUX')).toBe('Coop')
  expect(ruleText('Épicerie Modèle', 'EPICERIE MODELE SA')).toBe('Épicerie Modèle')
  expect(ruleText('Kiosque', undefined)).toBe('Kiosque')
  expect(ruleText(undefined, 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  // The date and the reference of one payment are not those of the next.
  expect(ruleText('Kiosque du Lac', 'SUMUP KSQ LAC 05.01.2026 REF 4471')).toBe('SUMUP KSQ LAC')
  expect(ruleText('Kiosque', '4471 SUMUP KSQ')).toBe('4471 SUMUP KSQ')
  expect(ruleText(undefined, undefined)).toBe('')
})

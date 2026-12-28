import { expect, test } from 'vitest'
import { ruleText } from './ruleText'

test('a renamed payee leaves the rule on the text of the bank, which comes back next month', () => {
  expect(ruleText('Kiosque du Lac', 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  expect(ruleText('Coop', 'PMT CARTE COOP-2231 MONTREUX')).toBe('Coop')
  expect(ruleText('Épicerie Modèle', 'EPICERIE MODELE SA')).toBe('Épicerie Modèle')
  expect(ruleText('Kiosque', undefined)).toBe('Kiosque')
  expect(ruleText(undefined, 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  expect(ruleText(undefined, undefined)).toBe('')
})

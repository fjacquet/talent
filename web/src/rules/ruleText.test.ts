import { expect, test } from 'vitest'
import { ruleText } from './ruleText'

test('a renamed payee leaves the rule on the text of the bank, which comes back next month', () => {
  expect(ruleText('Kiosque du Lac', 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  expect(ruleText('Coop', 'PMT CARTE COOP-2231 MONTREUX')).toBe('Coop')
  expect(ruleText('Épicerie Modèle', 'EPICERIE MODELE SA')).toBe('Épicerie Modèle')
  expect(ruleText('Kiosque', undefined)).toBe('Kiosque')
  expect(ruleText(undefined, 'SUMUP KSQ LAC')).toBe('SUMUP KSQ LAC')
  expect(ruleText(undefined, undefined)).toBe('')
  // The date and the reference of one payment are not those of the next.
  expect(ruleText('Kiosque du Lac', 'SUMUP KSQ LAC 05.01.2026 REF 4471')).toBe('SUMUP KSQ LAC')
  expect(ruleText('Kiosque', '4471 SUMUP KSQ')).toBe('SUMUP KSQ')
})

// The words that the bank puts first are those of every payment of a kind: never the text of a rule.
test.each([
  ['PMT CARTE Coop-2231 Montreux 05.01.2026', 'Coop'],
  ['PMT CARTE 05.01.2026 Kiosque Modele', 'Kiosque Modele'],
  ['VIRT BANC 123456 REGIE EXEMPLE', 'REGIE EXEMPLE'],
  ['PRLV SEPA 4471 EXEMPLE', 'EXEMPLE'],
  ['COOP-2231 MONTREUX 05.01.2026', 'COOP'],
  ['PMT CARTE Kiosque Modele', 'Kiosque Modele'],
  ['VIRT BANC REGIE EXEMPLE', 'REGIE EXEMPLE'],
  ['PRLV SEPA EXEMPLE', 'EXEMPLE'],
  ['ACHAT Kiosque Modele', 'Kiosque Modele'],
  ['TWINT Kiosque Modele', 'Kiosque Modele'],
  ['PMT TWINT Kiosque Modele', 'Kiosque Modele'],
  ['BCV-NET REGIE EXEMPLE', 'REGIE EXEMPLE'],
  ['ACHAT TWINT 4471 Kiosque Modele', 'Kiosque Modele'],
  ['PMT CARTE', ''],
  ['VIRT BANC', ''],
  ['PRLV SEPA', ''],
  ['ACHAT', ''],
  ['TWINT', ''],
  ['PMT CARTE 05.01.2026', ''],
  ['ACHAT 05.01.2026 REF 4471', 'REF'],
])('%s', (bank, text) => {
  expect(ruleText('Renamed', bank)).toBe(text)
  expect(ruleText(undefined, bank)).toBe(text)
})

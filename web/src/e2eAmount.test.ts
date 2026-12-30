import { expect, test } from 'vitest'
import { amount } from '../e2e/amount'

// The browser tests run in the CI only: what their helper matches is proved here.
test('matches what a page writes, whatever its spaces and its ’', () => {
  for (const text of [
    '−54,80 CHF',
    '+200,00 reportés',
    '100,00+200,00 reportés',
    '532,10 EUR reçus ÷ 497,50 CHF convertis',
    '90,00 CHF / 100,00 CHF',
    'Restaurants : au-dessus de 40,00 CHF',
    'Noé a saisi −148,60 CHF, Alimentation.',
    'solde 10’000,00 CHF, réparti 7’000,00 CHF',
    '150,00 CHF de plus que la période d’avant au même jour',
  ]) {
    for (const space of [' ', '\u00a0', '\u202f']) {
      expect(text.replaceAll(' ', space)).toMatch(amount(text))
      expect(text.replaceAll(' ', space).replaceAll('’', "'")).toMatch(amount(text))
    }
  }
})

test('takes every other character as written', () => {
  expect('148,60 CHF, Alimentation!').not.toMatch(amount('CHF, Alimentation.'))
  expect('200,00').not.toMatch(amount('+200,00'))
  expect('CHF 1').not.toMatch(amount('(CHF) 1'))
})

test('lets anything come between its parts, in their order', () => {
  const wanted = amount('Courant', '−500,00 CHF', 'frais', '2,50 CHF')
  expect('Courant −500,00\u00a0CHF dont frais 2,50\u00a0CHF').toMatch(wanted)
  expect('frais 2,50 CHF Courant −500,00 CHF').not.toMatch(wanted)
})

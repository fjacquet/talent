import { expect, it } from 'vitest'
import { fold } from './fold'

it('finds a ligature by the letters typed, and ignores accents and case', () => {
  expect(fold('Sœurs').includes(fold('soeurs'))).toBe(true)
  expect(fold('Ex æquo')).toBe('ex aequo')
  expect(fold('Œuvre Éphémère')).toBe('oeuvre ephemere')
})

import { expect, it } from 'vitest'
import { shareText } from './share'

it('says a share in whole percent, and never "0 %" for what is there', () => {
  expect(shareText(0.256, 'en')).toBe('26%')
  expect(shareText(0.004, 'en')).toBe('< 1%')
})

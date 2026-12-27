import { expect, it } from 'vitest'
import { runs } from './runs'

it('breaks the line where a day has no figure, and keeps the place of each day', () => {
  expect(runs([1, 2, undefined, 4, undefined, undefined, 7])).toEqual([
    [
      [0, 1],
      [1, 2],
    ],
    [[3, 4]],
    [[6, 7]],
  ])
  expect(runs([undefined])).toEqual([])
})

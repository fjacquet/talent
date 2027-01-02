import { expect, test } from 'vitest'
import { keepQueue, keptQueue, leaveQueue } from './kept'

const queue = { files: [{ name: 'a.pdf' }, { name: 'b.pdf' }] as File[], index: 0 }

test('the files are kept for who leaves to enter a row, and for nobody else', () => {
  leaveQueue('family', queue)
  expect(keptQueue('family').files).toHaveLength(0)
  keepQueue()
  leaveQueue('family', queue)
  expect(keptQueue('family')).toBe(queue)
  expect(keptQueue('another').files).toHaveLength(0)
})

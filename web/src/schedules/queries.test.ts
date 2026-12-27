import { describe, expect, it } from 'vitest'
import { everyPage } from './queries'

describe('everyPage', () => {
  it('reads on to the last page, so that the oldest are not cut', async () => {
    const pages: Record<string, { operations: number[]; next_cursor?: string }> = {
      '': { operations: [3, 2], next_cursor: 'a' },
      a: { operations: [1] },
    }
    expect(await everyPage(async (cursor) => pages[cursor ?? ''])).toEqual({ operations: [3, 2, 1] })
  })
})

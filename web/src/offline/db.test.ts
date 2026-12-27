import { expect, it, vi } from 'vitest'

// A connection that the system has dropped, as iOS may after a resume, without a word.
it('opens the database again when its connection is gone', async () => {
  let opened = 0
  vi.stubGlobal('indexedDB', {
    open: () => {
      const n = ++opened
      const request: { result?: object; onsuccess?: () => void } = {}
      request.result = {
        transaction: () => {
          if (n === 1) throw new DOMException('closed', 'InvalidStateError')
          const tx: { oncomplete?: () => void; objectStore: () => object; abort: () => void } = {
            objectStore: () => ({ getAll: () => ({ result: ['kept'] }) }),
            abort: () => {},
          }
          setTimeout(() => tx.oncomplete?.())
          return tx
        },
      }
      setTimeout(() => request.onsuccess?.())
      return request
    },
  })
  const { all } = await import('./db')
  expect(await all('queue')).toEqual(['kept'])
  expect(opened).toBe(2)
})

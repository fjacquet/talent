import { expect, it, vi } from 'vitest'

// A connection that the system has dropped, as iOS may after a resume, without a word.
it('opens the database again when its connection is gone', async () => {
  vi.stubGlobal('navigator', { standalone: true })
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

it('keeps nothing in a browser tab, and there erases only when asked to', async () => {
  const open = vi.fn(() => {
    const request: { result?: object; onsuccess?: () => void } = {}
    request.result = {
      transaction: () => {
        const tx: { oncomplete?: () => void; objectStore: () => object; abort: () => void } = {
          objectStore: () => ({ getAll: () => ({ result: [] }), clear: () => ({}) }),
          abort: () => {},
        }
        setTimeout(() => tx.oncomplete?.())
        return tx
      },
    }
    setTimeout(() => request.onsuccess?.())
    return request
  })
  vi.stubGlobal('indexedDB', { open })
  vi.stubGlobal('navigator', {})
  vi.stubGlobal('matchMedia', () => ({ matches: false }))
  vi.resetModules()
  const { all, put, canKeep, transaction, installed } = await import('./db')
  expect(installed()).toBe(false)
  await expect(put('queue', { id: '1' })).rejects.toThrow()
  await expect(all('copy')).rejects.toThrow()
  expect(await canKeep()).toBe(false)
  expect(open).not.toHaveBeenCalled()
  await transaction('copy', 'readwrite', (s) => s.clear(), true)
  expect(open).toHaveBeenCalled()
  vi.stubGlobal('matchMedia', () => ({ matches: true }))
  expect(installed()).toBe(true)
})

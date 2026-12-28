import { afterEach, expect, it, vi } from 'vitest'
import { readText, upload } from './upload'

afterEach(() => vi.unstubAllGlobals())

it('says that a file cannot be read, not that the passkey failed', async () => {
  vi.stubGlobal(
    'FileReader',
    class {
      error = new DOMException('gone', 'NotFoundError')
      onerror?: () => void
      readAsDataURL() {
        setTimeout(() => this.onerror?.())
      }
    },
  )
  const sent = upload('s', new Blob() as File, undefined, new AbortController().signal, () => {})
  await expect(sent).rejects.toMatchObject({ code: 'unreadable_file' })
})

it('says of a file that cannot be read that it is unreadable', async () => {
  const gone = { text: () => Promise.reject(new DOMException('gone', 'NotReadableError')) } as File
  await expect(readText(gone)).rejects.toMatchObject({ code: 'unreadable_file' })
})

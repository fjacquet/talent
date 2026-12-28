// The one request that `fetch` cannot do: a large file, with how much of it has left.
import { ApiError, check } from '../api/client'
import type { Mapping, Preview } from './model'

/** The text of a chosen file: moved, or not yet fetched from the cloud, it is said unreadable. */
export const readText = (file: File) =>
  file.text().catch(() => {
    throw new ApiError(422, 'unreadable_file')
  })

async function base64(file: File): Promise<string> {
  const url = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    // Moved, or not yet fetched from the cloud, since it was chosen.
    reader.onerror = () => reject(new ApiError(422, 'unreadable_file'))
    reader.readAsDataURL(file)
  })
  return url.slice(url.indexOf(',') + 1)
}

/** `progress` is told the part sent, from 0 to 1. An abort rejects with the reason of the signal. */
export async function upload(
  space: string,
  file: File,
  mapping: Mapping | undefined,
  signal: AbortSignal,
  progress: (sent: number) => void,
  more?: { remap?: boolean; peek?: boolean },
): Promise<Preview> {
  const body = JSON.stringify({ name: file.name, data: await base64(file), mapping, ...more })
  signal.throwIfAborted()
  const response = await new Promise<Response>((resolve, reject) => {
    const request = new XMLHttpRequest()
    const stop = () => request.abort()
    request.open('POST', `/api/v1/spaces/${space}/imports`)
    request.setRequestHeader('Content-Type', 'application/json')
    // As long as the server gives an upload.
    request.timeout = 150_000
    request.upload.onprogress = (event) => event.lengthComputable && progress(event.loaded / event.total)
    request.onload = () => {
      try {
        const type = request.getResponseHeader('Content-Type') ?? ''
        const answer = { status: request.status, ok: request.status < 300, headers: new Headers({ 'Content-Type': type }) }
        resolve(check(answer, request.responseText))
      } catch (error) {
        reject(error)
      }
    }
    request.onerror = request.ontimeout = () => reject(new ApiError(0, 'offline'))
    request.onabort = () => reject(signal.reason)
    request.onloadend = () => signal.removeEventListener('abort', stop)
    signal.addEventListener('abort', stop)
    request.send(body)
  })
  return response.json()
}

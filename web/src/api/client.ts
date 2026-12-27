// The only way to the API. Every failure is an ApiError; a success is what the contract describes.
import createClient from 'openapi-fetch'
import type { components, paths } from './schema'

export type Operation = components['schemas']['Operation']

export class ApiError extends Error {
  constructor(
    /** 0 when offline. */
    readonly status: number,
    /** A code of the contract, `offline` or `bad_answer`. */
    readonly code: string,
    readonly field?: string,
    /** The operation as it is now, on a version conflict. */
    readonly current?: Operation,
  ) {
    super(code)
  }
}

const lost = new Set<() => void>()

/** Calls back when an answer says that there is no session. Returns how to stop. */
export function onSessionLost(listener: () => void): () => void {
  lost.add(listener)
  return () => void lost.delete(listener)
}

// Whether the server last failed to answer, for the screens to say it.
let down = false
const watching = new Set<() => void>()
export const connection = {
  subscribe: (changed: () => void) => {
    watching.add(changed)
    return () => void watching.delete(changed)
  },
  down: () => down,
  set(value: boolean) {
    if (value === down) return
    down = value
    watching.forEach((changed) => changed())
  },
}

/** What a reading answers from the device when the server does not: undefined when nothing was kept. */
let kept: ((url: URL) => Promise<unknown>) | undefined
export const readFromDevice = (read: typeof kept) => {
  kept = read
}

const patience = 10_000
// Reading, writing and taking back a bank file of thousands of rows takes the server tens of seconds.
const slow = /\/(imports|undo|copy)(\/|\?|$)/
// The client chooses the id of these, so the server answers a second sending like the first.
const ownId = /\/spaces\/[^/]+\/(operations|transfers)$/

const isObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)

async function send(request: Request): Promise<Response> {
  const attempts = request.method === 'GET' || (request.method === 'POST' && ownId.test(new URL(request.url).pathname)) ? 2 : 1
  for (let n = 1; ; n++) {
    try {
      const response = await fetch(request.clone(), {
        signal: AbortSignal.any([request.signal, AbortSignal.timeout(slow.test(request.url) ? 6 * patience : patience)]),
      })
      // Read here: a connection lost in the middle of the body is a network failure too.
      const text = await response.text()
      // A proxy that cannot reach the server answers for it.
      if (response.status === 502 || response.status === 504) return await unanswered(request, new ApiError(response.status, 'bad_answer'))
      connection.set(false)
      return check(response, text)
    } catch (error) {
      if (error instanceof ApiError) throw error
      request.signal.throwIfAborted() // given up by the caller: not a failure
      if (n === attempts) return unanswered(request, new ApiError(0, 'offline'))
    }
  }
}

/** Without an answer: a reading comes from what the device kept, else this is the failure. */
async function unanswered(request: Request, failure: ApiError): Promise<Response> {
  connection.set(true)
  const body = request.method === 'GET' ? await kept?.(new URL(request.url)).catch(() => undefined) : undefined
  if (body === undefined) throw failure
  return new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })
}

export function check({ status, ok, headers }: Pick<Response, 'status' | 'ok' | 'headers'>, text: string): Response {
  // 304: the copy of the device is still the right one.
  if (status === 204 || status === 304) return new Response(null, { status })
  let body: unknown
  try {
    body = JSON.parse(text)
  } catch {
    body = undefined
  }
  const type = headers.get('Content-Type')?.split(';')[0].trim()
  if (ok && type === 'application/json' && isObject(body)) return new Response(text, { status, headers })
  if (!ok && type === 'application/problem+json' && isObject(body)) {
    const { code, field, current } = body
    if (typeof code === 'string' && (code !== 'version_conflict' || isObject(current))) {
      if (code === 'unauthenticated') lost.forEach((listener) => listener())
      throw new ApiError(status, code, typeof field === 'string' ? field : undefined, current as Operation | undefined)
    }
  }
  throw new ApiError(status, 'bad_answer')
}

export const createApi = (baseUrl = '/api/v1') => createClient<paths>({ baseUrl, fetch: send })

export const api = createApi()

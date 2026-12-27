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

const deleted = new Set<() => void>()

/** Calls back when an answer says that the family asked about was deleted. Returns how to stop. */
export function onSpaceDeleted(listener: () => void): () => void {
  deleted.add(listener)
  return () => void deleted.delete(listener)
}

/** Calls back when an answer says that there is no session. Returns how to stop. */
export function onSessionLost(listener: () => void): () => void {
  lost.add(listener)
  return () => void lost.delete(listener)
}

const patience = 10_000
// Reading, writing and taking back a bank file of thousands of rows takes the server tens of seconds.
const slow = /\/(imports|undo)(\/|\?|$)/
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
      return check(response, await response.text())
    } catch (error) {
      if (error instanceof ApiError) throw error
      request.signal.throwIfAborted() // given up by the caller: not a failure
      if (n === attempts) throw new ApiError(0, 'offline')
    }
  }
}

export function check({ status, ok, headers }: Pick<Response, 'status' | 'ok' | 'headers'>, text: string): Response {
  if (status === 204) return new Response(null, { status })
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
      if (code === 'space_deleted') deleted.forEach((listener) => listener())
      throw new ApiError(status, code, typeof field === 'string' ? field : undefined, current as Operation | undefined)
    }
  }
  throw new ApiError(status, 'bad_answer')
}

export const createApi = (baseUrl = '/api/v1') => createClient<paths>({ baseUrl, fetch: send })

export const api = createApi()

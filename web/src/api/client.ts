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

/** What a reading answers from the device when the server does not, and when that was asked for. */
let kept: ((url: URL) => Promise<{ body: unknown; asked: number } | undefined>) | undefined
export const readFromDevice = (read: typeof kept) => {
  kept = read
}

/** How long unused data stays in memory. */
export const keptFor = 4 * 60 * 60_000

// What this page was answered and wrote: the copy never replaces something newer on screen.
const answered = new Map<string, number>()
let wrote = 0
const operations = new Set<string>()
/** Whether an answer of the server has shown this operation. */
export const seenByServer = (id: string) => operations.has(id)

const writings = new Set<() => void>()
/** Calls back after each writing of the books that the server accepted. */
export function onWritten(listener: () => void) {
  writings.add(listener)
  return () => void writings.delete(listener)
}

function heard(request: Request, asked: number, response: Response, text: string) {
  const { pathname } = new URL(request.url)
  if (request.method === 'GET') answered.set(request.url, asked)
  if (/\/operations(\/[^/]+)?$/.test(pathname) && response.status < 300 && text) {
    const body = JSON.parse(text) as { id?: string; operations?: { id: string }[] }
    for (const o of body.operations ?? [body]) if (o.id) operations.add(o.id)
  }
  // A tick and an answer of a preview change no book: the copy would be asked for, the same, each time.
  if (request.method !== 'GET' && /\/spaces\//.test(pathname) && !/\/(ticks|imports\/preview)$/.test(pathname)) {
    wrote = Date.now()
    writings.forEach((listener) => listener())
  }
}

const patience = 10_000
// Reading, writing and taking back a bank file of thousands of rows takes the server tens of seconds; a
// search of quotes asks its source one request a second.
const slow = /\/(imports|undo|copy|quote-search)(\/|\?|$)/
// The client chooses the id of these, so the server answers a second sending like the first.
const ownId = /\/spaces\/[^/]+\/(operations|transfers)$/

const isObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)

const codeOf = (text: string) => {
  try {
    return (JSON.parse(text) as { code?: unknown } | null)?.code
  } catch {
    return undefined
  }
}

async function send(request: Request): Promise<Response> {
  const attempts = request.method === 'GET' || (request.method === 'POST' && ownId.test(new URL(request.url).pathname)) ? 2 : 1
  const asked = Date.now()
  for (let n = 1; ; n++) {
    try {
      const response = await fetch(request.clone(), {
        signal: AbortSignal.any([request.signal, AbortSignal.timeout(slow.test(request.url) ? 6 * patience : patience)]),
      })
      // Read here: a connection lost in the middle of the body is a network failure too.
      const text = await response.text()
      // A proxy that cannot reach the server answers for it.
      if (response.status === 502 || response.status === 504) return await unanswered(request, new ApiError(response.status, 'bad_answer'))
      // So does the server itself when its database is out of reach.
      if (response.status === 503 && codeOf(text) === 'unavailable') return await unanswered(request, new ApiError(503, 'unavailable'))
      connection.set(false)
      const checked = check(response, text)
      if (response.ok) heard(request, asked, response, text)
      return checked
    } catch (error) {
      if (error instanceof ApiError) throw error
      request.signal.throwIfAborted() // given up by the caller: not a failure
      if (n === attempts) return unanswered(request, new ApiError(0, 'offline'))
    }
  }
}

/**
 * Without an answer: a reading comes from what the device kept, unless what this page shows is newer;
 * else this is the failure.
 */
async function unanswered(request: Request, failure: ApiError): Promise<Response> {
  const found = request.method === 'GET' ? await kept?.(new URL(request.url)).catch(() => undefined) : undefined
  const shown = answered.get(request.url)
  // One lost reading of something on screen: it stays, and is said to be perhaps old.
  // Past `keptFor` it may be gone from memory: the copy then.
  if (shown !== undefined && Date.now() - shown < keptFor && !(found && wrote > shown && found.asked >= wrote)) throw failure
  connection.set(true)
  if (!found) throw failure
  return new Response(JSON.stringify(found.body), { headers: { 'Content-Type': 'application/json' } })
}

export function check({ status, ok, headers }: Pick<Response, 'status' | 'ok' | 'headers'>, text: string): Response {
  // 304: the copy of the device is still the right one.
  if (status === 204 || status === 304) return new Response(null, { status, headers: headers as Headers })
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
    if (typeof code === 'string' && (code !== 'version_conflict' || current === undefined || isObject(current))) {
      if (code === 'unauthenticated') lost.forEach((listener) => listener())
      if (code === 'space_deleted') deleted.forEach((listener) => listener())
      throw new ApiError(status, code, typeof field === 'string' ? field : undefined, current as Operation | undefined)
    }
  }
  throw new ApiError(status, 'bad_answer')
}

export const createApi = (baseUrl = '/api/v1') => createClient<paths>({ baseUrl, fetch: send })

export const api = createApi()

import { afterEach, expect, test, vi } from 'vitest'
import { ApiError, createApi } from './client'

const space = '01890000-0000-7000-8000-000000000001'
const api = createApi('http://talent.test/api/v1')

const json = (status: number, body: unknown, type = status < 400 ? 'application/json' : 'application/problem+json') =>
  new Response(typeof body === 'string' ? body : JSON.stringify(body), { status, headers: { 'Content-Type': type } })
const problem = (status: number, code: string, more = {}) =>
  json(status, { type: 'about:blank', title: 'x', status, code, ...more })
const lost = () => Promise.reject(new TypeError('fetch failed'))

/** Each call to fetch takes the next answer; the requests that were sent are kept. */
function server(...answers: (() => Response | Promise<Response>)[]) {
  const sent: { method: string; url: string; body: string }[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    sent.push({ method: request.method, url: request.url, body: await request.text() })
    const answer = answers.shift()
    if (!answer) throw new Error('one request too many')
    return answer()
  })
  return sent
}
afterEach(() => vi.unstubAllGlobals())

const failure = (promise: Promise<unknown>) =>
  promise.then(
    () => expect.unreachable(),
    (error: unknown) => {
      expect(error).toBeInstanceOf(ApiError)
      const { status, code, field, current } = error as ApiError
      return { status, code, field, current }
    },
  )

const me = () => api.GET('/me')
const operation = { id: space, account_id: space, amount: { amount: '-1.00', currency: 'CHF' } }
const enter = () => api.POST('/spaces/{space}/operations', { params: { path: { space } }, body: operation })
const category = () =>
  api.POST('/spaces/{space}/categories', { params: { path: { space } }, body: { name: 'a', sense: 'expense' } })

test('a success gives the data', async () => {
  server(() => json(200, { id: space }))
  expect((await me()).data).toEqual({ id: space })
})

test('an empty 204 is a success', async () => {
  server(() => new Response(null, { status: 204 }))
  await expect(api.POST('/auth/logout')).resolves.toBeDefined()
})

test('a refusal keeps status, code, field and the current operation', async () => {
  server(() => problem(400, 'invalid_request', { field: 'name' }))
  expect(await failure(category())).toEqual({ status: 400, code: 'invalid_request', field: 'name' })
  server(() => problem(409, 'version_conflict', { current: { version: 3 } }))
  expect(await failure(enter())).toEqual({ status: 409, code: 'version_conflict', current: { version: 3 } })
})

// A series or a budget sends no current state with it: only an operation is compared field by field.
test('a version conflict without a current state is still said as one', async () => {
  server(() => problem(409, 'version_conflict'))
  expect(await failure(me())).toMatchObject({ code: 'version_conflict' })
})

test.each([
  ['a page from a proxy', () => json(502, '<html>', 'text/html')],
  ['a portal that answers 200', () => json(200, '<html>', 'text/html')],
  ['JSON cut short', () => json(200, '{"id":')],
  ['a success without body', () => new Response(null, { status: 200 })],
  ['a success that is no object', () => json(200, 'null')],
  ['a problem without code', () => json(500, { title: 'x' }, 'application/problem+json')],
])('%s is bad_answer', async (_, answer) => {
  server(answer)
  expect(await failure(me())).toMatchObject({ code: 'bad_answer' })
})

test('nothing answering is offline, after one retry of a read', async () => {
  const sent = server(lost, lost)
  expect(await failure(me())).toEqual({ status: 0, code: 'offline' })
  expect(sent).toHaveLength(2)
})

test('a database out of reach is no answer: the device reads instead, a write keeps its failure', async () => {
  const { connection, readFromDevice } = await import('./client')
  readFromDevice(async () => ({ body: { id: 'kept' }, asked: 1 }))
  server(() => problem(503, 'unavailable'))
  expect((await api.GET('/spaces/{space}/accounts', { params: { path: { space } } })).data).toEqual({ id: 'kept' })
  expect(connection.down()).toBe(true)
  const sent = server(() => problem(503, 'unavailable'))
  expect(await failure(enter())).toMatchObject({ status: 503, code: 'unavailable' })
  expect(sent).toHaveLength(1)
  server(() => problem(503, 'busy'))
  expect(await failure(me())).toMatchObject({ status: 503, code: 'busy' })
  expect(connection.down()).toBe(false)
  readFromDevice(undefined)
})

test('a read that answers the second time succeeds', async () => {
  server(lost, () => json(200, { id: space }))
  expect((await me()).data).toEqual({ id: space })
})

test('an operation or a transfer carries its own id: sent again, the same', async () => {
  const sent = server(lost, () => json(201, { id: space }))
  await enter()
  expect(sent.map((r) => r.body)).toEqual([JSON.stringify(operation), JSON.stringify(operation)])

  const transfers = server(lost, lost)
  await failure(api.POST('/spaces/{space}/transfers', { params: { path: { space } }, body: {} as never }))
  expect(transfers).toHaveLength(2)
})

test.each([
  ['a new category', category],
  ['a change', () => api.PATCH('/spaces/{space}/operations/{id}', { params: { path: { space, id: space } }, body: { version: 1 } })],
  ['a link', () => api.POST('/spaces/{space}/transfers/link', { params: { path: { space } }, body: { operation_ids: [] } })],
])('%s is never sent again by itself', async (_, write) => {
  const sent = server(lost)
  expect(await failure(write())).toMatchObject({ code: 'offline' })
  expect(sent).toHaveLength(1)
})

test('what the caller gives up is not reported as offline, nor retried', async () => {
  const sent = server(lost)
  const controller = new AbortController()
  controller.abort()
  await expect(api.GET('/me', { signal: controller.signal })).rejects.toMatchObject({ name: 'AbortError' })
  expect(sent.length).toBeLessThanOrEqual(1)
})

test('a tick or an answer of a preview changes no book: no new copy is asked for', async () => {
  const { onWritten } = await import('./client')
  let written = 0
  const stop = onWritten(() => written++)
  const ok = () => json(200, {})
  server(ok, ok, ok)
  await api.PUT('/spaces/{space}/statements/{id}/ticks', { params: { path: { space, id: space } }, body: { operation_ids: [], ticked: true } as never })
  await api.PATCH('/spaces/{space}/imports/preview', { params: { path: { space } }, body: {} })
  expect(written).toBe(0)
  await api.POST('/spaces/{space}/imports/preview/commit', { params: { path: { space } }, body: { digest: 'd' } })
  expect(written).toBe(1)
  stop()
})

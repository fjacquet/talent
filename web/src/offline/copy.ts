// The copy on the device: whose it is, when it is renewed, shown and erased.
import { api, ApiError, onSessionLost, readFromDevice } from '../api/client'
import { all, installed, remove, transaction } from './db'
import { answer, fresh, toKeep, type Stored } from './read'
import { confirmSent, forgetSent, queued, sentBefore } from './queue'

type Profile = Stored['me']

// The person this page was opened for: no other copy answers it.
let person: string | undefined

// Counts the sign-outs: a copy asked for before one is not kept after it.
const erased = 'erased'
type Mark = { key: typeof erased; n: number }

const copies = async () => (await all<Stored>('copy')).filter((c) => c.key !== erased)

async function kept(url: URL) {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  // The profile is that of whoever signed in last: the guard of the page sends another person away.
  const list = (await copies()).filter((c) => fresh(c) && (path === '/me' || !person || c.me.id === person))
  for (const copy of list.sort((a, b) => b.at - a.at)) {
    const body = answer(copy, path, url.searchParams)
    if (body !== undefined) return { body, asked: copy.asked }
  }
}
readFromDevice(kept)

/** Sign-out, or a session that ended: nothing of the books stays, in a tab too. */
export const forget = () =>
  transaction(
    'copy',
    'readwrite',
    (store) => {
      const mark = store.get(erased)
      mark.onsuccess = () => {
        store.clear()
        store.put({ key: erased, n: ((mark.result as Mark | undefined)?.n ?? 0) + 1 })
      }
    },
    true,
  )
    .then(forgetSent)
    .catch(() => {})
onSessionLost(() => void forget())

/** After thirty days without contact a copy is erased, at the next opening. */
export async function expire() {
  for (const copy of await copies().catch(() => [])) if (!fresh(copy)) await remove('copy', copy.key)
}
void expire()

const listeners = new Set<(gone: boolean) => void>()
/** Calls back when the copy kept has changed; `gone` when the person is no longer in the family. */
export function onCopy(listener: (gone: boolean) => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}
const tell = (gone = false) => listeners.forEach((listener) => listener(gone))

/** The copies of another person, and of a family one has left, go. */
export async function keepOnly(me: Profile) {
  person ??= me.id
  for (const copy of await copies().catch(() => [])) {
    if (copy.me.id !== me.id || !me.spaces.some((s) => s.id === copy.space)) await remove('copy', copy.key)
  }
  // No copy of a family one is no longer in will come to hold what the server already has.
  const gone = (await queued()).filter((e) => e.user === me.id && e.sent && !me.spaces.some((s) => s.id === e.space))
  if (gone.length) await confirmSent(gone.map((e) => e.id))
}

export const copyOf = async (user: string, space: string) =>
  (await copies().catch(() => [])).find((c) => c.key === `${user}/${space}`)

const marked = async () => (await transaction<Mark | undefined>('copy', 'readonly', (s) => s.get(erased)))?.n ?? 0

/** Asks the server for the copy. A failure leaves the old one: the next contact tries again. */
async function fetchCopy(me: Profile, space: string): Promise<boolean> {
  const key = `${me.id}/${space}`
  // In a tab nothing would be kept: not even asked for.
  if (!installed()) return false
  try {
    const asked = Date.now()
    const signOuts = await marked()
    const old = await copyOf(me.id, space)
    // What was answered before the copy is asked for is in it.
    const sent = await sentBefore(me.id, space)
    const { data, response } = await api.GET('/spaces/{space}/copy', {
      params: { path: { space }, header: old ? { 'If-None-Match': old.etag } : {} },
    })
    const unchanged = response.status === 304 && old
    const books = unchanged ? old.data : data
    // Asked under the session of someone else: not ours to keep.
    if (!books || books.user !== me.id) return false
    const stored: Stored = {
      key,
      me: toKeep(me),
      space,
      etag: unchanged ? old.etag : (response.headers.get('ETag') ?? ''),
      at: Date.now(),
      asked,
      // The time of the server: an older answer never replaces a newer copy.
      date: Date.parse(response.headers.get('Date') ?? '') || 0,
      data: books,
    }
    let written = false
    await transaction('copy', 'readwrite', (store) => {
      const mark = store.get(erased)
      mark.onsuccess = () => {
        if (((mark.result as Mark | undefined)?.n ?? 0) !== signOuts) return
        const before = store.get(key)
        before.onsuccess = () => {
          if (before.result && (before.result as Stored).date > stored.date) return
          store.put(stored)
          written = true
        }
      }
    })
    if (written) {
      await confirmSent(sent)
      tell()
    }
    return written
  } catch (error) {
    // Removed from the family: its books go at once.
    // Only the server's own 404: a proxy answers one too while the server restarts.
    // A deleted family goes the same way.
    if (error instanceof ApiError && (error.code === 'not_found' || error.code === 'space_deleted')) {
      await remove('copy', key).catch(() => {})
      tell(true)
    }
    // Else no answer, or no room: the copy kept is the last that could be.
    return false
  }
}

// One at a time, across the tabs too: answers arrive in the order they were asked.
export const refresh = async (me: Profile, space: string): Promise<boolean> =>
  navigator.locks ? await navigator.locks.request('talent-copy', () => fetchCopy(me, space)) : fetchCopy(me, space)

const often = 60_000
// The last time one arrived: a failure does not use up the minute.
let last = 0
let later: ReturnType<typeof setTimeout> | undefined
let running: Promise<void> | undefined
let again = false

/** At most one request at a time; what is asked meanwhile is asked once more after it. */
function ask(me: Profile, space: string): Promise<void> {
  again = true
  running ??= (async () => {
    while (again) {
      again = false
      if (await refresh(me, space)) last = Date.now()
    }
  })().finally(() => (running = undefined))
  return running
}

/** `now` after a writing, so that it is in the copy at once; else at most once a minute. */
export function renew(me: Profile, space: string, now = false): Promise<void> {
  if (now) return ask(me, space)
  later ??= setTimeout(
    () => {
      later = undefined
      void ask(me, space)
    },
    Math.max(0, last + often - Date.now()),
  )
  return Promise.resolve()
}

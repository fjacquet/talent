// The copy on the device: whose it is, when it is renewed, shown and erased.
import { api, onSessionLost, readFromDevice } from '../api/client'
import { all, remove, transaction } from './db'
import { answer, fresh, type Stored } from './read'
import { confirmSent, forgetSent, sentBefore } from './queue'

type Profile = Stored['me']

// The person this page was opened for: no other copy answers it.
let person: string | undefined

// Written at sign-out: a copy asked for before is not kept after.
const erased = 'erased'

const copies = async () => (await all<Stored>('copy')).filter((c) => c.key !== erased)

async function kept(url: URL): Promise<unknown> {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  // The profile is that of whoever signed in last: the guard of the page sends another person away.
  const list = (await copies()).filter((c) => fresh(c) && (path === '/me' || !person || c.me.id === person))
  for (const copy of list.sort((a, b) => b.at - a.at)) {
    const body = answer(copy, path, url.searchParams)
    if (body !== undefined) return body
  }
}
readFromDevice(kept)

/** Sign-out, or a session that ended: nothing of the books stays. */
export const forget = () =>
  transaction('copy', 'readwrite', (store) => {
    store.clear()
    store.put({ key: erased, at: Date.now() })
  })
    .then(forgetSent)
    .catch(() => {})
onSessionLost(() => void forget())

/** Another person signed in here: the copy of the one before goes. */
export async function keepOnly(user: string) {
  person ??= user
  for (const copy of await copies().catch(() => [])) if (copy.me.id !== user) await remove('copy', copy.key)
}

export const copyOf = async (user: string, space: string) =>
  (await copies().catch(() => [])).find((c) => c.key === `${user}/${space}`)

/** Asks the server for the copy. A failure leaves the old one: the next contact tries again. */
export async function refresh(me: Profile, space: string): Promise<boolean> {
  const started = Date.now()
  try {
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
      key: `${me.id}/${space}`,
      me,
      space,
      etag: unchanged ? old.etag : (response.headers.get('ETag') ?? ''),
      at: Date.now(),
      data: books,
    }
    await transaction('copy', 'readwrite', (store) => {
      const mark = store.get(erased)
      mark.onsuccess = () => {
        if (!mark.result || (mark.result as { at: number }).at < started) store.put(stored)
      }
    })
    await confirmSent(sent)
    return true
  } catch {
    // No answer, or no room: the copy kept is the last that could be.
    return false
  }
}

const often = 60_000
// The last time one arrived: a failure does not use up the minute.
let last = 0
let later: ReturnType<typeof setTimeout> | undefined

const ask = async (me: Profile, space: string) => {
  if (await refresh(me, space)) last = Date.now()
}

/** At most once a minute; `now` after something was sent, so that it is in the copy at once. */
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

// The expenses and incomes entered on this device, kept before anything is sent and taken out only
// after the server has answered. Each belongs to one person and one space.
import { api, ApiError, type Operation } from '../api/client'
import type { paths } from '../api/schema'
import { all, put, remove, transaction } from './db'

export type Input = paths['/spaces/{space}/operations']['post']['requestBody']['content']['application/json']
/** `sent`: the server has it, the copy not yet. `refused`: the code of the answer, for the person to correct. */
export type Queued = { id: string; user: string; space: string; input: Input; sent?: boolean; refused?: string }

const listening = { changed: new Set<() => void>(), sent: new Set<() => void>() }
export function onQueue(event: keyof typeof listening, listener: () => void) {
  listening[event].add(listener)
  return () => void listening[event].delete(listener)
}
const tell = (event: keyof typeof listening) => listening[event].forEach((listener) => listener())

/** Oldest first: the ids are made in order. Empty when nothing can be kept. */
export const queued = () => all<Queued>('queue').catch((): Queued[] => [])

const one = (id: string) => transaction<Queued | undefined>('queue', 'readonly', (s) => s.get(id))

export async function erase(id: string) {
  await remove('queue', id)
  tell('changed')
}

// Not the server being away, nor the session: these would come back the same.
const permanent = [400, 403, 404, 409, 410, 413, 415, 422]
const passing = ['passkey_required', 'reauth_required', 'cross_origin', 'other_user', 'bad_answer']
export const refusal = (error: ApiError) => permanent.includes(error.status) && !passing.includes(error.code)

// One tab at a time. Without the Locks API, the ids still keep anything from counting twice.
const locked = async <T>(name: string, work: () => Promise<T>): Promise<T> =>
  navigator.locks ? await navigator.locks.request(name, work) : work()
const unlessHeld = async <T>(name: string, held: T, work: () => Promise<T>): Promise<T> =>
  navigator.locks ? await navigator.locks.request(name, { ifAvailable: true }, async (lock) => (lock ? work() : held)) : work()

/** While an entry is being corrected, no tab sends it. Returns how to let go. */
export function hold(id: string): () => void {
  let release!: () => void
  const released = new Promise<void>((resolve) => (release = resolve))
  void navigator.locks?.request(`talent-entry-${id}`, () => released)
  return release
}

const post = async (user: string, space: string, body: Input) =>
  (await api.POST('/spaces/{space}/operations', { params: { path: { space }, header: { 'Talent-User': user } }, body })).data!

/**
 * Sends what `user` has waiting, one by one and in order, until the server cannot be reached. `own` is
 * the entry of the form that asks, which holds it itself.
 */
export function flush(user: string, own?: string): Promise<Map<string, Operation | ApiError>> {
  return locked('talent-queue', async () => {
    const outcomes = new Map<string, Operation | ApiError>()
    for (const { id } of (await queued()).filter((e) => e.user === user && !e.sent && !e.refused)) {
      const send = async () => {
        // As it is now: it may have been corrected or erased since the list was read.
        const entry = await one(id)
        if (!entry || entry.sent || entry.refused) return true
        try {
          outcomes.set(id, await post(user, entry.space, entry.input))
          // Not marked, it is sent again and answered as already there.
          await put('queue', { ...entry, sent: true }).catch(() => {})
        } catch (error) {
          if (!(error instanceof ApiError)) throw error
          outcomes.set(id, error)
          if (!refusal(error)) return false
          await put('queue', { ...entry, refused: error.code }).catch(() => {})
        }
        return true
      }
      if (!(await (id === own ? send() : unlessHeld(`talent-entry-${id}`, true, send)))) break
    }
    if (outcomes.size) tell('changed')
    if ([...outcomes.values()].some((o) => !(o instanceof ApiError))) tell('sent')
    return outcomes
  })
}

/**
 * Keeps the entry, then tries to send it. Answers what the server saved, or undefined when it waits.
 * `replaces` is the entry that this one corrects.
 */
export async function enter(user: string, space: string, input: Input, replaces?: string): Promise<Operation | undefined> {
  try {
    await put('queue', { id: input.id, user, space, input } satisfies Queued)
  } catch {
    // Nothing can be kept here: sent as it is, and a failure is said.
    return post(user, space, input)
  }
  if (replaces && replaces !== input.id) await remove('queue', replaces)
  tell('changed')
  const outcome = (await flush(user, input.id)).get(input.id)
  if (!(outcome instanceof ApiError)) return outcome
  if (refusal(outcome)) {
    // A new one is still in the form; a corrected one stays with its new reason, unless the first
    // version turns out to be saved.
    if (!replaces || outcome.code === 'id_reused') await erase(input.id)
    throw outcome
  }
  // The session ended: kept for after the sign-in, and the form says to sign in.
  if (outcome.code === 'unauthenticated') throw outcome
  return undefined
}

/** Sign-out and ended session: what the server already has does not stay on the device. */
export async function forgetSent() {
  for (const e of await queued()) if (e.sent) await remove('queue', e.id)
}

export const sentBefore = async (user: string, space: string) =>
  (await queued()).filter((e) => e.user === user && e.space === space && e.sent).map((e) => e.id)

/** A copy has arrived that was asked for after these were sent: it holds them. */
export async function confirmSent(ids: string[]) {
  for (const id of ids) await remove('queue', id)
  if (ids.length) tell('changed')
}

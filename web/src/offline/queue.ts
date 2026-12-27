// The expenses and incomes entered on this device, kept before anything is sent and taken out only
// after the server has answered. Each belongs to one person and one space.
import { api, ApiError, type Operation } from '../api/client'
import type { paths } from '../api/schema'
import { all, change, put, transaction } from './db'

export type Input = paths['/spaces/{space}/operations']['post']['requestBody']['content']['application/json']
/**
 * `rev` grows with each correction. `sent`: the server has it, the copy not yet. `refused`: the code of
 * the answer, for the person to correct.
 */
export type Queued = { id: string; user: string; space: string; input: Input; rev: number; sent?: boolean; refused?: string }

const listening = { changed: new Set<() => void>(), sent: new Set<() => void>() }
let channel: BroadcastChannel | undefined
export function onQueue(event: keyof typeof listening, listener: () => void) {
  if (!channel && typeof BroadcastChannel !== 'undefined') {
    channel = new BroadcastChannel('talent-queue')
    channel.onmessage = () => listening.changed.forEach((l) => l())
  }
  listening[event].add(listener)
  return () => void listening[event].delete(listener)
}
function tell(event: keyof typeof listening) {
  listening[event].forEach((listener) => listener())
  if (event === 'changed') channel?.postMessage(event)
}

/** Oldest first: the ids are made in order. Empty when nothing can be kept. */
export const queued = () => all<Queued>('queue').catch((): Queued[] => [])

const one = (id: string) => transaction<Queued | undefined>('queue', 'readonly', (s) => s.get(id))

// The queue is only ever changed one entry at a time, from what the entry is at that moment.
const update = (id: string, next: (entry: Queued | undefined) => Queued | null | undefined) => change<Queued>('queue', id, next)
const unsent = (id: string) => update(id, (e) => (e && !e.sent ? null : undefined))

// Not the server being away, nor the session: these would come back the same.
const permanent = [400, 403, 404, 409, 410, 413, 415, 422]
const passing = ['passkey_required', 'reauth_required', 'cross_origin', 'other_user', 'bad_answer']
export const refusal = (error: ApiError) => permanent.includes(error.status) && !passing.includes(error.code)

// Three failures of the server on one entry let the others pass, until the next opening.
const failures = new Map<string, number>()
const failureKey = (e: Queued) => `${e.id}@${e.rev}`
export const stuck = (e: Queued) => (failures.get(failureKey(e)) ?? 0) >= 3
/** A new opening, or a return to the app: what was set aside is tried again. */
export const retryStuck = () => failures.clear()

// One tab at a time. Without the Locks API, the revisions still keep a correction from being lost.
const locked = async <T>(name: string, work: () => Promise<T>): Promise<T> =>
  navigator.locks ? await navigator.locks.request(name, work) : work()
const unlessHeld = async <T>(name: string, held: T, work: () => Promise<T>): Promise<T> =>
  navigator.locks ? await navigator.locks.request(name, { ifAvailable: true }, async (lock) => (lock ? work() : held)) : work()

// Held by who sends it, or by the form that has it open.
const lockOf = (id: string) => `talent-entry-${id}`
const sendingLock = 'talent-sending-'

/** The entries on their way to the server now, from any tab. */
export const sending = async () =>
  new Set((await navigator.locks?.query())?.held?.flatMap((l) => (l.name?.startsWith(sendingLock) ? [l.name.slice(sendingLock.length)] : [])))

/** While a form has an entry open, no tab sends it. `granted` once no send is running. Returns how to let go. */
export function hold(id: string, granted?: () => void): () => void {
  let release!: () => void
  const released = new Promise<void>((resolve) => (release = resolve))
  if (navigator.locks) {
    void navigator.locks.request(lockOf(id), () => {
      granted?.()
      return released
    })
  } else granted?.()
  return release
}

/** Erases an entry that nobody is sending; false when it is on its way, or in an open form. */
export const erase = (id: string) =>
  unlessHeld(lockOf(id), false, async () => {
    // A form that was left during its own send no longer holds it.
    if ((await sending()).has(id)) return false
    await unsent(id)
    tell('changed')
    return true
  })

/** For the form that holds the entry and gives it up. */
export async function discard(id: string) {
  await unsent(id).catch(() => {})
  tell('changed')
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
    for (const { id } of (await queued()).filter((e) => e.user === user && !e.sent && !e.refused && !stuck(e))) {
      const send = async () => {
        // As it is now: it may have been corrected or erased since the list was read.
        const entry = await one(id)
        if (!entry || entry.sent || entry.refused) return true
        // The answer is for this revision only.
        const mark = (with_: Partial<Queued>) =>
          update(id, (e) => (e && e.rev === entry.rev ? { ...e, ...with_ } : undefined)).catch(() => {})
        return locked(sendingLock + id, async () => {
          tell('changed')
          try {
            outcomes.set(id, await post(user, entry.space, entry.input))
            // Not marked, it is sent again and answered as already there.
            await mark({ sent: true })
          } catch (error) {
            if (!(error instanceof ApiError)) throw error
            outcomes.set(id, error)
            if (error.status === 500) {
              failures.set(failureKey(entry), (failures.get(failureKey(entry)) ?? 0) + 1)
              return stuck(entry)
            }
            if (!refusal(error)) return false
            await mark({ refused: error.code })
          }
          return true
        })
      }
      if (!(await (id === own ? send() : unlessHeld(lockOf(id), true, send)))) break
    }
    if (outcomes.size) {
      tell('changed')
      tell('sent')
    }
    return outcomes
  })
}

/** The entry as the form knows it in the queue: it moves with each correction that is written. */
export type Correcting = { id: string; rev: number }

/** Writes the entry: false when it corrects one that has been sent or changed since it was opened. */
async function keep(entry: Queued, correcting?: Correcting) {
  if (!correcting) {
    await put('queue', entry)
    return true
  }
  // After the send that may be running.
  return locked('talent-queue', async () => {
    const old = await one(correcting.id)
    if (!old || old.sent || old.rev !== correcting.rev) return false
    if (correcting.id === entry.id) {
      entry.rev = old.rev + 1
      await update(entry.id, () => entry)
    } else {
      // A new id, as the deleted one cannot come back. Written first: never neither.
      await put('queue', entry)
      await unsent(correcting.id)
    }
    Object.assign(correcting, { id: entry.id, rev: entry.rev })
    return true
  })
}

/**
 * Keeps the entry, then tries to send it. Answers what the server saved, or undefined when it waits.
 * `correcting` is the entry that this one replaces, and is brought up to date for the next press. The
 * caller holds `input.id`.
 */
export async function enter(user: string, space: string, input: Input, correcting?: Correcting): Promise<Operation | undefined> {
  // Nothing can be kept, or the first version has left: sent as it is, and the answer is said.
  if (!(await keep({ id: input.id, user, space, input, rev: 1 }, correcting).catch(() => false))) return post(user, space, input)
  tell('changed')
  const outcome = (await flush(user, input.id)).get(input.id)
  if (!(outcome instanceof ApiError)) return outcome
  if (refusal(outcome)) {
    // A new one is still in the form; a corrected one stays with its new reason, unless the first
    // version turns out to be saved.
    if (!correcting || outcome.code === 'id_reused') await discard(input.id)
    throw outcome
  }
  // The session ended: kept for after the sign-in, and the form says to sign in.
  if (outcome.code === 'unauthenticated') throw outcome
  return undefined
}

/** Sign-out and ended session: what the server already has does not stay on the device. */
export async function forgetSent() {
  await confirmSent((await queued()).filter((e) => e.sent).map((e) => e.id))
}

export const sentBefore = async (user: string, space: string) =>
  (await queued()).filter((e) => e.user === user && e.space === space && e.sent).map((e) => e.id)

/** A copy has arrived that was asked for after these were sent: it holds them. */
export async function confirmSent(ids: string[]) {
  for (const id of ids) await update(id, (e) => (e?.sent ? null : undefined))
  if (ids.length) tell('changed')
}

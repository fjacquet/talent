import Dexie, { type EntityTable } from 'dexie'

export interface Memory {
  key: 'trial'
  firstLaunch: string
  sent: number
  received?: number
  lastContact?: string
  passkeyId?: string
  passkeyCreated?: string
  passkeyUsed?: string
}

export type Contact =
  | { kind: 'ok'; cookieSince: string | null }
  | { kind: 'offline' | 'inactive' }
  | { kind: 'error'; code: string }

export const db = new Dexie('talent-essai') as Dexie & {
  queue: EntityTable<{ id: string; text: string }, 'id'>
  memory: EntityTable<Memory, 'key'>
}
db.version(1).stores({ queue: 'id', memory: 'key' })

export const loadMemory = () =>
  db.transaction('rw', db.memory, async () => {
    const known = await db.memory.get('trial')
    if (known) return known
    const fresh: Memory = { key: 'trial', firstLaunch: new Date().toISOString(), sent: 0 }
    await db.memory.add(fresh)
    return fresh
  })

async function call(path: string, body?: unknown): Promise<Contact> {
  let response: Response
  let answer: { cookieSince?: string | null; received?: number; code?: string }
  try {
    response = await fetch(`/essai/api/${path}`, {
      method: body ? 'POST' : 'GET',
      body: body ? JSON.stringify(body) : undefined,
      // A request that hangs would hold the lock, and with it every later send.
      signal: AbortSignal.timeout(10_000),
    })
  } catch {
    return { kind: 'offline' }
  }
  if (response.status === 404) return { kind: 'inactive' }
  // An error page from a proxy is not JSON: the server answered, badly.
  answer = await response.json().catch(() => ({}))
  if (!response.ok || typeof answer.received !== 'number') return { kind: 'error', code: answer.code ?? '' }
  await db.memory.update('trial', { received: answer.received, lastContact: new Date().toISOString() })
  return { kind: 'ok', cookieSince: answer.cookieSince ?? null }
}

/**
 * Asks for the state, then sends what waits. The state comes first: it carries the cookie date as the
 * phone kept it. The lock keeps two tabs, or two events, from sending at the same time.
 */
export const sync = async (): Promise<Contact> =>
  await navigator.locks.request('talent-essai', async () => {
    const state = await call('etat')
    if (state.kind !== 'ok') return state
    for (const item of await db.queue.toArray()) {
      const result = await call('ajouts', item)
      if (result.kind !== 'ok') return result
      await db.transaction('rw', db.queue, db.memory, async () => {
        await db.queue.delete(item.id)
        await db.memory.where({ key: 'trial' }).modify((memory) => {
          memory.sent++
        })
      })
    }
    return state
  })

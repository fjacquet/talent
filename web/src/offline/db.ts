// IndexedDB, two stores: the copies of the books and the entries that wait to be sent.
type Store = 'copy' | 'queue'

let opened: Promise<IDBDatabase> | undefined

/** The app on the home screen or in its own window: the only place where the device keeps anything. */
export const installed = () =>
  (typeof matchMedia === 'function' && matchMedia('(display-mode: standalone)').matches) ||
  (navigator as Navigator & { standalone?: boolean }).standalone === true

function database(): Promise<IDBDatabase> {
  opened ??= new Promise<IDBDatabase>((resolve, reject) => {
    // A refused storage: no `indexedDB`, or it says no. A private window gives one, discarded when it closes.
    const request = indexedDB.open('talent', 1)
    request.onupgradeneeded = () => {
      request.result.createObjectStore('copy', { keyPath: 'key' })
      request.result.createObjectStore('queue', { keyPath: 'id' })
    }
    request.onsuccess = () => {
      const db = request.result
      // A connection that the system drops, or that another version waits for, is opened again.
      db.onclose = () => (opened = undefined)
      db.onversionchange = () => {
        db.close()
        opened = undefined
      }
      resolve(db)
    }
    request.onerror = () => reject(request.error)
  }).catch((error) => {
    opened = undefined
    throw error
  })
  return opened
}

/**
 * One transaction, committed when the promise resolves. In a browser tab it fails like a refused storage,
 * unless `inTabToo`: for erasing, as a tab may share the storage of the installed app.
 */
export async function transaction<T>(
  store: Store,
  mode: IDBTransactionMode,
  work: (s: IDBObjectStore) => IDBRequest<T> | void,
  inTabToo = false,
): Promise<T> {
  if (!inTabToo && !installed()) throw new DOMException('nothing is kept in a browser tab', 'NotAllowedError')
  let db = await database()
  try {
    db.transaction(store).abort()
  } catch {
    // Dropped without a word, as after a resume on iOS.
    opened = undefined
    db = await database()
  }
  return new Promise<T>((resolve, reject) => {
    // On the disk before anything is sent: an entry must outlive the phone being closed.
    const tx = db.transaction(store, mode, { durability: 'strict' })
    const request = work(tx.objectStore(store))
    tx.oncomplete = () => resolve(request?.result as T)
    tx.onerror = tx.onabort = () => reject(tx.error)
  })
}

/** Reads one record and writes what comes of it in the same transaction: null erases, undefined leaves. */
export const change = <T extends object>(store: Store, key: string, next: (current: T | undefined) => T | null | undefined) =>
  transaction<void>(store, 'readwrite', (s) => {
    const read = s.get(key)
    read.onsuccess = () => {
      const value = next(read.result as T | undefined)
      if (value === null) s.delete(key)
      else if (value) s.put(value)
    }
  })

export const all = <T>(store: Store) => transaction<T[]>(store, 'readonly', (s) => s.getAll())
export const put = (store: Store, value: object) => transaction(store, 'readwrite', (s) => s.put(value))
export const remove = (store: Store, key: string) => transaction(store, 'readwrite', (s) => s.delete(key))

export const canKeep = async () => installed() && database().then(() => true, () => false)

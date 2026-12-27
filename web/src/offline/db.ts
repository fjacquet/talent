// IndexedDB, two stores: the copies of the books and the entries that wait to be sent.
type Store = 'copy' | 'queue'

let opened: Promise<IDBDatabase> | undefined

function database(): Promise<IDBDatabase> {
  opened ??= new Promise<IDBDatabase>((resolve, reject) => {
    // Private browsing and refused storage: no `indexedDB`, or it says no.
    const request = indexedDB.open('talent', 1)
    request.onupgradeneeded = () => {
      request.result.createObjectStore('copy', { keyPath: 'key' })
      request.result.createObjectStore('queue', { keyPath: 'id' })
    }
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  }).catch((error) => {
    opened = undefined
    throw error
  })
  return opened
}

/** One transaction, committed when the promise resolves. */
export async function transaction<T>(store: Store, mode: IDBTransactionMode, work: (s: IDBObjectStore) => IDBRequest<T> | void): Promise<T> {
  const db = await database()
  return new Promise<T>((resolve, reject) => {
    // On the disk before anything is sent: an entry must outlive the phone being closed.
    const tx = db.transaction(store, mode, { durability: 'strict' })
    const request = work(tx.objectStore(store))
    tx.oncomplete = () => resolve(request?.result as T)
    tx.onerror = tx.onabort = () => reject(tx.error)
  })
}

export const all = <T>(store: Store) => transaction<T[]>(store, 'readonly', (s) => s.getAll())
export const put = (store: Store, value: object) => transaction(store, 'readwrite', (s) => s.put(value))
export const remove = (store: Store, key: string) => transaction(store, 'readwrite', (s) => s.delete(key))

export const canKeep = () => database().then(() => true, () => false)

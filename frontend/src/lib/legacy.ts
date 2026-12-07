// Browser data saved under the name the app had before Edzet.
const oldPrefix = 'fusedocs.'
const prefix = 'edzet.'

/**
 * Moves saved chats, model choices and layout to the current keys. A value
 * already saved under a current key wins, and the old one is then left alone.
 */
export function adoptLegacyStorage(storage: Storage) {
  const keys = Array.from({ length: storage.length }, (_, index) => storage.key(index))
  for (const key of keys) {
    if (!key?.startsWith(oldPrefix)) continue
    const next = prefix + key.slice(oldPrefix.length)
    const value = storage.getItem(key)
    if (value === null || storage.getItem(next) !== null) continue
    // Free the space first so long chat histories fit within the quota.
    storage.removeItem(key)
    try {
      storage.setItem(next, value)
    } catch {
      storage.setItem(key, value)
    }
  }
}

function request<T>(pending: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    pending.onsuccess = () => resolve(pending.result)
    pending.onerror = () => reject(pending.error)
  })
}

/** Copies imported fonts the current database does not hold yet. */
export async function adoptLegacyFonts(factory: IDBFactory, openCurrent: () => Promise<IDBDatabase>) {
  const opening = factory.open(oldPrefix + 'fonts')
  // An upgrade means there was no earlier database; do not create one.
  opening.onupgradeneeded = () => opening.transaction?.abort()
  const old = await request(opening).catch(() => null)
  if (!old) return
  try {
    if (!old.objectStoreNames.contains('fonts')) return
    const rows = await request<{ name: string }[]>(old.transaction('fonts', 'readonly').objectStore('fonts').getAll())
    if (!rows.length) return
    const current = await openCurrent()
    try {
      const store = () => current.transaction('fonts', 'readwrite').objectStore('fonts')
      // add fails for a name that is already saved, which keeps the newer font.
      await Promise.all(rows.map(row => request(store().add(row)).catch(() => {})))
    } finally {
      current.close()
    }
  } finally {
    old.close()
  }
}

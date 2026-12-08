// A fake of the @wailsio/runtime surface Edzet uses: Call.ByID dispatches to
// the in-browser mock backend, Events is a local bus. Nothing leaves the page.
import { handle } from './backend.js'

/* global __MOCK_IDS__ */
const ids = __MOCK_IDS__

export class CancellablePromise extends Promise {
  cancel() {}
}

export const Call = {
  ByID(id, ...args) {
    const name = ids[id] ?? `unknown.${id}`
    return new CancellablePromise((resolve, reject) => {
      Promise.resolve().then(() => handle(name, args)).then(value => {
        resolve(value === undefined ? null : structuredClone(value))
      }, error => {
        console.warn('[mock] call failed', name, error)
        reject(error)
      })
    })
  },
}

const listeners = new Map()
export const Events = {
  On(name, callback) {
    if (!listeners.has(name)) listeners.set(name, new Set())
    listeners.get(name).add(callback)
    return () => listeners.get(name)?.delete(callback)
  },
  Emit(name, data) {
    for (const callback of listeners.get(name) ?? []) callback({ name, data })
  },
}
window.__mockEmit = Events.Emit

export const Browser = { OpenURL() { return Promise.resolve() } }
export const Clipboard = { SetText() { return Promise.resolve(true) }, Text() { return Promise.resolve('') } }

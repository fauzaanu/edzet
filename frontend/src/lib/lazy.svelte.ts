/**
 * A component whose code loads on first use instead of with the app shell.
 * The chunk is requested once and kept, so opening the surface again is
 * immediate. A failed load can be tried again.
 */
export interface Lazy<T> {
  /** The loaded component, or undefined until its chunk arrives. */
  readonly component: T | undefined
  load(): Promise<T>
}

export function lazy<T>(source: () => Promise<{ default: T }>): Lazy<T> {
  let component = $state.raw<T>()
  let pending: Promise<T> | undefined
  return {
    get component() { return component },
    load() {
      pending ??= source().then(module => (component = module.default), cause => {
        pending = undefined
        throw cause
      })
      return pending
    },
  }
}

/** Loads surfaces once the shell is idle, so a first open has nothing to wait for. */
export function warm(surfaces: Lazy<unknown>[], delay = 1200): () => void {
  const timer = setTimeout(() => {
    for (const surface of surfaces) void surface.load().catch(() => undefined)
  }, delay)
  return () => clearTimeout(timer)
}

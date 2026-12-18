import { escapeHTML, utf8Length } from './safety'

type TemmlEngine = {
  renderToString(
    tex: string,
    opts: { displayMode: boolean; trust: boolean; maxExpand: number; throwOnError: boolean },
  ): string
}

let engine: TemmlEngine | null = null
let loading: Promise<TemmlEngine> | null = null
let readyVersion = 0
const listeners = new Set<() => void>()
const cache = new Map<string, string>()

/** Whether the lazy Temml math engine chunk has finished loading. */
export function isMathEngineLoaded(): boolean {
  return engine !== null
}

/** Monotonic version incremented when the lazy Temml engine finishes loading. */
export function mathEngineVersion(): number {
  return readyVersion
}

/** Subscribes to be notified once Temml finishes loading. */
export function onMathEngineReady(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** Lazily loads the Temml chunk once and notifies subscribers when ready. */
export async function ensureMathEngine(): Promise<void> {
  if (engine) return
  if (!loading) {
    loading = import('temml').then(
      (mod) => {
        const resolved = ((mod as { default?: TemmlEngine }).default ?? mod) as TemmlEngine
        engine = resolved
        readyVersion++
        for (const listener of listeners) listener()
        return resolved
      },
      (err) => {
        loading = null
        throw err
      },
    )
  }
  await loading
}

/**
 * Converts TeX to MathML with Temml (trust off, bounded macro expansion).
 * Throws on bad input once Temml is loaded. If Temml has not finished loading
 * yet, triggers ensureMathEngine() and returns a lightweight TeX fallback so
 * documents without math never pay the Temml bundle cost.
 */
export function renderMath(tex: string, display: boolean): string {
  if (utf8Length(tex) > 4000) throw new Error('formula is too long')
  const key = `${display}\u0000${tex}`
  const hit = cache.get(key)
  if (hit !== undefined) return hit
  if (!engine) {
    void ensureMathEngine().catch(() => undefined)
    return `<code class="ez-math-pending">${escapeHTML(tex)}</code>`
  }
  const out = engine.renderToString(tex, { displayMode: display, trust: false, maxExpand: 300, throwOnError: true })
  if (cache.size > 512) cache.clear()
  cache.set(key, out)
  return out
}

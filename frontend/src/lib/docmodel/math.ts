import temml from 'temml'
import { utf8Length } from './safety'

const cache = new Map<string, string>()

/** Converts TeX to MathML with Temml (trust off, bounded macro expansion). Throws on bad input. */
export function renderMath(tex: string, display: boolean): string {
  if (utf8Length(tex) > 4000) throw new Error('formula is too long')
  const key = `${display}\u0000${tex}`
  const hit = cache.get(key)
  if (hit !== undefined) return hit
  const out = temml.renderToString(tex, { displayMode: display, trust: false, maxExpand: 300, throwOnError: true })
  if (cache.size > 512) cache.clear()
  cache.set(key, out)
  return out
}

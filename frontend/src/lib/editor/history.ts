import type { DocumentDirection } from '../api/workspace'

export type LayoutValue = Record<string, unknown> | null | undefined

export interface DocUndoState {
  title: string
  body: string
  layout: Record<string, unknown> | null
  direction: DocumentDirection
  activeBlock?: number | null
  caretStart?: number | null
  caretEnd?: number | null
}

/** Optional local edit range hint in `before.body` -> `after.body` to skip full-document diff scans. */
export interface BodyEditHint {
  start: number
  oldEnd: number
  newEnd: number
}

export interface DocEditMeta {
  /** Coalescing key for continuous typing/deleting; omit or empty for discrete edits. */
  key?: string
  /** Force a new undo boundary even inside the coalescing window. */
  boundary?: boolean
  /** Block offset active before the edit (for caret restoration on undo). */
  activeBlock?: number | null
  /** Document caret start offset before the edit. */
  beforeCaretStart?: number | null
  /** Document caret end offset before the edit. */
  beforeCaretEnd?: number | null
  /** Document caret start offset after the edit. */
  caretStart?: number | null
  /** Document caret end offset after the edit. */
  caretEnd?: number | null
  /** Skip recording into undo history (used internally by undo/redo itself). */
  recordHistory?: boolean
  /** Optional known edit span in body so DocHistory avoids scanning the full document. */
  bodyEdit?: BodyEditHint
}

/** Deep equality of two stored layouts, without building strings. */
export function sameLayout(a: unknown, b: unknown): boolean {
  if (a === b || (a == null && b == null)) return true
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object') return false
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false
    return a.every((item, index) => sameLayout(item, b[index]))
  }
  const keys = Object.keys(a)
  return keys.length === Object.keys(b).length &&
    keys.every(key => key in b && sameLayout((a as Record<string, unknown>)[key], (b as Record<string, unknown>)[key]))
}

/** Whether two document snapshots have identical persisted content (ignoring caret). */
export function sameDocContent(a: DocUndoState, b: DocUndoState): boolean {
  return a.title === b.title
    && a.body === b.body
    && a.direction === b.direction
    && sameLayout(a.layout ?? null, b.layout ?? null)
}

function cloneLayout(layout: LayoutValue): Record<string, unknown> | null {
  if (!layout || typeof layout !== 'object') return null
  return structuredClone(layout)
}

interface TextDelta {
  start: number
  beforeSlice: string
  afterSlice: string
}

function diffStrings(before: string, after: string, hint?: BodyEditHint): TextDelta | null {
  if (before === after) return null
  if (hint && hint.start >= 0 && hint.oldEnd >= hint.start && hint.oldEnd <= before.length
      && hint.newEnd >= hint.start && hint.newEnd <= after.length
      && before.length - (hint.oldEnd - hint.start) + (hint.newEnd - hint.start) === after.length) {
    // Refine within the hinted slice to exact minimal change.
    const bSlice = before.slice(hint.start, hint.oldEnd)
    const aSlice = after.slice(hint.start, hint.newEnd)
    if (bSlice !== aSlice) {
      let p = 0
      const maxP = Math.min(bSlice.length, aSlice.length)
      while (p < maxP && bSlice.charCodeAt(p) === aSlice.charCodeAt(p)) p++
      let s = 0
      const maxS = Math.min(bSlice.length - p, aSlice.length - p)
      while (s < maxS && bSlice.charCodeAt(bSlice.length - 1 - s) === aSlice.charCodeAt(aSlice.length - 1 - s)) s++
      return {
        start: hint.start + p,
        beforeSlice: bSlice.slice(p, bSlice.length - s),
        afterSlice: aSlice.slice(p, aSlice.length - s),
      }
    }
  }
  let prefix = 0
  const maxPrefix = Math.min(before.length, after.length)
  while (prefix < maxPrefix && before.charCodeAt(prefix) === after.charCodeAt(prefix)) prefix++
  let suffix = 0
  const maxSuffix = Math.min(before.length - prefix, after.length - prefix)
  while (suffix < maxSuffix && before.charCodeAt(before.length - 1 - suffix) === after.charCodeAt(after.length - 1 - suffix)) suffix++
  return {
    start: prefix,
    beforeSlice: before.slice(prefix, before.length - suffix),
    afterSlice: after.slice(prefix, after.length - suffix),
  }
}

function boundaryFromDelta(before: string, delta: TextDelta | null): { splitBefore: boolean; splitAfter: boolean } {
  if (!delta) return { splitBefore: false, splitAfter: false }
  const { start, beforeSlice: removed, afterSlice: inserted } = delta

  // Inserting or deleting a newline always creates a clean boundary.
  if (inserted.includes('\n') || removed.includes('\n')) {
    return { splitBefore: true, splitAfter: true }
  }

  // Starting a new word right after horizontal whitespace starts a fresh entry.
  if (inserted.length > 0 && removed.length === 0 && start > 0) {
    const prev = before.charCodeAt(start - 1)
    if ((prev === 0x20 || prev === 0x09) && !/\s/.test(inserted[0]!)) {
      return { splitBefore: true, splitAfter: false }
    }
  }

  return { splitBefore: false, splitAfter: false }
}

/**
 * Inspects a single incremental text edit to decide whether it crosses a
 * newline or word-start boundary (so continuous typing breaks cleanly into
 * word/line-sized undo steps).
 */
export function detectTypingBoundary(before: string, after: string): { splitBefore: boolean; splitAfter: boolean } {
  return boundaryFromDelta(before, diffStrings(before, after))
}

interface HistoryEntry {
  title: string
  direction: DocumentDirection
  layout: Record<string, unknown> | null
  activeBlock: number | null
  caretStart: number | null
  caretEnd: number | null
  bodyDelta: TextDelta | null
  bytes: number
}

const DEFAULT_MAX_BYTES = 20 * 1024 * 1024 // 20 MiB

function estimateEntryBytes(title: string, delta: TextDelta | null): number {
  let chars = title.length
  if (delta) chars += delta.beforeSlice.length + delta.afterSlice.length
  return 128 + chars * 2
}

/**
 * Unified document-level undo/redo stack for Docs.
 * Stores compact body deltas plus structurally shared layout snapshots and
 * caret/block positions, bounded by both step count and an approximate byte
 * budget, coalescing rapid typing within a window while splitting on discrete
 * edits, newlines, and word starts.
 */
export class DocHistory {
  private past: HistoryEntry[] = []
  private future: HistoryEntry[] = []
  private pastBytes = 0
  private futureBytes = 0
  private layoutPool: Record<string, unknown>[] = []
  private lastKey = ''
  private lastAt = 0
  private lastSplitAfter = false
  private readonly limit: number
  private readonly mergeWindowMs: number
  private readonly now: () => number
  private readonly maxBytes: number

  constructor(limit = 100, mergeWindowMs = 800, now: () => number = () => Date.now(), maxBytes = DEFAULT_MAX_BYTES) {
    this.limit = limit
    this.mergeWindowMs = mergeWindowMs
    this.now = now
    this.maxBytes = maxBytes
  }

  /** Interns an immutable clone of `layout` so unchanged layouts are shared by reference. */
  private internLayout(layout: LayoutValue): Record<string, unknown> | null {
    if (!layout || typeof layout !== 'object') return null
    for (let i = this.layoutPool.length - 1; i >= 0; i--) {
      const existing = this.layoutPool[i]!
      if (existing === layout || sameLayout(existing, layout)) return existing
    }
    const cloned = structuredClone(layout)
    this.layoutPool.push(cloned)
    if (this.layoutPool.length > 8) this.layoutPool.shift()
    return cloned
  }

  private trimPast() {
    while (this.past.length > this.limit || (this.past.length > 1 && this.pastBytes + this.futureBytes > this.maxBytes)) {
      const dropped = this.past.shift()
      if (dropped) this.pastBytes -= dropped.bytes
    }
  }

  private trimFuture() {
    while (this.future.length > this.limit || (this.future.length > 1 && this.pastBytes + this.futureBytes > this.maxBytes)) {
      const dropped = this.future.shift()
      if (dropped) this.futureBytes -= dropped.bytes
    }
  }

  /** Records the state before an edit. Returns true if the edit changed content. */
  record(before: DocUndoState, after: DocUndoState, opts?: { key?: string; boundary?: boolean; bodyEdit?: BodyEditHint }): boolean {
    const bodyDelta = diffStrings(before.body, after.body, opts?.bodyEdit)
    const layoutSame = before.layout === after.layout || sameLayout(before.layout ?? null, after.layout ?? null)
    if (!bodyDelta && before.title === after.title && before.direction === after.direction && layoutSame) {
      return false
    }
    const at = this.now()
    const key = opts?.key ?? ''

    let splitBefore = Boolean(opts?.boundary) || this.lastSplitAfter
    let splitAfter = false

    if (key !== '') {
      const detected = key.startsWith('title')
        ? detectTypingBoundary(before.title, after.title)
        : boundaryFromDelta(before.body, bodyDelta)
      if (detected.splitBefore) splitBefore = true
      if (detected.splitAfter) splitAfter = true
    }

    const canMerge = key !== ''
      && key === this.lastKey
      && at - this.lastAt < this.mergeWindowMs
      && !splitBefore
      && this.past.length > 0

    this.future = []
    this.futureBytes = 0
    this.lastKey = key
    this.lastAt = at
    this.lastSplitAfter = key !== '' ? splitAfter : false

    if (canMerge) {
      const top = this.past[this.past.length - 1]!
      if (bodyDelta) {
        if (!top.bodyDelta) {
          top.bodyDelta = bodyDelta
        } else {
          const s1 = top.bodyDelta.start
          const del1 = top.bodyDelta.beforeSlice
          const ins1 = top.bodyDelta.afterSlice
          const s2 = bodyDelta.start
          const del2 = bodyDelta.beforeSlice
          const ins2 = bodyDelta.afterSlice
          const lo = Math.min(s1, s2)
          const hi = Math.max(s1 + ins1.length, s2 + del2.length)
          top.bodyDelta = {
            start: lo,
            beforeSlice: before.body.slice(lo, s1) + del1 + before.body.slice(s1 + ins1.length, hi),
            afterSlice: before.body.slice(lo, s2) + ins2 + before.body.slice(s2 + del2.length, hi),
          }
        }
        const nextBytes = estimateEntryBytes(top.title, top.bodyDelta)
        this.pastBytes += nextBytes - top.bytes
        top.bytes = nextBytes
        this.trimPast()
      }
      return true
    }

    const bytes = estimateEntryBytes(before.title, bodyDelta)
    this.past.push({
      title: before.title,
      direction: before.direction,
      layout: this.internLayout(before.layout),
      activeBlock: before.activeBlock ?? null,
      caretStart: before.caretStart ?? null,
      caretEnd: before.caretEnd ?? null,
      bodyDelta,
      bytes,
    })
    this.pastBytes += bytes
    this.trimPast()
    return true
  }

  undo(current: DocUndoState): DocUndoState | undefined {
    const previous = this.past.pop()
    if (!previous) return undefined
    this.pastBytes -= previous.bytes
    const d = previous.bodyDelta
    const restoredBody = d
      ? current.body.slice(0, d.start) + d.beforeSlice + current.body.slice(d.start + d.afterSlice.length)
      : current.body
    const inverseDelta: TextDelta | null = d
      ? { start: d.start, beforeSlice: d.afterSlice, afterSlice: d.beforeSlice }
      : null
    const futureBytes = estimateEntryBytes(current.title, inverseDelta)
    this.future.push({
      title: current.title,
      direction: current.direction,
      layout: this.internLayout(current.layout),
      activeBlock: current.activeBlock ?? null,
      caretStart: current.caretStart ?? null,
      caretEnd: current.caretEnd ?? null,
      bodyDelta: inverseDelta,
      bytes: futureBytes,
    })
    this.futureBytes += futureBytes
    this.trimFuture()
    this.lastKey = ''
    this.lastSplitAfter = false
    return {
      title: previous.title,
      body: restoredBody,
      layout: cloneLayout(previous.layout),
      direction: previous.direction,
      activeBlock: previous.activeBlock,
      caretStart: previous.caretStart,
      caretEnd: previous.caretEnd,
    }
  }

  redo(current: DocUndoState): DocUndoState | undefined {
    const next = this.future.pop()
    if (!next) return undefined
    this.futureBytes -= next.bytes
    const d = next.bodyDelta
    const restoredBody = d
      ? current.body.slice(0, d.start) + d.beforeSlice + current.body.slice(d.start + d.afterSlice.length)
      : current.body
    const inverseDelta: TextDelta | null = d
      ? { start: d.start, beforeSlice: d.afterSlice, afterSlice: d.beforeSlice }
      : null
    const pastBytes = estimateEntryBytes(current.title, inverseDelta)
    this.past.push({
      title: current.title,
      direction: current.direction,
      layout: this.internLayout(current.layout),
      activeBlock: current.activeBlock ?? null,
      caretStart: current.caretStart ?? null,
      caretEnd: current.caretEnd ?? null,
      bodyDelta: inverseDelta,
      bytes: pastBytes,
    })
    this.pastBytes += pastBytes
    this.trimPast()
    this.lastKey = ''
    this.lastSplitAfter = false
    return {
      title: next.title,
      body: restoredBody,
      layout: cloneLayout(next.layout),
      direction: next.direction,
      activeBlock: next.activeBlock,
      caretStart: next.caretStart,
      caretEnd: next.caretEnd,
    }
  }

  get canUndo(): boolean { return this.past.length > 0 }
  get canRedo(): boolean { return this.future.length > 0 }
  get undoCount(): number { return this.past.length }
  get redoCount(): number { return this.future.length }
  get approximateBytes(): number { return this.pastBytes + this.futureBytes }

  clear(): void {
    this.past = []
    this.future = []
    this.pastBytes = 0
    this.futureBytes = 0
    this.layoutPool = []
    this.lastKey = ''
    this.lastAt = 0
    this.lastSplitAfter = false
  }
}

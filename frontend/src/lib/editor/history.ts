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

function cloneState(state: DocUndoState): DocUndoState {
  return {
    title: state.title,
    body: state.body,
    layout: cloneLayout(state.layout),
    direction: state.direction,
    activeBlock: state.activeBlock ?? null,
    caretStart: state.caretStart ?? null,
    caretEnd: state.caretEnd ?? null,
  }
}

/**
 * Inspects a single incremental text edit to decide whether it crosses a
 * newline or word-start boundary (so continuous typing breaks cleanly into
 * word/line-sized undo steps).
 */
export function detectTypingBoundary(before: string, after: string): { splitBefore: boolean; splitAfter: boolean } {
  if (before === after) return { splitBefore: false, splitAfter: false }
  let prefix = 0
  const maxPrefix = Math.min(before.length, after.length)
  while (prefix < maxPrefix && before[prefix] === after[prefix]) prefix++
  let suffix = 0
  const maxSuffix = Math.min(before.length - prefix, after.length - prefix)
  while (suffix < maxSuffix && before[before.length - 1 - suffix] === after[after.length - 1 - suffix]) suffix++

  const removed = before.slice(prefix, before.length - suffix)
  const inserted = after.slice(prefix, after.length - suffix)

  // Inserting or deleting a newline always creates a clean boundary.
  if (inserted.includes('\n') || removed.includes('\n')) {
    return { splitBefore: true, splitAfter: true }
  }

  // Starting a new word right after horizontal whitespace starts a fresh entry.
  if (inserted.length > 0 && removed.length === 0 && prefix > 0) {
    const prevChar = before[prefix - 1]
    const firstInserted = inserted[0]
    if (/[ \t]/.test(prevChar) && !/\s/.test(firstInserted)) {
      return { splitBefore: true, splitAfter: false }
    }
  }

  return { splitBefore: false, splitAfter: false }
}

/**
 * Unified document-level undo/redo stack for Docs.
 * Stores whole document state (title, body, layout, direction) plus caret/block
 * position, coalescing rapid typing within a window while splitting on discrete
 * edits, newlines, and word starts.
 */
export class DocHistory {
  private past: DocUndoState[] = []
  private future: DocUndoState[] = []
  private lastKey = ''
  private lastAt = 0
  private lastSplitAfter = false
  private readonly limit: number
  private readonly mergeWindowMs: number
  private readonly now: () => number

  constructor(limit = 100, mergeWindowMs = 800, now: () => number = () => Date.now()) {
    this.limit = limit
    this.mergeWindowMs = mergeWindowMs
    this.now = now
  }

  /** Records the state before an edit. Returns true if the edit changed content. */
  record(before: DocUndoState, after: DocUndoState, opts?: { key?: string; boundary?: boolean }): boolean {
    if (sameDocContent(before, after)) return false
    const at = this.now()
    const key = opts?.key ?? ''

    let splitBefore = Boolean(opts?.boundary) || this.lastSplitAfter
    let splitAfter = false

    if (key !== '') {
      const targetBefore = key.startsWith('title') ? before.title : before.body
      const targetAfter = key.startsWith('title') ? after.title : after.body
      const detected = detectTypingBoundary(targetBefore, targetAfter)
      if (detected.splitBefore) splitBefore = true
      if (detected.splitAfter) splitAfter = true
    }

    const canMerge = key !== ''
      && key === this.lastKey
      && at - this.lastAt < this.mergeWindowMs
      && !splitBefore
      && this.past.length > 0

    this.future = []
    this.lastKey = key
    this.lastAt = at
    this.lastSplitAfter = key !== '' ? splitAfter : false

    if (!canMerge) {
      this.past.push(cloneState(before))
      if (this.past.length > this.limit) this.past.shift()
    }
    return true
  }

  undo(current: DocUndoState): DocUndoState | undefined {
    const previous = this.past.pop()
    if (!previous) return undefined
    this.future.push(cloneState(current))
    if (this.future.length > this.limit) this.future.shift()
    this.lastKey = ''
    this.lastSplitAfter = false
    return cloneState(previous)
  }

  redo(current: DocUndoState): DocUndoState | undefined {
    const next = this.future.pop()
    if (!next) return undefined
    this.past.push(cloneState(current))
    if (this.past.length > this.limit) this.past.shift()
    this.lastKey = ''
    this.lastSplitAfter = false
    return cloneState(next)
  }

  get canUndo(): boolean { return this.past.length > 0 }
  get canRedo(): boolean { return this.future.length > 0 }
  get undoCount(): number { return this.past.length }
  get redoCount(): number { return this.future.length }

  clear(): void {
    this.past = []
    this.future = []
    this.lastKey = ''
    this.lastAt = 0
    this.lastSplitAfter = false
  }
}

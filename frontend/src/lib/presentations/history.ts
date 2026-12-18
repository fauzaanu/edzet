/**
 * A bounded undo/redo stack of whole snapshots. Edits typed in quick
 * succession under the same key merge into one step.
 */
export class History<T> {
  private past: T[] = []
  private future: T[] = []
  private lastKey = ''
  private lastAt = 0

  constructor(private limit = 100, private mergeWindowMs = 800, private now: () => number = () => Date.now()) {}

  /** Reports whether recording under `key` right now would merge into the previous undo step. */
  willMerge(key = ''): boolean {
    return key !== '' && key === this.lastKey && this.now() - this.lastAt < this.mergeWindowMs && this.past.length > 0
  }

  /** Records the state before an edit. */
  record(before: T, key = '') {
    const at = this.now()
    const merge = key !== '' && key === this.lastKey && at - this.lastAt < this.mergeWindowMs && this.past.length > 0
    this.lastKey = key
    this.lastAt = at
    this.future = []
    if (merge) return
    this.past.push(before)
    if (this.past.length > this.limit) this.past.shift()
  }

  undo(current: T): T | undefined {
    const previous = this.past.pop()
    if (previous === undefined) return
    this.future.push(current)
    this.lastKey = ''
    return previous
  }

  redo(current: T): T | undefined {
    const next = this.future.pop()
    if (next === undefined) return
    this.past.push(current)
    this.lastKey = ''
    return next
  }

  get canUndo() { return this.past.length > 0 }
  get canRedo() { return this.future.length > 0 }

  clear() {
    this.past = []
    this.future = []
    this.lastKey = ''
  }
}

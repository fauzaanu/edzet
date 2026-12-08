// Undo and redo for workbook patches.
import type { Patch } from './workbook'

export const HISTORY_LIMIT = 200

export class History {
  private done: Patch[] = []
  private undone: Patch[] = []

  constructor(private limit = HISTORY_LIMIT) {}

  push(patch: Patch | null) {
    if (!patch) return
    this.done.push(patch)
    if (this.done.length > this.limit) this.done.shift()
    this.undone = []
  }

  /** The patch to apply backwards, or null. */
  undo(): Patch | null {
    const patch = this.done.pop() ?? null
    if (patch) this.undone.push(patch)
    return patch
  }

  /** The patch to apply forwards again, or null. */
  redo(): Patch | null {
    const patch = this.undone.pop() ?? null
    if (patch) this.done.push(patch)
    return patch
  }

  get canUndo() { return this.done.length > 0 }
  get canRedo() { return this.undone.length > 0 }

  clear() {
    this.done = []
    this.undone = []
  }
}

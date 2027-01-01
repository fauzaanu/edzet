/**
 * Transaction-based Undo/Redo history for Edzet Canvas (max 100 transactions).
 * Stores compact structural deltas per gesture so large 1,000+ object boards
 * stay memory-efficient while guaranteeing exact restoration of objects,
 * z-order, metadata, and connector bindings.
 * Zero Svelte or DOM dependencies.
 */

import type { CanvasMeta, CanvasObject, CanvasScene } from './types'

const DEFAULT_MAX_TRANSACTIONS = 100

export interface CanvasTransaction {
  label: string
  timestamp: number
  beforeVersion: number
  afterVersion: number
  beforeOrder: string[]
  afterOrder: string[]
  /** Deep-cloned objects from `before` that were removed or modified. */
  beforeObjects: Map<string, CanvasObject>
  /** Deep-cloned objects from `after` that were added or modified. */
  afterObjects: Map<string, CanvasObject>
  beforeMeta?: CanvasMeta
  afterMeta?: CanvasMeta
  beforeExtra?: Record<string, unknown>
  afterExtra?: Record<string, unknown>
  metaChanged: boolean
  extraChanged: boolean
}

function deepClone<T>(value: T): T {
  if (typeof structuredClone === 'function') {
    return structuredClone(value)
  }
  return JSON.parse(JSON.stringify(value)) as T
}

function deepEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (a == null || b == null) return a === b
  if (typeof a !== typeof b) return false
  if (typeof a !== 'object') return false

  if (Array.isArray(a)) {
    if (!Array.isArray(b) || a.length !== b.length) return false
    for (let i = 0; i < a.length; i++) {
      if (!deepEqual(a[i], b[i])) return false
    }
    return true
  }
  if (Array.isArray(b)) return false

  const recA = a as Record<string, unknown>
  const recB = b as Record<string, unknown>
  const keysA = Object.keys(recA)
  const keysB = Object.keys(recB)
  if (keysA.length !== keysB.length) return false
  for (let i = 0; i < keysA.length; i++) {
    const k = keysA[i]
    if (!Object.prototype.hasOwnProperty.call(recB, k)) return false
    if (!deepEqual(recA[k], recB[k])) return false
  }
  return true
}

function sameOrder(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false
  }
  return true
}

function buildTransaction(
  before: CanvasScene,
  after: CanvasScene,
  label: string,
): CanvasTransaction | null {
  const beforeMap = new Map<string, CanvasObject>()
  const beforeOrder: string[] = new Array(before.objects.length)
  for (let i = 0; i < before.objects.length; i++) {
    const obj = before.objects[i]
    beforeMap.set(obj.id, obj)
    beforeOrder[i] = obj.id
  }

  const afterMap = new Map<string, CanvasObject>()
  const afterOrder: string[] = new Array(after.objects.length)
  for (let i = 0; i < after.objects.length; i++) {
    const obj = after.objects[i]
    afterMap.set(obj.id, obj)
    afterOrder[i] = obj.id
  }

  const beforeObjects = new Map<string, CanvasObject>()
  const afterObjects = new Map<string, CanvasObject>()

  for (const [id, bObj] of beforeMap) {
    const aObj = afterMap.get(id)
    if (!aObj) {
      beforeObjects.set(id, deepClone(bObj))
    } else if (bObj !== aObj && !deepEqual(bObj, aObj)) {
      beforeObjects.set(id, deepClone(bObj))
      afterObjects.set(id, deepClone(aObj))
    }
  }

  for (const [id, aObj] of afterMap) {
    if (!beforeMap.has(id)) {
      afterObjects.set(id, deepClone(aObj))
    }
  }

  const orderChanged = !sameOrder(beforeOrder, afterOrder)
  const metaChanged = !deepEqual(before.meta, after.meta)
  const extraChanged = !deepEqual(before.extra, after.extra)
  const versionChanged = before.version !== after.version

  if (
    beforeObjects.size === 0 &&
    afterObjects.size === 0 &&
    !orderChanged &&
    !metaChanged &&
    !extraChanged &&
    !versionChanged
  ) {
    return null
  }

  return {
    label,
    timestamp: Date.now(),
    beforeVersion: before.version,
    afterVersion: after.version,
    beforeOrder,
    afterOrder,
    beforeObjects,
    afterObjects,
    beforeMeta: metaChanged ? deepClone(before.meta) : undefined,
    afterMeta: metaChanged ? deepClone(after.meta) : undefined,
    beforeExtra: extraChanged && before.extra ? deepClone(before.extra) : undefined,
    afterExtra: extraChanged && after.extra ? deepClone(after.extra) : undefined,
    metaChanged,
    extraChanged,
  }
}

function applyDirection(
  current: CanvasScene,
  order: readonly string[],
  overrides: ReadonlyMap<string, CanvasObject>,
  version: number,
  metaChanged: boolean,
  nextMeta: CanvasMeta | undefined,
  extraChanged: boolean,
  nextExtra: Record<string, unknown> | undefined,
): CanvasScene {
  const currentMap = new Map<string, CanvasObject>()
  for (let i = 0; i < current.objects.length; i++) {
    currentMap.set(current.objects[i].id, current.objects[i])
  }

  const objects: CanvasObject[] = []
  for (let i = 0; i < order.length; i++) {
    const id = order[i]
    const override = overrides.get(id)
    if (override) {
      objects.push(deepClone(override))
    } else {
      const existing = currentMap.get(id)
      if (existing) objects.push(existing)
    }
  }

  const meta = metaChanged && nextMeta ? deepClone(nextMeta) : current.meta
  const extra = extraChanged
    ? nextExtra
      ? deepClone(nextExtra)
      : undefined
    : current.extra

  return {
    version,
    objects,
    meta,
    ...(extra ? { extra } : {}),
  }
}

// Scenes are immutable. Keep references to the bounded deltas, including redo
// entries and any oldest entry that a provisional push might evict.
export interface HistoryMark {
  readonly scene: CanvasScene
  readonly undo: readonly CanvasTransaction[]
  readonly redo: readonly CanvasTransaction[]
}

export class CanvasHistory {
  private readonly maxDepth: number
  private undoStack: CanvasTransaction[] = []
  private redoStack: CanvasTransaction[] = []

  constructor(maxDepth = DEFAULT_MAX_TRANSACTIONS) {
    this.maxDepth = Math.max(1, maxDepth)
  }

  mark(scene: CanvasScene): HistoryMark {
    return { scene, undo: this.undoStack.slice(), redo: this.redoStack.slice() }
  }

  bailToMark(mark: HistoryMark): CanvasScene {
    this.undoStack = mark.undo.slice()
    this.redoStack = mark.redo.slice()
    return mark.scene
  }

  squashToMark(mark: HistoryMark, current: CanvasScene, label: string): boolean {
    return this.push(this.bailToMark(mark), current, label)
  }

  get canUndo(): boolean {
    return this.undoStack.length > 0
  }

  get canRedo(): boolean {
    return this.redoStack.length > 0
  }

  get undoCount(): number {
    return this.undoStack.length
  }

  get redoCount(): number {
    return this.redoStack.length
  }

  get undoLabel(): string | null {
    return this.undoStack.length > 0 ? this.undoStack[this.undoStack.length - 1].label : null
  }

  get redoLabel(): string | null {
    return this.redoStack.length > 0 ? this.redoStack[this.redoStack.length - 1].label : null
  }

  /**
   * Record one atomic user gesture as a single undoable transaction.
   * No-op transitions (where `before` and `after` are structurally identical)
   * are ignored.
   */
  push(before: CanvasScene, after: CanvasScene, label: string): boolean {
    const tx = buildTransaction(before, after, label)
    if (!tx) return false
    this.undoStack.push(tx)
    if (this.undoStack.length > this.maxDepth) {
      this.undoStack.splice(0, this.undoStack.length - this.maxDepth)
    }
    this.redoStack.length = 0
    return true
  }

  /**
   * Undo the most recent transaction against `current`, returning the restored
   * `CanvasScene` or `null` if the undo stack is empty.
   */
  undo(current: CanvasScene): CanvasScene | null {
    const tx = this.undoStack.pop()
    if (!tx) return null
    this.redoStack.push(tx)
    return applyDirection(
      current,
      tx.beforeOrder,
      tx.beforeObjects,
      tx.beforeVersion,
      tx.metaChanged,
      tx.beforeMeta,
      tx.extraChanged,
      tx.beforeExtra,
    )
  }

  /**
   * Redo the most recently undone transaction against `current`, returning the
   * re-applied `CanvasScene` or `null` if the redo stack is empty.
   */
  redo(current: CanvasScene): CanvasScene | null {
    const tx = this.redoStack.pop()
    if (!tx) return null
    this.undoStack.push(tx)
    return applyDirection(
      current,
      tx.afterOrder,
      tx.afterObjects,
      tx.afterVersion,
      tx.metaChanged,
      tx.afterMeta,
      tx.extraChanged,
      tx.afterExtra,
    )
  }

  /**
   * Clear all undo/redo state (e.g. on document switch or external reload).
   */
  clear(): void {
    this.undoStack.length = 0
    this.redoStack.length = 0
  }
}

/**
 * Reactive Canvas workspace status store, return-to-canvas navigation breadcrumb,
 * and local per-board camera LRU cache (`localStorage` key `edzet.canvas-cameras`, cap 40).
 */

import type { CameraState } from './types'

export type CanvasSaveState = 'idle' | 'dirty' | 'saving' | 'saved' | 'failed' | 'conflict'

export interface ReturnToCanvasState {
  canvasId: string
  canvasTitle: string
  camera: CameraState
  selection: string[]
  focusedId: string | null
  sourceDocId?: string
}

const CAMERA_STORAGE_KEY = 'edzet.canvas-cameras'
const MAX_CACHED_CAMERAS = 40

type StorageLike = Pick<Storage, 'getItem' | 'setItem'>

function defaultStorage(): StorageLike | undefined {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

function readCameraMap(storage: StorageLike | undefined): Record<string, CameraState> {
  try {
    const parsed: unknown = JSON.parse(storage?.getItem(CAMERA_STORAGE_KEY) ?? 'null')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
    const out: Record<string, CameraState> = {}
    for (const [key, val] of Object.entries(parsed as Record<string, unknown>)) {
      if (val && typeof val === 'object' && !Array.isArray(val)) {
        const rec = val as Record<string, unknown>
        if (
          typeof rec.x === 'number' &&
          Number.isFinite(rec.x) &&
          typeof rec.y === 'number' &&
          Number.isFinite(rec.y) &&
          typeof rec.zoom === 'number' &&
          Number.isFinite(rec.zoom) &&
          rec.zoom > 0
        ) {
          out[key] = { x: rec.x, y: rec.y, zoom: rec.zoom }
        }
      }
    }
    return out
  } catch {
    return {}
  }
}

function cameraKey(vaultPath: string, boardId: string): string {
  return `${vaultPath}::${boardId}`
}

/** Loads the locally cached camera for a board without mutating any `.edzet` file. */
export function loadCanvasCamera(
  vaultPath: string,
  boardId: string,
  storage: StorageLike | undefined = defaultStorage(),
): CameraState | null {
  if (!boardId) return null
  const map = readCameraMap(storage)
  return map[cameraKey(vaultPath, boardId)] ?? null
}

/** Persists a board's local camera in an LRU cache capped at 40 entries. */
export function saveCanvasCamera(
  vaultPath: string,
  boardId: string,
  camera: CameraState,
  storage: StorageLike | undefined = defaultStorage(),
): void {
  if (!boardId || !Number.isFinite(camera.x) || !Number.isFinite(camera.y) || !Number.isFinite(camera.zoom) || camera.zoom <= 0) {
    return
  }
  const map = readCameraMap(storage)
  const key = cameraKey(vaultPath, boardId)
  delete map[key]
  map[key] = {
    x: Math.round(camera.x * 100) / 100,
    y: Math.round(camera.y * 100) / 100,
    zoom: Math.round(camera.zoom * 10000) / 10000,
  }
  const keys = Object.keys(map)
  for (const oldKey of keys.slice(0, Math.max(0, keys.length - MAX_CACHED_CAMERAS))) {
    delete map[oldKey]
  }
  try {
    storage?.setItem(CAMERA_STORAGE_KEY, JSON.stringify(map))
  } catch {
    // Storage is optional; keep session state only.
  }
}

class CanvasStatusStore {
  documentId = $state<string | null>(null)
  state = $state<CanvasSaveState>('idle')
  dirty = $state(false)
  saving = $state(false)
  conflict = $state(false)
  error = $state('')
  canUndo = $state(false)
  canRedo = $state(false)
  retry: (() => void) | null = null

  /** Breadcrumb shown when the user opened a linked source from a canvas card. */
  returnToCanvas = $state.raw<ReturnToCanvasState | null>(null)
  /** One-shot restoration state consumed when returning to that canvas board. */
  private pendingRestore: ReturnToCanvasState | null = null
  /** One-shot object focus request (e.g. jumping from Global Search to a canvas node). */
  private pendingFocus: { canvasId: string; objectId: string } | null = null
  /** Active board voice-dictation note sink. */
  private voiceSink: { canvasId: string; addNote: (text: string) => boolean } | null = null

  report(
    documentId: string,
    info: {
      dirty: boolean
      saving: boolean
      error: string
      conflict: boolean
      canUndo: boolean
      canRedo: boolean
      readOnly?: boolean
    },
    retry: () => void,
  ) {
    this.documentId = documentId
    this.dirty = info.dirty
    this.saving = info.saving
    this.error = info.error
    this.conflict = info.conflict
    this.canUndo = info.canUndo
    this.canRedo = info.canRedo
    this.retry = retry
    this.state = info.conflict
      ? 'conflict'
      : info.error
        ? 'failed'
        : info.saving
          ? 'saving'
          : info.dirty
            ? 'dirty'
            : 'saved'
  }

  clear(documentId: string) {
    if (this.voiceSink?.canvasId === documentId) {
      this.voiceSink = null
    }
    if (this.documentId !== documentId) return
    this.documentId = null
    this.state = 'idle'
    this.dirty = false
    this.saving = false
    this.conflict = false
    this.error = ''
    this.canUndo = false
    this.canRedo = false
    this.retry = null
  }

  setReturnToCanvas(breadcrumb: ReturnToCanvasState | null) {
    this.returnToCanvas = breadcrumb
      ? {
          canvasId: breadcrumb.canvasId,
          canvasTitle: breadcrumb.canvasTitle || 'Untitled canvas',
          camera: { ...breadcrumb.camera },
          selection: [...breadcrumb.selection],
          focusedId: breadcrumb.focusedId,
          sourceDocId: breadcrumb.sourceDocId,
        }
      : null
  }

  clearReturnToCanvas() {
    this.returnToCanvas = null
  }

  /** Arms restoration for the next mount of the canvas and clears the header chip. */
  prepareReturnToCanvas(): ReturnToCanvasState | null {
    const target = this.returnToCanvas
    if (!target) return null
    this.pendingRestore = target
    this.returnToCanvas = null
    return target
  }

  /** Consumes any pending camera/selection restore for `canvasId` once. */
  consumePendingRestore(canvasId: string): ReturnToCanvasState | null {
    if (!this.pendingRestore || this.pendingRestore.canvasId !== canvasId) return null
    const restored = this.pendingRestore
    this.pendingRestore = null
    return restored
  }

  requestFocusObject(canvasId: string, objectId: string) {
    if (!canvasId || !objectId) return
    this.pendingFocus = { canvasId, objectId }
  }

  consumePendingFocus(canvasId: string): string | null {
    if (!this.pendingFocus || this.pendingFocus.canvasId !== canvasId) return null
    const id = this.pendingFocus.objectId
    this.pendingFocus = null
    return id
  }

  registerVoiceSink(canvasId: string, addNote: (text: string) => boolean) {
    this.voiceSink = { canvasId, addNote }
  }

  insertVoiceText(canvasId: string, text: string): boolean {
    if (!this.voiceSink || this.voiceSink.canvasId !== canvasId) return false
    return this.voiceSink.addNote(text)
  }
}

export const canvasStatus = new CanvasStatusStore()

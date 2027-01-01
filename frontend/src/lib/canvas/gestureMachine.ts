import type { CameraState, CanvasScene, ConnectorEnd, HandleKind, Point, Rect } from './types'

export interface Selection {
  ids: Set<string>
  focus: string | null
}

export function selectHit(prior: Selection, id: string, shift: boolean): Selection {
  if (!shift) return { ids: prior.ids.has(id) ? prior.ids : new Set([id]), focus: id }
  const ids = new Set(prior.ids)
  if (!ids.delete(id)) ids.add(id)
  return { ids, focus: ids.has(id) ? id : prior.focus && ids.has(prior.focus) ? prior.focus : null }
}

export type GestureState =
  | { kind: 'pan'; buttonMask: number; startScreen: Point; startCamera: CameraState; pointerId: number }
  | { kind: 'marquee'; startWorld: Point; additive: boolean; prior: Selection; pointerId: number }
  | { kind: 'move'; startWorld: Point; beforeScene: CanvasScene; movingIds: Set<string>; moved: boolean; pointerId: number }
  | { kind: 'resize'; handle: HandleKind; startWorld: Point; beforeScene: CanvasScene; targetIds: string[]; bounds: Rect; pointerId: number }
  | { kind: 'pen'; points: [number, number, number][]; pointerId: number }
  | { kind: 'eraser'; beforeScene: CanvasScene; lastWorld: Point; erasedAny: boolean; prior: Selection; pointerId: number }
  | { kind: 'shape'; startWorld: Point; beforeScene: CanvasScene; objectId: string; prior: Selection; pointerId: number }
  | { kind: 'frame'; startWorld: Point; beforeScene: CanvasScene; objectId: string; prior: Selection; pointerId: number }
  | { kind: 'connector'; fromEnd: ConnectorEnd; startWorld: Point; pointerId: number }

// null is idle. Capture is best-effort, so the window routes all events by owner.
type PointerInput = Pick<PointerEvent, 'type' | 'buttons' | 'pointerId'>
type Transition = 'ignore' | 'update' | 'release' | 'finish' | 'cancel'

export function pointerTransition(active: GestureState | null, input: PointerInput | 'blur'): Transition {
  if (!active) return 'ignore'
  if (input === 'blur') return active.kind === 'pen' ? 'finish' : 'cancel'
  if (input.pointerId !== active.pointerId) return 'ignore'
  switch (input.type) {
    case 'pointercancel': return 'cancel'
    case 'pointerup': return 'release'
    // A new press or a hover can be the first evidence of a missed release.
    // Neither is a sample of the previous gesture.
    case 'pointerdown': return 'finish'
    case 'pointermove': {
      const mask = active.kind === 'pan' ? active.buttonMask : 1
      return (input.buttons & mask) ? 'update' : 'finish'
    }
    default: return 'ignore'
  }
}

export function pointerSamples(active: GestureState, event: PointerEvent): PointerEvent[] {
  const samples = active.kind === 'pen' && event.getCoalescedEvents?.()
  return samples && samples.length ? samples : [event]
}

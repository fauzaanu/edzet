import { generateObjectId, parseCanvasObject, serializeCanvasObject } from './codec'
import { selectExportObjects } from './exportSnapshot'
import {
  buildObjectMap, clampCoord, computeSceneBounds, expandWithFrameMembers,
  recomputeAttachedConnectors, rectsIntersect, resolveConnectorEndpoints,
} from './geometry'
import type { CanvasObject, CanvasScene, Rect } from './types'

const FORMAT = 'edzet-canvas/v1'

/** Copy frame contents and enclosed edges in paint order. Store the actual
 * attachment coordinates so an endpoint can stand alone on another board. */
export function copyCanvasObjects(scene: CanvasScene, selection: ReadonlySet<string>) {
  const ids = expandWithFrameMembers(selection, scene.objects)
  const targets = buildObjectMap(scene.objects)
  const objects = selectExportObjects(scene, 'selection', ids).map(obj => {
    if (obj.type !== 'connector') return obj
    const { from, to } = resolveConnectorEndpoints(obj, targets)
    return { ...obj, from: { ...obj.from, ...from }, to: { ...obj.to, ...to } }
  })
  const wire = serializeCanvasObject({ version: 1, objects, meta: {} })
  return { objects, text: JSON.stringify({ type: FORMAT, objects: wire.objects }) }
}

export function readCanvasObjects(text: string): CanvasObject[] | null {
  if (!text.trimStart().startsWith('{')) return null
  try {
    const payload = JSON.parse(text)
    if (payload?.type !== FORMAT) return null
    const parsed = parseCanvasObject({ version: 1, objects: payload.objects })
    if (!parsed.corrupt && parsed.scene.objects.length) return parsed.scene.objects
  } catch {
    // Unrelated clipboard text is left to the native paste handler.
  }
  return null
}

export function pasteCanvasObjects(objects: CanvasObject[], viewport: Rect, repetition: number): CanvasObject[] {
  const bounds = computeSceneBounds(objects)
  if (!bounds) return []
  const ids = new Map(objects.map(o => [o.id, generateObjectId(o.type)]))
  const offset = 24 * (repetition % 10)
  const nearby = rectsIntersect(bounds, viewport)
  const dx = offset + (nearby ? 24 : viewport.x + (viewport.width - bounds.width) / 2 - bounds.x)
  const dy = offset + (nearby ? 24 : viewport.y + (viewport.height - bounds.height) / 2 - bounds.y)
  const clones = objects.map(original => {
    const obj = structuredClone(original)
    obj.id = ids.get(original.id)!
    obj.x = clampCoord(obj.x + dx)
    obj.y = clampCoord(obj.y + dy)
    if (obj.frameId) obj.frameId = ids.get(obj.frameId)
    if (obj.parentId) obj.parentId = ids.get(obj.parentId)
    if (obj.type === 'connector') {
      for (const end of [obj.from, obj.to]) {
        end.x = clampCoord(end.x + dx)
        end.y = clampCoord(end.y + dy)
        if (end.objectId) end.objectId = ids.get(end.objectId)
      }
    }
    return obj
  })
  return recomputeAttachedConnectors(clones, new Set(ids.values()))
}

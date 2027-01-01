/**
 * Shared "Add to Canvas…" coordinator used across DocumentTree, Slides,
 * Spreadsheets, Browser, and CommandPalette. Uses atomic `applyCanvasOps`
 * so items can be sent cleanly to any canvas board (even when closed).
 */

import type { Op as GoCanvasOp } from '../../../bindings/edzet/internal/canvas/models'
import { DocumentKind } from '../api/workspace'
import { studio } from '../stores/workspace.svelte'
import { applyCanvasOps, createCanvas, getCanvas } from './api'
import { computeBatchPlacement } from './autoflow'
import { canvasStatus } from './canvasStatus.svelte'
import { generateObjectId } from './codec'
import { computeSceneBounds } from './geometry'
import type { CardKind, CardTarget } from './types'

export interface SendToCanvasItem {
  cardKind: CardKind
  docId?: string
  asset?: string
  url?: string
  title: string
  description?: string
  target?: CardTarget
  imageWidth?: number
  imageHeight?: number
}

export interface SendToCanvasToast {
  canvasId: string
  canvasTitle: string
  count: number
  firstObjectId: string
}

export function dimensionsForImageCard(
  imgW: number,
  imgH: number,
  options?: { hasCaption?: boolean; hasHeader?: boolean },
): { width: number; height: number } {
  if (!Number.isFinite(imgW) || !Number.isFinite(imgH) || imgW <= 0 || imgH <= 0) {
    return { width: 320, height: 224 }
  }
  const ratio = imgW / imgH
  let width: number
  if (imgW < 240 && imgH < 240) {
    width = Math.max(180, Math.min(280, imgW))
  } else if (ratio >= 2.0) {
    width = 400
  } else if (ratio >= 1.2) {
    width = 340
  } else if (ratio >= 0.85) {
    width = 300
  } else {
    width = 260
  }
  const imgFrameH = Math.max(100, Math.min(480, width / ratio))
  const chromeH = (options?.hasHeader ? 34 : 0) + (options?.hasCaption ? 36 : 0)
  return {
    width: Math.round(width),
    height: Math.max(88, Math.round(imgFrameH + chromeH)),
  }
}

function dimensionsFor(item: SendToCanvasItem): { width: number; height: number } {
  if (item.cardKind === 'presentation') return { width: 320, height: 224 }
  if (item.cardKind === 'spreadsheet') {
    if (item.target?.mode === 'chart' || item.target?.chartId) return { width: 360, height: 260 }
    return { width: 320, height: 204 }
  }
  if (item.cardKind === 'media') {
    if (item.target?.mediaKind === 'audio') return { width: 284, height: 96 }
    if (item.imageWidth && item.imageHeight) {
      return dimensionsForImageCard(item.imageWidth, item.imageHeight, {
        hasHeader: item.target?.mediaKind === 'video',
      })
    }
    return { width: 280, height: 210 }
  }
  if (item.cardKind === 'url' || item.cardKind === 'browser') {
    if (item.target?.snapshotAsset) {
      if (item.imageWidth && item.imageHeight) {
        return dimensionsForImageCard(item.imageWidth, item.imageHeight, {
          hasHeader: true,
          hasCaption: Boolean(item.target?.excerpt || item.description),
        })
      }
      return { width: 320, height: 224 }
    }
    if (item.target?.excerpt) return { width: 300, height: 156 }
    return { width: 284, height: 124 }
  }
  return { width: 300, height: 196 }
}

class SendToCanvasStore {
  openModal = $state(false)
  sessionId = $state(0)
  pendingItems = $state.raw<SendToCanvasItem[]>([])
  pendingFrameTitle = $state('')
  toast = $state.raw<SendToCanvasToast | null>(null)
  private toastTimer: ReturnType<typeof setTimeout> | undefined

  open(items: SendToCanvasItem[], options?: { frameTitle?: string }) {
    if (!items.length) return
    this.sessionId++
    this.pendingItems = items
    this.pendingFrameTitle = options?.frameTitle ?? ''
    this.openModal = true
  }

  close() {
    this.sessionId++
    this.openModal = false
    this.pendingItems = []
    this.pendingFrameTitle = ''
  }

  dismissToast() {
    clearTimeout(this.toastTimer)
    this.toast = null
  }

  defaultCanvasId(): string {
    const returnId = canvasStatus.returnToCanvas?.canvasId
    const canvases = studio.documents.filter(d => d.kind === DocumentKind.DocumentCanvas)
    if (returnId && canvases.some(c => c.id === returnId)) return returnId
    if (canvases.length === 0) return ''
    const sorted = [...canvases].sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || ''))
    return sorted[0]?.id ?? ''
  }

  async sendToExisting(canvasId: string): Promise<SendToCanvasToast | undefined> {
    const session = this.sessionId
    const doc = await getCanvas(canvasId)
    if (session !== this.sessionId) return
    const items = this.pendingItems
    const frameTitle = this.pendingFrameTitle.trim()
    const bounds = computeSceneBounds(doc.scene.objects)
    const startX = bounds ? Math.round(bounds.x + bounds.width + 64) : 120
    const startY = bounds ? Math.round(bounds.y) : 120

    const gap = 24
    const itemDims = items.map(item => dimensionsFor(item))
    const batch = computeBatchPlacement(itemDims, {
      viewportWidth: 1280,
      viewportHeight: 800,
      gap,
      originX: startX,
      originY: startY,
    })
    const totalW = batch.width
    const totalH = batch.height
    const ops: GoCanvasOp[] = []

    let frameId = ''
    if (frameTitle && items.length > 0) {
      frameId = generateObjectId('frame')
      const padX = 32
      const padTop = 52
      const padBottom = 32
      const frameW = totalW + padX * 2
      const frameH = totalH + padTop + padBottom
      ops.push({
        op: 'add_object',
        object: {
          id: frameId,
          type: 'frame',
          x: startX - padX,
          y: startY - padTop,
          width: frameW,
          height: frameH,
          title: frameTitle,
          dir: 'auto',
        },
      } as GoCanvasOp)
    }

    let firstObjectId = frameId
    items.forEach((item, idx) => {
      const pos = batch.positions[idx]
      const dims = itemDims[idx]
      const id = generateObjectId('card')
      if (!firstObjectId) firstObjectId = id
      ops.push({
        op: 'add_object',
        object: {
          id,
          type: 'card',
          x: pos.x,
          y: pos.y,
          width: dims.width,
          height: dims.height,
          ...(frameId ? { frameId } : {}),
          cardKind: item.cardKind,
          ...(item.docId ? { docId: item.docId } : {}),
          ...(item.asset ? { asset: item.asset } : {}),
          ...(item.url ? { url: item.url } : {}),
          title: item.title || 'Untitled',
          ...(item.description ? { description: item.description } : {}),
          ...(item.target ? { target: item.target } : {}),
        },
      } as GoCanvasOp)
    })

    await applyCanvasOps(doc.id, doc.version, generateObjectId('op'), ops)
    if (session !== this.sessionId) return
    const toast: SendToCanvasToast = {
      canvasId: doc.id,
      canvasTitle: doc.title || 'Canvas',
      count: items.length,
      firstObjectId,
    }
    this.showToast(toast)
    this.close()
    return toast
  }

  async createAndSend(title: string): Promise<SendToCanvasToast | undefined> {
    const session = this.sessionId
    const projectId = studio.projectId
    if (!projectId) throw new Error('Open a project before creating a canvas.')
    const created = await createCanvas(projectId, null, title.trim() || 'Untitled canvas')
    if (session !== this.sessionId) return
    await studio.refreshFolder?.()
    if (session !== this.sessionId) return
    return this.sendToExisting(created.id)
  }

  private showToast(toast: SendToCanvasToast) {
    clearTimeout(this.toastTimer)
    this.toast = toast
    this.toastTimer = setTimeout(() => {
      this.toast = null
    }, 6500)
  }
}

export const sendToCanvas = new SendToCanvasStore()

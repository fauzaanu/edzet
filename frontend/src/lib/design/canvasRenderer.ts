import { loadFonts, paint, resolved } from '../../../../internal/design/draw.js'
import icons from './icons'
import { zones } from './presets'
import { encodeMediaPath, localMarkdownMedia } from '../media'
import type { Layer, Scene } from './types'
export function transformed(layers: Layer[]): Layer[] {
  const byId = new Map(layers.map((l) => [l.id, l]))
  return layers.map((l) => resolved(l, byId))
}
// Desktop previews and file exports use the same encoder settings as the
// embedded headless renderer. Release the temporary backing store promptly.
export async function renderDesignImage(
  scene: Scene,
  format: string,
  options: {
    scale: number
    transparent?: boolean
    zones?: boolean
    renderId?: string
  },
) {
  const canvas = document.createElement('canvas')
  const mime = 'image/' + (format === 'pdf' ? 'jpeg' : format)
  try {
    await new CanvasRenderer().render(canvas, scene, { ...options, strict: true })
    const url = canvas.toDataURL(mime, 0.95)
    const prefix = 'data:' + mime + ';base64,'
    const data = url.startsWith(prefix) ? url.slice(prefix.length) : ''
    if (!data && format !== 'webp') throw Error('This browser cannot encode the requested image format.')
    return { data, mime, width: canvas.width, height: canvas.height }
  } finally {
    canvas.width = 0
  }
}

const pendingCanvasRenders = new WeakMap<HTMLCanvasElement, Promise<unknown>>()

export function trackCanvasRender(canvas: HTMLCanvasElement, promise: Promise<unknown>): void {
  canvas.dataset.designRenderState = 'pending'
  const settled = promise.then(
    () => {
      if (pendingCanvasRenders.get(canvas) === settled) {
        canvas.dataset.designRenderState = 'ready'
      }
    },
    () => {
      if (pendingCanvasRenders.get(canvas) === settled) {
        canvas.dataset.designRenderState = 'error'
      }
    },
  )
  pendingCanvasRenders.set(canvas, settled)
}

export async function waitForDesignCanvases(root: ParentNode, timeoutMs = 2500): Promise<void> {
  const canvases = Array.from(root.querySelectorAll<HTMLCanvasElement>('canvas[data-design-card-canvas]'))
  const pending = canvases
    .map((c) => pendingCanvasRenders.get(c))
    .filter((p): p is Promise<unknown> => Boolean(p))
  if (pending.length === 0) return
  await Promise.race([
    Promise.allSettled(pending),
    new Promise<void>((resolve) => setTimeout(resolve, timeoutMs)),
  ])
}

export class CanvasRenderer {
  private images = new Map<string, Promise<HTMLImageElement>>()
  private generation = 0
  private revision = -1
  async render(
    canvas: HTMLCanvasElement,
    scene: Scene,
    options: {
      scale: number
      transparent?: boolean
      zones?: boolean
      editing?: string
      revision?: number
      strict?: boolean
      renderId?: string
    },
  ) {
    const generation = ++this.generation
    if (this.revision !== (options.revision ?? 0)) {
      this.revision = options.revision ?? 0
      this.images.clear()
    }
    const used = new Set(scene.layers.filter((l) => l.kind === 'image' && l.src).map((l) => l.src!))
    for (const layer of scene.layers) if (layer.mask?.maskSrc) used.add(layer.mask.maskSrc)
    for (const k of this.images.keys()) if (!used.has(k)) this.images.delete(k)
    const images = new Map<string, HTMLImageElement>()
    const missing: string[] = []
    const fonts = loadFonts(scene)
    await Promise.all(
      [...used].map(async (src) => {
        const media = localMarkdownMedia(encodeMediaPath(src))
        if (!/^assets\/[^./\\][^/\\]*$/.test(src) || media?.kind !== 'image') {
          missing.push(src)
          return
        }
        let pending = this.images.get(src)
        if (!pending) {
          const img = new Image()
          img.src =
            media.url +
            (options.renderId ? '?designRender=' + encodeURIComponent(options.renderId) : '?v=' + this.revision)
          pending = img.decode().then(() => img)
          this.images.set(src, pending)
        }
        try {
          images.set(src, await pending)
        } catch {
          missing.push(src)
          this.images.delete(src)
        }
      }),
    )
    await fonts
    if (generation !== this.generation) return
    if (missing.length && options.strict) throw Error('Missing image: ' + missing[0])
    paint(canvas, scene, images, icons, zones, options)
    return missing[0]
  }
}

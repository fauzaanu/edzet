import { loadFonts, paint, resolved } from '../../../../internal/design/draw.js'
import icons from './icons'
import { zones } from './presets'
import { encodeMediaPath, localMarkdownMedia } from '../media'
import type { Layer, Scene } from './types'
export function transformed(layers: Layer[]): Layer[] {
  const byId = new Map(layers.map((l) => [l.id, l]))
  return layers.map((l) => resolved(l, byId))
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
            (options.renderId
              ? '?designRender=' + encodeURIComponent(options.renderId)
              : '?v=' + this.revision)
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

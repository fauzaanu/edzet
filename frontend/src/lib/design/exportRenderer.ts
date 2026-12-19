import { ExportDesignFile } from '../../../bindings/edzet/internal/desktop/designservice'
import type { Scene } from './types'
import { CanvasRenderer } from './canvasRenderer'
export async function exportDesign(id: string, scene: Scene, format: string, scale: number, transparent: boolean) {
  const canvas = document.createElement('canvas')
  if (scene.artboard.width * scene.artboard.height * scale * scale > 48000000)
    throw Error('Choose a smaller scale. Exports support up to 48 megapixels.')
  await new CanvasRenderer().render(canvas, scene, {
    scale,
    transparent: transparent && ['png', 'webp'].includes(format),
    strict: true,
  })
  const mime = 'image/' + (format === 'pdf' ? 'jpeg' : format)
  const uri = canvas.toDataURL(mime, 0.95)
  if (format === 'webp' && !uri.startsWith('data:image/webp;'))
    return ExportDesignFile(id, format, '', canvas.width, canvas.height, transparent)
  if (!uri.startsWith('data:' + mime + ';')) throw Error('This browser cannot encode the requested image format.')
  return ExportDesignFile(id, format, uri.split(',')[1], canvas.width, canvas.height, transparent)
}

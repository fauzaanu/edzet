import { ExportDesignFile } from '../../../bindings/edzet/internal/desktop/designservice'
import type { Scene } from './types'
import { renderDesignImage } from './canvasRenderer'
export async function exportDesign(id: string, scene: Scene, format: string, scale: number, transparent: boolean) {
  if (scene.artboard.width * scene.artboard.height * scale * scale > 48000000)
    throw Error('Choose a smaller scale. Exports support up to 48 megapixels.')
  const { data, width, height } = await renderDesignImage(scene, format, {
    scale,
    transparent: transparent && ['png', 'webp'].includes(format),
  })
  return ExportDesignFile(id, format, data, width, height, transparent)
}

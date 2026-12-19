import type { Layer, Scene } from '../../frontend/src/lib/design/types'
export function font(l: Layer, size: number): string
export function direction(text: string, dir?: string): 'ltr' | 'rtl'
export function loadFonts(scene: Scene): Promise<void>
export function resolved(layer: Layer, byId: Map<string, Layer>): Layer
export function paint(
  canvas: HTMLCanvasElement,
  scene: Scene,
  images: Map<string, HTMLImageElement>,
  icons: Record<string, string>,
  zoneMap: Record<string, unknown>,
  options: { scale: number; zones?: boolean; editing?: string; transparent?: boolean },
): void

import type { Layer } from './types'
import { direction, font } from '../../../../internal/design/draw.js'
export function editorType(l: Layer, scale: number) {
  const dir = direction(l.content || '', l.direction)
  return {
    dir,
    font: font(l, (l.fontSize || 48) * scale),
    lineHeight: l.lineHeight || 1.25,
    spacing: (l.letterSpacing || 0) * scale + 'px',
  }
}

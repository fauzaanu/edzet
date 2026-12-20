export type { Op, Finding } from '../../../bindings/edzet/internal/design/models'
export type Kind = 'rect' | 'ellipse' | 'line' | 'icon' | 'text' | 'image' | 'group'
export type Gradient = { type: 'linear' | 'radial'; angle?: number; stops: { offset: number; color: string }[] }
export type Shadow = { color: string; x: number; y: number; blur: number }
export type DuotoneEffect = {
  enabled?: boolean
  shadow?: string
  highlight?: string
  intensity?: number
  // Original v1 color names
  dark?: string
  light?: string
}
export type ColorGradeEffect = {
  preset?: string
  shadows?: string
  midtones?: string
  highlights?: string
  intensity?: number
}
export type Effects = {
  brightness?: number
  contrast?: number
  saturation?: number
  exposure?: number
  blur?: number
  hue?: number
  vibrance?: number
  temperature?: number
  tint?: number
  highlights?: number
  shadows?: number
  grayscale?: number
  sepia?: number
  invert?: number
  vignette?: number
  duotone?: DuotoneEffect
  colorGrade?: ColorGradeEffect
  shadow?: Shadow
}
export type Mask = {
  kind: 'none' | 'clip-shape' | 'text-clip' | 'gradient' | 'subject' | 'alpha'
  shape?: string
  direction?: string
  invert?: boolean
  feather?: number
  maskSrc?: string
  text?: string
  fontFamily?: string
  fontSize?: number
  fontWeight?: number
  align?: string
  lineHeight?: number
  letterSpacing?: number
}
export interface Layer {
  id: string
  kind: Kind
  name?: string
  parentId?: string
  x: number
  y: number
  width: number
  height: number
  rotation?: number
  opacity: number
  visible: boolean
  locked?: boolean
  blendMode?: string
  content?: string
  fontFamily?: string
  fontSize?: number
  fontWeight?: number
  color?: string
  align?: string
  direction?: string
  lineHeight?: number
  letterSpacing?: number
  autoFit?: boolean
  highlightBg?: string
  highlightPadding?: number
  outlineColor?: string
  outlineWidth?: number
  src?: string
  fit?: string
  focalX?: number
  focalY?: number
  zoom?: number
  cropX?: number
  cropY?: number
  cropW?: number
  cropH?: number
  cornerRadius?: number
  mask?: Mask
  effects?: Effects
  fill?: string
  fillGradient?: Gradient
  stroke?: string
  strokeWidth?: number
  shadow?: Shadow
  backdropBlur?: number
  blur?: number
  iconName?: string
}
export interface Artboard {
  width: number
  height: number
  presetId: string
  safeZonePreset?: string
  backgroundColor: string
  backgroundGradient?: Gradient
  caption?: string
  altText?: string
}
export interface Scene {
  version: number
  artboard: Artboard
  layers: Layer[]
  contextDocs?: string[]
}

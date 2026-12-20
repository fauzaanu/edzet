import type { Effects, Shadow } from './types'
export const shadow: Shadow = { color: '#12242166', x: 0, y: 10, blur: 25 }

export const controls = [
  ['exposure', 'Exposure', -4, 4, 0.1, 0],
  ['brightness', 'Brightness', 0, 3, 0.05, 1],
  ['contrast', 'Contrast', 0, 3, 0.05, 1],
  ['highlights', 'Highlights', -100, 100, 1, 0],
  ['shadows', 'Shadows', -100, 100, 1, 0],
  ['saturation', 'Saturation', 0, 3, 0.05, 1],
  ['vibrance', 'Vibrance', -100, 100, 1, 0],
  ['temperature', 'Temperature', -100, 100, 1, 0],
  ['tint', 'Tint', -100, 100, 1, 0],
  ['hue', 'Hue', -180, 180, 1, 0],
  ['grayscale', 'Grayscale', 0, 1, 0.01, 0],
  ['sepia', 'Sepia', 0, 1, 0.01, 0],
  ['invert', 'Invert', 0, 1, 0.01, 0],
  ['blur', 'Blur', 0, 100, 1, 0],
  ['vignette', 'Vignette', 0, 1, 0.01, 0],
] as const satisfies readonly [keyof Effects, string, number, number, number, number][]

export const duotones = [
  ['Acid Lime', '#16172d', '#d4ff42'],
  ['Electric Cyan', '#271454', '#3df4ff'],
  ['Crimson Noir', '#180e1c', '#ff3855'],
  ['Editorial Warm', '#472239', '#ffe3a9'],
  ['Cobalt Gold', '#10318a', '#ffcd56'],
  ['Forest Emerald', '#082927', '#8beda9'],
  ['Mono Ink', '#10141a', '#f4f3ef'],
] as const

export const grades = [
  ['teal-orange', 'Teal & Orange', '#004757', '#de8053', '#ffe0a4'],
  ['warm-film', 'Warm Film', '#462425', '#ce764b', '#fff1c8'],
  ['cool-editorial', 'Cool Editorial', '#142038', '#6192bc', '#e2fcff'],
  ['matte-fade', 'Matte Fade', '#554858', '#b59997', '#e8d5ca'],
  ['emerald-glow', 'Emerald Glow', '#052d2f', '#48bc8d', '#ddffc0'],
  ['noir', 'Noir B&W', '#070707', '#787878', '#fafafa'],
] as const

export function pickerHex(value: string) {
  return value.length === 4 ? '#' + [...value.slice(1)].map((v) => v + v).join('') : value.slice(0, 7)
}

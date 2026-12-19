import type { Effects, Shadow } from './types'
export const shadow: Shadow = { color: '#12242166', x: 0, y: 10, blur: 25 }
export const controls: [
  keyof Pick<Effects, 'brightness' | 'contrast' | 'saturation' | 'exposure' | 'blur'>,
  string,
  number,
  number,
  number,
  number,
][] = [
  ['brightness', 'Brightness', 0, 3, 0.05, 1],
  ['contrast', 'Contrast', 0, 3, 0.05, 1],
  ['saturation', 'Saturation', 0, 3, 0.05, 1],
  ['exposure', 'Exposure', -4, 4, 0.1, 0],
  ['blur', 'Blur', 0, 100, 1, 0],
]

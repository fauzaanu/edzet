// SVG accepts unitless pixel dimensions as well as CSS lengths (e.g. 3em).
export function scaledIconSize(size: number | string): string {
  const length = typeof size === 'number' || Number.isFinite(Number(size)) ? size + 'px' : size
  return `calc(${length} * var(--ui-icon-scale, 1))`
}

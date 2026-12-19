import type { Layer, Kind, Artboard } from './types'
export const uid = () => crypto.randomUUID()
export function newLayer(kind: Kind, a: Artboard): Layer {
  const unit = Math.min(a.width, a.height)
  const width = kind === 'text' ? a.width * 0.78 : kind === 'icon' ? unit * 0.15 : unit * 0.42
  const height =
    kind === 'line'
      ? Math.max(1, unit * 0.008)
      : kind === 'text'
        ? unit * 0.18
        : kind === 'rect'
          ? unit * 0.26
          : width
  const base: Layer = {
    id: uid(),
    kind,
    name: kind[0].toUpperCase() + kind.slice(1),
    x: (a.width - width) / 2,
    y: (a.height - height) / 2,
    width,
    height,
    opacity: 1,
    visible: true,
  }
  if (kind === 'text')
    return {
      ...base,
      content: 'Your headline',
      fontSize: Math.round(unit * 0.084),
      fontWeight: 650,
      color: '#173433',
      align: 'center',
      direction: 'auto',
      autoFit: true,
    }
  if (kind === 'icon') return { ...base, iconName: 'sun', color: '#173433', strokeWidth: 2 }
  if (kind === 'line') return { ...base, stroke: '#173433', strokeWidth: height }
  if (kind === 'image')
    return {
      ...base,
      width: unit * 0.63,
      height: unit * 0.63,
      x: (a.width - unit * 0.63) / 2,
      y: (a.height - unit * 0.63) / 2,
      focalX: 0.5,
      focalY: 0.5,
      fit: 'cover',
    }
  return { ...base, fill: kind === 'ellipse' ? '#f7a955' : '#267d70' }
}
export function localPoint(l: Layer, x: number, y: number) {
  const angle = (-(l.rotation || 0) * Math.PI) / 180,
    dx = x - l.x - l.width / 2,
    dy = y - l.y - l.height / 2
  return {
    x: dx * Math.cos(angle) - dy * Math.sin(angle) + l.width / 2,
    y: dx * Math.sin(angle) + dy * Math.cos(angle) + l.height / 2,
  }
}
export function ancestors(l: Layer, layers: Layer[]) {
  const chain: Layer[] = []
  let p = layers.find((v) => v.id === l.parentId)
  while (p && chain.length < 32) {
    chain.push(p)
    const next = p.parentId
    p = layers.find((v) => v.id === next)
  }
  return chain
}

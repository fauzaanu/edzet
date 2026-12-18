import { axis, CHART_COLORS } from './chart'

export function start(target, kind, data) {
  const canvas = document.createElement('canvas')
  canvas.width = 840 * devicePixelRatio
  canvas.height = 480 * devicePixelRatio
  canvas.style.cssText = 'width:840px;height:480px'
  target.append(canvas)
  const ctx = canvas.getContext('2d')
  ctx.scale(devicePixelRatio, devicePixelRatio)
  function edit(next) {
    const scale = axis(next.series.flatMap(s => s.values.filter(v => v != null)))
    const y = v => 438 - (v - scale.min) * 374 / (scale.max - scale.min)
    const band = 740 / next.labels.length
    const w = band * 0.8 / next.series.length
    ctx.clearRect(0, 0, 840, 480)
    ctx.fillStyle = '#233444'
    ctx.font = '16px system-ui'
    ctx.textAlign = 'center'
    ctx.fillText('އަދަދު · Daily observations', 420, 24)
    ctx.font = '14px system-ui'
    ctx.textAlign = 'right'
    for (const t of scale.ticks) {
      ctx.fillText(t, 62, y(t) + 5)
      ctx.strokeStyle = '#ccd5d9'
      ctx.beginPath()
      ctx.moveTo(74, y(t))
      ctx.lineTo(814, y(t))
      ctx.stroke()
    }
    ctx.textAlign = 'center'
    for (let i = 0; i < next.labels.length; i += 2000) ctx.fillText(next.labels[i], 74 + i * band, 466)
    for (const [j, series] of next.series.entries()) {
      ctx.fillStyle = ctx.strokeStyle = CHART_COLORS[j]
      ctx.beginPath()
      for (const [i, v] of series.values.entries()) {
        if (v == null) continue
        const x = 74 + band * (i + 0.5)
        if (kind === 'column') ctx.fillRect(x - band * 0.4 + j * w, y(0), w, y(v) - y(0))
        else if (series.values[i - 1] == null) ctx.moveTo(x, y(v))
        else ctx.lineTo(x, y(v))
      }
      if (kind !== 'column') ctx.stroke()
    }
  }
  edit(data)
  return { edit, dispose() { canvas.width = 0; canvas.remove() } }
}

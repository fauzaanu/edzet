// One Canvas 2D implementation for the editor, linked cards and Chromium.
// No DOM markup or executable expressions are accepted from a scene.
export function direction(text, dir) {
  if (dir === 'rtl' || dir === 'ltr') return dir
  const first = text.match(/\p{Letter}/u)?.[0] || ''
  return /[\u0590-\u08ff\ufb50-\ufeff]/u.test(first) ? 'rtl' : 'ltr'
}
export function font(l, size) {
  const family = (l.fontFamily || 'Source Serif 4').replace(/["\\\n\r]/g, '')
  return (l.fontWeight || 400) + ' ' + size + 'px "' + family + '", Faruma, "Source Serif 4", sans-serif'
}
export async function loadFonts(scene) {
  await Promise.all(
    scene.layers
      .flatMap((l) =>
        l.kind === 'text' ? [l] : l.mask?.kind === 'text-clip' ? [{ ...l.mask, content: l.mask.text }] : [],
      )
      .map((l) => document.fonts.load(font(l, l.fontSize || 48), l.content || ' ').catch(() => [])),
  )
}
function drawText(c, l) {
  const w = l.width,
    h = l.height
  let size = l.fontSize || 48,
    lines = [],
    advance
  c.letterSpacing = (l.letterSpacing || 0) + 'px'
  for (let i = 0; i < 18; i++) {
    c.font = font(l, size)
    lines = []
    for (const p of (l.content || '').split(/\r?\n/)) {
      let line = ''
      for (const word of p.split(/(\s+)/)) {
        if (line.trim() && c.measureText(line + word).width > w) {
          lines.push(line.trimEnd())
          line = word.trimStart()
        } else line += word
      }
      lines.push(line)
    }
    advance = size * (l.lineHeight || 1.25)
    if (!l.autoFit) break
    const ratio = Math.min(
      h / (lines.length * advance),
      w / Math.max(1, ...lines.map((t) => c.measureText(t).width)),
    )
    if (ratio >= 0.999 || size <= 1) break
    size = Math.max(1, size * Math.max(0.5, ratio * 0.995))
  }
  c.beginPath()
  c.rect(0, 0, w, h)
  c.clip()
  c.textBaseline = 'middle'
  c.lineJoin = 'round'
  for (const [i, text] of lines.entries()) {
    const dir = direction(text, l.direction)
    c.direction = dir
    const align = l.align || 'start'
    const right =
      align === 'right' || (align === 'start' && dir === 'rtl') || (align === 'end' && dir === 'ltr')
    c.textAlign = align === 'center' ? 'center' : right ? 'right' : 'left'
    const x = align === 'center' ? w / 2 : right ? w : 0,
      y = advance * (i + 0.5)
    if (l.highlightBg) {
      const width = c.measureText(text).width,
        p = l.highlightPadding || 0
      c.fillStyle = l.highlightBg
      c.fillRect(
        x - (right ? width : align === 'center' ? width / 2 : 0) - p,
        y - size / 2 - p,
        width + 2 * p,
        size + 2 * p,
      )
    }
    if (l.outlineWidth) {
      c.lineWidth = l.outlineWidth * 2
      c.strokeStyle = l.outlineColor || '#fff'
      c.strokeText(text, x, y)
    }
    c.fillStyle = l.color || '#000'
    c.fillText(text, x, y)
  }
}
function fill(c, w, h, g, color) {
  if (!g) return color
  const a = ((g.angle || 0) * Math.PI) / 180,
    dx = Math.cos(a),
    dy = Math.sin(a),
    r = (Math.abs(w * dx) + Math.abs(h * dy)) / 2
  const gradient =
    g.type === 'radial'
      ? c.createRadialGradient(w / 2, h / 2, 0, w / 2, h / 2, Math.hypot(w, h) / 2)
      : c.createLinearGradient(w / 2 - r * dx, h / 2 - r * dy, w / 2 + r * dx, h / 2 + r * dy)
  for (const stop of g.stops) gradient.addColorStop(stop.offset, stop.color)
  return gradient
}
export function shapePath(w, h, shape, r) {
  const p = new Path2D()
  if (shape === 'circle') {
    const a = Math.min(w, h) / 2
    p.arc(w / 2, h / 2, a, 0, Math.PI * 2)
  } else if (shape === 'ellipse') p.ellipse(w / 2, h / 2, w / 2, h / 2, 0, 0, Math.PI * 2)
  else if (shape === 'arch') {
    p.ellipse(w / 2, Math.min(w / 2, h), w / 2, Math.min(w / 2, h), 0, Math.PI, 2 * Math.PI)
    p.lineTo(w, h)
    p.lineTo(0, h)
    p.closePath()
  } else if (shape === 'line') {
    p.moveTo(0, h / 2)
    p.lineTo(w, h / 2)
  } else if (shape === 'star' || shape === 'hexagon') {
    const n = shape === 'star' ? 10 : 6
    for (let i = 0; i < n; i++) {
      const a = (i * 2 * Math.PI) / n - Math.PI / 2,
        radius = n === 10 && i % 2 ? 0.45 : 1
      p.lineTo(((1 + Math.cos(a) * radius) * w) / 2, ((1 + Math.sin(a) * radius) * h) / 2)
    }
    p.closePath()
  } else p.roundRect(0, 0, w, h, shape === 'pill' ? Math.min(w, h) / 2 : (r ?? Math.min(w, h) * 0.16))
  return p
}
export function imageRect(i, l) {
  const ix = i.naturalWidth,
    iy = i.naturalHeight,
    sx = (l.cropX || 0) * ix,
    sy = (l.cropY || 0) * iy
  const sw = l.cropW ? ix * l.cropW : ix - sx,
    sh = l.cropH ? iy * l.cropH : iy - sy
  const ratio = (l.fit === 'contain' ? Math.min : Math.max)(l.width / sw, l.height / sh)
  const dw = (l.fit === 'fill' ? l.width : sw * ratio) * (l.zoom || 1),
    dh = (l.fit === 'fill' ? l.height : sh * ratio) * (l.zoom || 1)
  return [sx, sy, sw, sh, (l.width - dw) * (l.focalX ?? 0.5), (l.height - dh) * (l.focalY ?? 0.5), dw, dh]
}
function channelColor(color) {
  if (typeof color !== 'string' || !/^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/.test(color))
    return [0, 0, 0]
  const digits = color.slice(1)
  const hex = digits.length === 3 ? [...digits].map((d) => d + d).join('') : digits
  return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16))
}
function adjust(c, e) {
  const pixels = c.getImageData(0, 0, c.canvas.width, c.canvas.height),
    data = pixels.data
  const dark = channelColor(e.duotone?.dark || '#102838'),
    light = channelColor(e.duotone?.light || '#f9ebae')
  const gain = (e.brightness ?? 1) * 2 ** (e.exposure || 0)
  for (let i = 0; i < data.length; i += 4) {
    const y = 0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]
    for (let k = 0; k < 3; k++) {
      const x = y + (data[i + k] - y) * (e.saturation ?? 1)
      const v = Math.max(0, Math.min(255, (x * gain - 127.5) * (e.contrast ?? 1) + 127.5))
      data[i + k] = e.duotone ? dark[k] + ((light[k] - dark[k]) * v) / 255 : v
    }
  }
  c.putImageData(pixels, 0, 0)
}
function surfaceFor(l, scale) {
  const { width: w, height: h } = l
  const s = Math.min(scale, 8192 / w, 8192 / h, Math.sqrt(16000000 / (w * h)))
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.ceil(w * s))
  canvas.height = Math.max(1, Math.ceil(h * s))
  const ctx = canvas.getContext('2d')
  ctx.scale(canvas.width / w, canvas.height / h)
  return ctx
}

function drawImage(c, l, img, scale) {
  if (!img) return
  const e = l.effects
  const hasEffects = !!(
    e &&
    (e.duotone || e.exposure || e.brightness != null || e.contrast != null || e.saturation != null)
  )
  const hasShadow = !!(l.shadow || e?.shadow)
  const hasRadius = !!(l.cornerRadius && l.mask?.kind !== 'clip-shape')
  if (!hasEffects && !hasShadow && !hasRadius) {
    c.save()
    c.beginPath()
    c.rect(0, 0, l.width, l.height)
    c.clip()
    c.drawImage(img, ...imageRect(img, l))
    c.restore()
    return
  }
  const ctx = surfaceFor(l, scale)
  if (hasRadius) ctx.clip(shapePath(l.width, l.height, 'rect', l.cornerRadius))
  ctx.drawImage(img, ...imageRect(img, l))
  if (hasEffects) adjust(ctx, e)
  c.drawImage(ctx.canvas, 0, 0, l.width, l.height)
  ctx.canvas.width = 0
}

// Blur only the matte alpha. Sliding windows avoid Canvas filter support
// differences between WebKit and Chromium and keep large radii linear.
function blurImageData(pixels, feather) {
  const { data, width, height } = pixels
  const tmp = new Uint8ClampedArray(width * height)
  const radius = Math.max(1, Math.round(feather / 2))
  function pass(lines, length, step, stride, horizontal) {
    const r = Math.min(length - 1, radius)
    for (let line = 0; line < lines; line++) {
      const start = line * step
      let left = 0,
        right = 0,
        sum = 0
      for (let x = 0; x < length; x++) {
        while (right < length && right <= x + r) {
          const i = start + right++ * stride
          sum += horizontal ? data[4 * i + 3] : tmp[i]
        }
        while (left < x - r) {
          const i = start + left++ * stride
          sum -= horizontal ? data[4 * i + 3] : tmp[i]
        }
        const i = start + x * stride
        if (horizontal) tmp[i] = sum / (right - left)
        else data[4 * i + 3] = sum / (right - left)
      }
    }
  }
  for (let i = 0; i < 3; i++) {
    pass(height, width, width, 1, true)
    pass(width, height, 1, width, false)
  }
}

function drawMatte(c, l, img) {
  const { mask: m, width: w, height: h } = l
  const { width, height } = c.canvas
  if (m.kind === 'gradient') {
    const radial = m.direction === 'radial'
    const vertical = !m.direction || m.direction === 'down' || m.direction === 'up'
    const reverse = m.direction === 'left' || m.direction === 'up'
    const dx = vertical ? 0 : w,
      dy = vertical ? h : 0
    const extent = radial ? Math.min(w, h) / 2 : dx + dy
    const gradient = radial
      ? c.createRadialGradient(w / 2, h / 2, 0, w / 2, h / 2, extent)
      : c.createLinearGradient(reverse ? dx : 0, reverse ? dy : 0, reverse ? 0 : dx, reverse ? 0 : dy)
    gradient.addColorStop(Math.max(0, 1 - (m.feather || extent) / extent), '#000')
    gradient.addColorStop(1, 'transparent')
    c.fillStyle = gradient
    c.fillRect(0, 0, w, h)
    return
  }
  if (m.kind === 'text-clip') {
    const size = m.fontSize || 48
    const lines = (m.text || '').split(/\r\n?|\n/)
    c.font = font(m, size)
    c.letterSpacing = (m.letterSpacing || 0) + 'px'
    c.textBaseline = 'middle'
    for (const [i, text] of lines.entries()) {
      const dir = direction(text, m.direction)
      c.direction = dir
      const align = m.align || 'center'
      const right =
        align === 'right' || (align === 'start' && dir === 'rtl') || (align === 'end' && dir === 'ltr')
      c.textAlign = align === 'center' ? 'center' : right ? 'right' : 'left'
      const y = h / 2 + (i - (lines.length - 1) / 2) * size * (m.lineHeight || 1.2)
      c.fillText(text, align === 'center' ? w / 2 : right ? w : 0, y, w)
    }
  } else if (m.kind === 'clip-shape') {
    c.fill(shapePath(w, h, m.shape, l.cornerRadius))
  } else if (img) {
    if (m.kind === 'subject' && l.kind === 'image') c.drawImage(img, ...imageRect(img, l))
    else c.drawImage(img, 0, 0, w, h)
  }
  if (!img && !m.feather) return
  const pixels = c.getImageData(0, 0, width, height)
  const { data } = pixels
  if (img) {
    let gray = true
    if (m.kind === 'alpha') {
      for (let i = 0; i < data.length; i += 4) {
        if (data[i + 3] !== 255 || data[i] !== data[i + 1] || data[i] !== data[i + 2]) {
          gray = false
          break
        }
      }
    }
    if (gray) for (let i = 0; i < data.length; i += 4) data[i + 3] *= data[i] / 255
  }
  if (m.feather) blurImageData(pixels, m.feather * Math.sqrt((width * height) / (w * h)))
  c.putImageData(pixels, 0, 0)
}

function applyLayerMask(c, l, images, scale, draw) {
  const { mask: m, width: w, height: h } = l
  if (!m || m.kind === 'none') return draw(c)
  if (m.kind === 'clip-shape' && !m.feather && l.kind !== 'group' && !l.shadow && !l.effects?.shadow) {
    const path = shapePath(w, h, m.shape, l.cornerRadius)
    if (m.invert) path.rect(0, 0, w, h)
    c.clip(path, m.invert ? 'evenodd' : 'nonzero')
    return draw(c)
  }
  const content = surfaceFor(l, scale)
  let matte
  try {
    content.save()
    draw(content)
    content.restore()
    matte = surfaceFor(l, scale)
    drawMatte(matte, l, ['subject', 'alpha'].includes(m.kind) ? images.get(m.maskSrc) : undefined)
    content.resetTransform()
    content.globalCompositeOperation = m.invert ? 'destination-out' : 'destination-in'
    content.drawImage(matte.canvas, 0, 0)
    c.drawImage(content.canvas, 0, 0, w, h)
  } finally {
    content.canvas.width = 0
    if (matte) matte.canvas.width = 0
  }
}
export function resolved(l, byId, stopId) {
  let x = l.x + l.width / 2,
    y = l.y + l.height / 2,
    rotation = l.rotation || 0,
    opacity = l.opacity ?? 1,
    locked = !!l.locked,
    visible = l.visible !== false,
    blendMode = l.blendMode
  for (
    let p = byId.get(l.parentId), n = 0;
    p && (!stopId || p.id !== stopId) && n < 32;
    p = byId.get(p.parentId), n++
  ) {
    const a = ((p.rotation || 0) * Math.PI) / 180,
      cx = p.x + p.width / 2,
      cy = p.y + p.height / 2,
      dx = x - cx,
      dy = y - cy
    x = cx + dx * Math.cos(a) - dy * Math.sin(a)
    y = cy + dx * Math.sin(a) + dy * Math.cos(a)
    rotation += p.rotation || 0
    opacity *= p.opacity ?? 1
    locked ||= !!p.locked
    visible &&= p.visible !== false
    if (!blendMode || blendMode === 'normal') blendMode = p.blendMode
  }
  return { ...l, x: x - l.width / 2, y: y - l.height / 2, opacity, rotation, visible, locked, blendMode }
}
export function paint(canvas, scene, images, icons, zoneMap, options) {
  const a = scene.artboard,
    scale = options.scale || 1
  canvas.width = Math.max(1, Math.round(a.width * scale))
  canvas.height = Math.max(1, Math.round(a.height * scale))
  const c = canvas.getContext('2d')
  c.scale(scale, scale)
  if (!options.transparent) {
    c.fillStyle = '#fff'
    c.fillRect(0, 0, a.width, a.height)
    c.fillStyle = fill(c, a.width, a.height, a.backgroundGradient, a.backgroundColor || '#fff')
    c.fillRect(0, 0, a.width, a.height)
  }
  const byId = new Map(scene.layers.map((l) => [l.id, l]))
  // Unmasked groups keep their existing flat paint order. A masked group
  // composites its descendants once, in group-local coordinates.
  const stacks = new Map()
  for (const raw of scene.layers) {
    if (raw.kind === 'group' && (!raw.mask || raw.mask.kind === 'none')) continue
    let parent = byId.get(raw.parentId)
    for (let n = 0; parent && n < 32 && (!parent.mask || parent.mask.kind === 'none'); n++)
      parent = byId.get(parent.parentId)
    if (!stacks.has(parent?.id)) stacks.set(parent?.id, [])
    stacks.get(parent?.id).push(raw)
  }
  function drawStack(c, parentId) {
    for (const raw of stacks.get(parentId) || []) {
      const l = resolved(raw, byId, parentId)
      if (!l.visible || !l.opacity || l.id === options.editing) continue
      const w = l.width,
        h = l.height
      c.save()
      c.globalAlpha = l.opacity
      c.globalCompositeOperation = l.blendMode && l.blendMode !== 'normal' ? l.blendMode : 'source-over'
      c.translate(l.x + w / 2, l.y + h / 2)
      c.rotate((l.rotation * Math.PI) / 180)
      c.translate(-w / 2, -h / 2)
      const shadow = l.shadow || l.effects?.shadow
      if (shadow) {
        c.shadowColor = shadow.color || '#0006'
        c.shadowOffsetX = (shadow.x || 0) * scale
        c.shadowOffsetY = (shadow.y || 0) * scale
        c.shadowBlur = (shadow.blur || 0) * scale
      }
      const blur = l.effects?.blur || l.blur
      if (blur) c.filter = 'blur(' + blur * scale + 'px)'
      applyLayerMask(c, l, images, scale, (c) => {
        if (l.kind === 'group') {
          c.translate(-raw.x, -raw.y)
          drawStack(c, raw.id)
        } else if (l.kind === 'text') drawText(c, l)
        else if (l.kind === 'image') drawImage(c, l, images.get(l.src), scale)
        else if (l.kind === 'icon') {
          c.scale(w / 24, h / 24)
          c.lineWidth = l.strokeWidth || 2
          c.lineJoin = 'round'
          c.lineCap = 'round'
          c.strokeStyle = l.color || '#000'
          c.stroke(new Path2D(icons[l.iconName || l.name]))
        } else {
          const p = shapePath(w, h, l.kind, l.cornerRadius || 0)
          if (l.backdropBlur) {
            c.save()
            c.clip(p)
            c.resetTransform()
            c.filter = 'blur(' + l.backdropBlur * scale + 'px)'
            c.drawImage(c.canvas, 0, 0)
            c.restore()
          }
          if (l.kind !== 'line') {
            c.fillStyle = fill(c, w, h, l.fillGradient, l.fill || 'transparent')
            c.fill(p)
          }
          if (l.strokeWidth || l.kind === 'line') {
            c.strokeStyle = l.stroke || l.fill || '#000'
            c.lineWidth = l.strokeWidth || 2
            c.stroke(p)
          }
        }
      })
      c.restore()
    }
  }
  drawStack(c)
  if (options.zones) {
    c.setLineDash([10, 7])
    c.lineWidth = 2
    for (const z of zoneMap[a.safeZonePreset] || []) {
      const box = [z.x * a.width, z.y * a.height, z.width * a.width, z.height * a.height]
      c.fillStyle = z.kind === 'danger' ? '#ee51272b' : '#ffb02026'
      c.fillRect(...box)
      c.strokeStyle = '#e77d36'
      c.strokeRect(...box)
    }
  }
}

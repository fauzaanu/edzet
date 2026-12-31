import type { BackgroundSpec, CutSegment, OutroSpec } from './types'

export const variants = {
  'emerald-bloom':'Emerald Bloom',
  'minimal-stamp':'Minimal Stamp',
  'split-reveal':'Split Reveal',
  'spotlight-glow':'Spotlight Glow',
  'glass-pill':'Glass Pill',
} as const

export function normalizeOutro(spec?: OutroSpec | null): Required<OutroSpec> {
  const ms = spec?.durationMs ?? 0
  return {
    enabled:spec?.enabled === true,
    variant:spec?.variant && Object.hasOwn(variants, spec.variant) ? spec.variant : 'emerald-bloom',
    theme:spec?.theme === 'light' || spec?.theme === 'dark' ? spec.theme : 'backdrop',
    durationMs:ms > 0 && Number.isFinite(ms) ? Math.min(4000, Math.max(1500, Math.round(ms))) : 2400,
    title:spec?.title?.trim() || 'Made with Edzet',
    subtitle:spec?.subtitle?.trim() ?? 'edzet.com',
  }
}

export function outroDuration(spec?: OutroSpec | null) {
  return spec?.enabled ? normalizeOutro(spec).durationMs : 0
}

// Timeline positions are source milliseconds followed by real-time end card milliseconds.
export function outputTime(segments: CutSegment[], duration: number, position: number, outroMs: number) {
  const content = segments.reduce((sum,s) => {
    if (s.action === 'cut') return sum
    const speed = s.action === 'speed' ? Math.max(1,s.speed) : 1
    return sum + Math.round(Math.max(0, Math.min(position, s.srcEndMs) - s.srcStartMs) / speed)
  }, 0)
  return content + Math.min(outroMs, Math.max(0, position - duration))
}

const clamp = (t:number) => Math.max(0, Math.min(1,t))
export const dissolve = (ms:number) => 1 - (1 - clamp(ms / 280)) ** 3

// Mirror edzet_render_outro_frame in 1080-unit, top-down coordinates. The
// backdrop lives below the transparent bitmap, just as it does in Core Image.
export function drawOutro(ctx:CanvasRenderingContext2D, logo:HTMLImageElement, spec:Required<OutroSpec>,
  background:BackgroundSpec, elapsed:number, miniature:boolean) {
  const { variant, title, subtitle, theme } = spec
  const t = clamp(elapsed / spec.durationMs)
  const ramp = (a:number,b:number) => clamp((t-a)/(b-a))
  const ease = (a:number,b:number) => 1 - (1-ramp(a,b)) ** 3
  const smooth = (a:number,b:number) => {
    const u = ramp(a,b)
    return u < .5 ? 4*u**3 : 1 - 4*(1-u)**3
  }
  const spring = (a:number,b:number) => {
    const u = ramp(a,b)-1
    return 1 + 2.70158*u**3 + 1.70158*u**2
  }
  const pulse = .88 + .12*Math.sin(t*Math.PI*2)
  const stamp = variant === 'minimal-stamp', split = variant === 'split-reveal'
  const spot = variant === 'spotlight-glow', pill = variant === 'glass-pill'
  const luminance = background.colors.reduce((sum,color) => {
    const n = parseInt(color.slice(1),16)
    return sum + .2126*(n>>16) + .7152*((n>>8)&255) + .0722*(n&255)
  },0) / (255 * background.colors.length)
  const light = theme === 'light' || (!spot && theme === 'backdrop' && luminance > .62)
  const { width,height } = ctx.canvas
  const portrait = height > width
  const scale = Math.min(width,height)/1080
  ctx.clearRect(0,0,width,height)
  ctx.save()
  if (theme !== 'backdrop' || spot) {
    const gradient = spot && !light
      ? ctx.createRadialGradient(width/2,height*.46,0,width/2,height/2,Math.max(width,height)*.78)
      : ctx.createLinearGradient(0,0,width,height)
    gradient.addColorStop(0,light ? '#f8faf9' : spot ? '#0c1818' : '#0e1818')
    gradient.addColorStop(1,light ? '#ebf1ee' : spot ? '#05090a' : '#070c0d')
    ctx.fillStyle = gradient
    ctx.fillRect(0,0,width,height)
  }
  ctx.translate(width/2,height/2)
  const zoom = scale * (miniature ? 1.82 : 1)
  ctx.scale(zoom,zoom)

  function glow(y:number, radius:number, alpha:number) {
    const g = ctx.createRadialGradient(0,y,0,0,y,radius)
    g.addColorStop(0,'#4dffa6')
    g.addColorStop(.44,'#20eebb75')
    g.addColorStop(1,'#14dcc800')
    ctx.globalAlpha = alpha*pulse
    ctx.fillStyle = g
    ctx.fillRect(-radius,y-radius,2*radius,2*radius)
  }
  function mark(x:number,y:number,size:number,alpha:number) {
    ctx.save()
    ctx.globalAlpha = alpha
    ctx.shadowColor = '#0006'
    ctx.shadowBlur = size*.07*zoom
    ctx.shadowOffsetY = size*.032*zoom
    ctx.drawImage(logo,100,100,824,824,x-size/2,y-size/2,size,size)
    if (spot && t >= .2 && t <= .82) {
      ctx.shadowColor = 'transparent'
      ctx.beginPath()
      ctx.roundRect(x-size/2,y-size/2,size,size,186/824*size)
      ctx.clip()
      const center = x+size*(smooth(.2,.82)-.5)*2
      const sheen = ctx.createLinearGradient(center-size*.3,y-size*.1,center+size*.3,y+size*.1)
      sheen.addColorStop(0,'#fff0')
      sheen.addColorStop(.5,'#ffffff65')
      sheen.addColorStop(1,'#fff0')
      ctx.fillStyle = sheen
      ctx.fill()
    }
    ctx.restore()
  }
  function surface(w:number,h:number,r:number,alpha:number) {
    ctx.save()
    ctx.globalAlpha = alpha
    ctx.beginPath()
    ctx.roundRect(-w/2,-h/2,w,h,r)
    if (pill) {
      ctx.shadowColor = light ? '#0003' : '#0007'
      ctx.shadowBlur = 42*zoom
      ctx.shadowOffsetY = 18*zoom
    }
    ctx.fillStyle = light ? (pill ? '#ffffffdb' : '#fafbfaf0') : (pill ? '#101f20c7' : '#0d1616e6')
    ctx.fill()
    ctx.strokeStyle = light ? '#10212124' : '#91ffd447'
    ctx.lineWidth = 1.75
    ctx.stroke()
    ctx.restore()
  }
  const font = (portrait ? 60 : 56) * (pill ? (portrait ? .8 : .86) : stamp ? .94 : 1)
  const sub = (portrait ? 32 : 29) * (pill ? (portrait ? .86 : .92) : 1)
  function textStyle(secondary:boolean) {
    ctx.font = secondary ? '400 '+sub+'px system-ui' : '600 '+font+'px system-ui'
    ctx.letterSpacing = (secondary ? sub*(stamp ? .08 : .04) : font*(stamp ? .04 : -.015))+'px'
    ctx.fillStyle = secondary ? (light ? '#4c625f' : '#9cb6b0') : (light ? '#0e1c1b' : '#f4faf8')
  }
  const horizontal = pill || (split && !portrait)
  const textT = split ? ease(.24,.56) : stamp ? ease(.18,.48) : spot ? ease(.2,.5) : ease(.16,.46)
  const subT = split ? ease(.34,.64) : stamp ? ease(.3,.58) : spot ? ease(.32,.62) : pill ? textT : ease(.28,.58)
  const open = ease(.04,.36), spread = smooth(.14,.52)
  let x = 0, baseline = 0
  let maxWidth = stamp ? 710 : 940
  ctx.textAlign = horizontal ? 'left' : 'center'
  if (horizontal) {
    const size = pill ? (portrait ? 113 : 103) : 178
    const gap = pill ? 30 : 52
    maxWidth = width/zoom*.88-size-gap-100
    textStyle(false)
    const tw = ctx.measureText(title).width
    textStyle(true)
    const block = Math.min(maxWidth, Math.max(tw,ctx.measureText(subtitle).width))
    const start = -(block+size+gap)/2
    x = start + size + gap
    baseline = subtitle ? -sub*.24 : font*.3
    if (pill) {
      const settle = spring(.04,.42)
      ctx.translate(0,81*(1-settle))
      ctx.scale(.9+.1*settle,.9+.1*settle)
      const h = Math.max(size+60,font+(subtitle ? sub*1.65 : 0)+66)
      surface(block+size+gap+98,h,h/2,ease(0,.24))
      mark(start+size/2,0,size,ease(0,.24))
    } else {
      glow(0,454*(.7+.3*spread),open*(light ? .1 : .16))
      mark((start+size/2)*spread,0,size*(.86+.14*open),open)
      x -= (1-spread)*28
    }
  } else if (split) {
    glow(0,454*(.7+.3*spread),open*(light ? .1 : .16))
    mark(0,-103*spread,189*(.84+.16*open),open)
    baseline = 92*spread + 16*(1-textT)
  } else {
    const y = -1080*(spot ? (subtitle ? .075 : .045) : (subtitle ? .08 : .05))
    const size = stamp ? 167 : spot ? 205 : 200
    if (stamp) {
      if (theme === 'backdrop') surface(portrait ? 886 : 778,portrait ? 518 : 497,28,ease(0,.2))
      mark(0,y,size*(1.24-.24*ease(0,.28)),ease(0,.28))
    } else {
      const bloom = ease(0,.52)
      glow(y,spot ? 389*(.75+.25*ease(0,.2)) : 1080*(.28+.34*bloom),spot ? .35*ease(0,.2) : bloom*(light ? .18 : .28))
      mark(0,y,size*(spot ? .76+.24*spring(0,.34) : .68+.32*spring(.02,.38)),ease(0,.2))
    }
    baseline = y+size/2+(stamp ? 73 : spot ? 78 : 80)+(1-textT)*(stamp ? 14 : spot ? 16 : 20)
  }
  textStyle(false)
  ctx.globalAlpha = textT
  ctx.fillText(title,x,baseline,maxWidth)
  if (subtitle) {
    textStyle(true)
    ctx.globalAlpha = subT
    ctx.fillText(subtitle,x,baseline+sub*(pill ? 1.45 : split ? 1.5 : 1.55)+(variant === 'emerald-bloom' ? 12*(1-subT) : 0),maxWidth)
  }
  ctx.restore()
}

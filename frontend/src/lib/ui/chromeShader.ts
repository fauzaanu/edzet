import { setContext } from 'svelte'

export const frameRegistry = Symbol('panel frames')
export type RegisterFrame = (element: HTMLElement) => () => void

// Four narrow triangle strips per panel. The fragment shader never runs over the writing surface.
const vertex = `#version 300 es
uniform vec2 viewport;
uniform vec4 rect;
out vec2 point;
void main() {
  int side = gl_VertexID / 6;
  int v = gl_VertexID % 6;
  vec2 uv = vec2(v == 1 || v == 2 || v == 4, v == 2 || v == 4 || v == 5);
  vec2 size = rect.zw - rect.xy;
  vec2 band = side < 2 ? vec2(size.x, 2.) : vec2(2., size.y);
  point = mix(rect.xy, rect.zw - band, float(side % 2)) + uv * band;
  gl_Position = vec4(point / viewport * vec2(2., -2.) + vec2(-1., 1.), 0., 1.);
}`

const fragment = `#version 300 es
precision highp float;
in vec2 point;
uniform vec4 rect;
uniform vec2 pointer;
uniform vec3 bezel, ridge, haze, acid, phosphor;
out vec4 pixel;
void main() {
  vec2 d = min(point - rect.xy, rect.zw - point);
  float depth = min(d.x, d.y);
  // A separate brushed grain and grazing highlight along each edge.
  vec2 axis = d.x < d.y ? point.yx : point.xy;
  float grain = fract(sin(dot(floor(axis * vec2(.35, 2.)), vec2(1.71, 9.13))) * 167.2);
  float phase = axis.x * .016 + axis.y * .007;
  float bevel = smoothstep(.55, 1.4, depth);
  float gleam = .5 + .5 * cos(phase);
  float light = exp(-length(point - pointer) / 120.);
  vec3 metal = mix(bezel, ridge, .08 * grain + bevel * (.55 + .36 * gleam));
  vec3 glint = mix(haze, phosphor, gleam);
  glint = mix(glint, acid, .42 * pow(gleam, 16.));
  float reflection = .08 + .49 * pow(gleam, 5.) + .52 * light;
  pixel = vec4(mix(metal, glint, min(.88, reflection) * (.42 + .58 * bevel)), .94);
}`

function createRenderer(canvas: HTMLCanvasElement) {
  const gl = canvas.getContext('webgl2', { alpha: true, premultipliedAlpha: false, antialias: false, depth: false })
  const program = gl?.createProgram()
  if (!gl || !program) return
  for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]] as const) {
    const shader = gl.createShader(type)
    if (!shader) { gl.deleteProgram(program); return }
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
    gl.deleteShader(shader)
  }
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) { gl.deleteProgram(program); return }
  gl.useProgram(program)
  const uniform = (name: string) => gl.getUniformLocation(program, name)
  const viewport = uniform('viewport'), pointer = uniform('pointer'), rect = uniform('rect')
  const palette = ['bezel', 'ridge', 'haze', 'acid', 'phosphor'].map(uniform)
  return {
    theme() {
      // Resolve light-dark through the CSS engine, including system theme changes.
      const css = getComputedStyle(canvas)
      const colors = [css.borderTopColor, css.borderRightColor, css.borderBottomColor, css.borderLeftColor, css.color]
      colors.forEach((rgb, i) => {
        const channels = rgb.match(/\d+/g)?.slice(0, 3).map(value => Number(value) / 255)
        if (channels?.length === 3) gl.uniform3fv(palette[i], channels)
      })
    },
    draw(frames: Set<HTMLElement>, x: number, y: number) {
      const box = canvas.getBoundingClientRect()
      if (!box.width || !box.height) return
      const scale = Math.min(devicePixelRatio, 2)
      const width = Math.round(box.width * scale), height = Math.round(box.height * scale)
      if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width
        canvas.height = height
        gl.viewport(0, 0, width, height)
      }
      gl.disable(gl.SCISSOR_TEST)
      gl.clear(gl.COLOR_BUFFER_BIT)
      gl.uniform2f(viewport, box.width, box.height)
      gl.uniform2f(pointer, x - box.x, y - box.y)
      gl.enable(gl.SCISSOR_TEST)
      for (const frame of frames) {
        const r = frame.getBoundingClientRect()
        if (!r.width || !r.height) continue
        const clip = frame.closest('.workspace-scroll')?.getBoundingClientRect() ?? box
        gl.scissor(Math.round((clip.x - box.x) * scale), Math.round((box.bottom - clip.bottom) * scale),
          Math.round(clip.width * scale), Math.round(clip.height * scale))
        gl.uniform4f(rect, r.left - box.x, r.top - box.y, r.right - box.x, r.bottom - box.y)
        gl.drawArrays(gl.TRIANGLES, 0, 24)
      }
    },
    destroy() { gl.deleteProgram(program) },
  }
}

/** Call once during shell initialization and attach the returned action to its sole canvas. */
export function createChromeShader() {
  const frames = new Set<HTMLElement>()
  let observer: ResizeObserver | undefined
  let invalidate = () => {}
  setContext<RegisterFrame>(frameRegistry, frame => {
    frames.add(frame)
    observer?.observe(frame)
    invalidate()
    return () => { observer?.unobserve(frame); frames.delete(frame); invalidate() }
  })

  return (canvas: HTMLCanvasElement) => {
    const shell = canvas.parentElement!
    const disabled = matchMedia('(prefers-reduced-motion: reduce), (forced-colors: active)')
    const scheme = matchMedia('(prefers-color-scheme: dark)')
    let renderer: ReturnType<typeof createRenderer>
    let attempted = false
    let pending = 0, x = -10000, y = -10000
    invalidate = () => {
      if (pending || !renderer || disabled.matches) return
      pending = requestAnimationFrame(() => {
        pending = 0
        if (!canvas.hidden) renderer?.draw(frames, x, y)
      })
    }
    function theme() {
      canvas.hidden = true
      if (disabled.matches || typeof ResizeObserver === 'undefined') return
      if (!attempted) {
        attempted = true
        try { renderer = createRenderer(canvas) } catch { return }
      }
      if (!renderer) return
      canvas.hidden = false
      renderer.theme()
      invalidate()
    }
    function lost(event: Event) {
      event.preventDefault()
      renderer = undefined
      canvas.hidden = true
    }
    function move(event: PointerEvent) {
      x = event.clientX
      y = event.clientY
      invalidate()
    }
    function leave() { x = y = -10000; invalidate() }
    const changes = new MutationObserver(theme)
    changes.observe(shell.closest('.app') ?? shell, { attributes: true, attributeFilter: ['style', 'data-theme'] })
    const workspace = shell.querySelector('.workspace')
    const panels = new MutationObserver(invalidate)
    if (workspace) panels.observe(workspace, { childList: true })
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(invalidate)
      observer.observe(shell)
      if (workspace?.parentElement) observer.observe(workspace.parentElement)
      frames.forEach(frame => observer?.observe(frame))
    }
    const listeners = new AbortController()
    const options = { signal: listeners.signal, passive: true }
    disabled.addEventListener('change', theme, options)
    scheme.addEventListener('change', theme, options)
    canvas.addEventListener('webglcontextlost', lost, { signal: listeners.signal })
    canvas.addEventListener('webglcontextrestored', () => { attempted = false; theme() }, options)
    shell.addEventListener('pointermove', move, options)
    shell.addEventListener('pointerleave', leave, options)
    shell.querySelector('.workspace-scroll')?.addEventListener('scroll', invalidate, options)
    window.addEventListener('resize', invalidate, options)
    theme()
    return { destroy() {
      listeners.abort()
      changes.disconnect()
      panels.disconnect()
      observer?.disconnect()
      cancelAnimationFrame(pending)
      renderer?.destroy()
      invalidate = () => {}
    } }
  }
}

// Bake one translucent reflection for the entire shell. CSS composites it behind
// the controls, so resizing, scrolling and focus changes never require a redraw.
const vertex = `#version 300 es
out vec2 uv;
void main() {
  vec2 p = vec2(gl_VertexID == 1 ? 2. : 0., gl_VertexID == 2 ? 2. : 0.);
  uv = vec2(p.x, 1. - p.y);
  gl_Position = vec4(2. * p - 1., 0., 1.);
}`

const fragment = `#version 300 es
precision highp float;
in vec2 uv;
uniform vec3 phosphor, acid;
out vec4 pixel;
float grain(vec2 cell) {
  vec3 p = fract(vec3(cell.xyx) * .1031);
  p += dot(p, p.yzx + 33.33);
  return fract((p.x + p.y) * p.z) - .5;
}
void main() {
  // Long horizontal tool marks under a broad, angled studio light.
  vec2 cell = vec2(uv.x * 32., floor(gl_FragCoord.y));
  float brush = mix(grain(floor(cell)), grain(floor(cell) + vec2(1., 0.)), fract(cell.x));
  float sweep = cos(9. * uv.x + .9 * uv.y - 1.5);
  float sheen = .047 * sweep + .048 * brush;
  vec2 offset = (uv - vec2(.64, .03)) * vec2(3.7, 1.45);
  float glow = .105 * exp(-dot(offset, offset));
  vec3 light = mix(phosphor, acid, .28 + .18 * sweep);
  float alpha = abs(sheen) + glow;
  pixel = vec4((vec3(max(sheen, 0.)) + light * glow) / max(alpha, .0001), alpha);
}`

function paint(canvas: HTMLCanvasElement) {
  const gl = canvas.getContext('webgl2', { premultipliedAlpha: false, antialias: false, depth: false })
  const program = gl?.createProgram()
  if (!gl || !program) return false
  try {
    for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]] as const) {
      const shader = gl.createShader(type)
      if (!shader) return false
      gl.shaderSource(shader, source)
      gl.compileShader(shader)
      gl.attachShader(program, shader)
      gl.deleteShader(shader)
    }
    gl.linkProgram(program)
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return false
    gl.useProgram(program)
    const css = getComputedStyle(canvas)
    for (const name of ['phosphor', 'acid']) {
      const hex = css.getPropertyValue('--chrome-' + name).trim()
      if (!/^#[a-f\d]{6}$/i.test(hex)) return false
      const rgb = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255)
      gl.uniform3fv(gl.getUniformLocation(program, name), rgb)
    }
    gl.drawArrays(gl.TRIANGLES, 0, 3)
    return !gl.isContextLost()
  } finally {
    gl.deleteProgram(program)
  }
}

export function chromeShader(canvas: HTMLCanvasElement) {
  const shell = canvas.parentElement!
  const disabled = matchMedia('(prefers-reduced-motion: reduce), (forced-colors: active)')
  let url: string | undefined
  let generation = 0

  function reset() {
    generation++
    shell.style.removeProperty('--chrome-reflection')
    if (url) URL.revokeObjectURL(url)
    url = undefined
  }
  function update() {
    reset()
    if (disabled.matches) return
    const current = generation
    try {
      if (!paint(canvas)) return
      canvas.toBlob(blob => {
        if (!blob || current !== generation) return
        url = URL.createObjectURL(blob)
        shell.style.setProperty('--chrome-reflection', 'url("' + url + '")')
      })
    } catch {
      // WebGL or canvas export may be disabled. Keep the CSS material.
    }
  }
  function lost(event: Event) {
    event.preventDefault()
    reset()
  }
  disabled.addEventListener('change', update)
  canvas.addEventListener('webglcontextlost', lost)
  canvas.addEventListener('webglcontextrestored', update)
  update()
  return { destroy() {
    disabled.removeEventListener('change', update)
    canvas.removeEventListener('webglcontextlost', lost)
    canvas.removeEventListener('webglcontextrestored', update)
    reset()
  } }
}

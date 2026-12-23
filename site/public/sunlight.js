// An additive layer only. The desk and its warm CSS light work without WebGL.
;(() => {
  const canvas = document.querySelector('.horizon .sunlight')
  if (!canvas) return
  const gl = canvas.getContext('webgl', {
    alpha: false, antialias: false, depth: false, powerPreference: 'low-power'
  })
  if (!gl) return

  const vertex = `
    attribute vec2 position;
    varying vec2 uv;
    void main() {
      uv = position * vec2(0.5, -0.5) + 0.5;
      gl_Position = vec4(position, 0.0, 1.0);
    }`
  const fragment = `
    precision highp float;
    varying vec2 uv;
    uniform float uTime, uAspect;
    uniform vec2 uSunPos, uShift;

    float hash(vec2 p) {
      vec3 q = fract(p.xyx * vec3(.1031, .1030, .0973));
      q += dot(q, q.yzx + 33.33);
      return fract((q.x + q.y) * q.z);
    }

    float noise(vec2 p) {
      vec2 cell = floor(p);
      vec2 f = fract(p);
      f = f * f * (3.0 - 2.0 * f);
      return mix(mix(hash(cell), hash(cell + vec2(1, 0)), f.x),
                 mix(hash(cell + vec2(0, 1)), hash(cell + 1.0), f.x), f.y);
    }

    // Each drifting cell carries a single softly focused speck.
    float dust(vec2 p) {
      vec2 grid = p * 6.0 + vec2(.032, .064) * uTime;
      vec2 id = floor(grid);
      float seed = hash(id);
      vec2 center = .22 + .56 * vec2(seed, hash(id + 12.3));
      center.x += .09 * sin(uTime * .45 + seed * 31.0);
      float d = length(fract(grid) - center);
      float glow = .5 + .5 * sin(seed * 39.0 + uTime * .81);
      return glow * (1.0 - smoothstep(.002, .023, d));
    }

    void main() {
      vec2 p = (uv - uSunPos - uShift) * vec2(uAspect, 1.0);
      float phase = uTime * .31416;
      // Soft shafts radiate down and left along the photographed shadows.
      vec2 dir = p / max(length(p), .001);
      float angle = dot(dir, vec2(.55, .835));
      float fan = smoothstep(.60, .98, dot(dir, vec2(-.835, .55)));
      float drift = .12 * sin(phase) + uTime * .017;
      float shafts = noise(vec2(angle * 9.0 + drift, 4.1));
      shafts = .68 * shafts + .32 * noise(vec2(angle * 26.0 - drift, 2.6));
      vec2 q = p * 4.0 + vec2(.08, -.05) * uTime;
      float clouds = .57 * noise(q) + .29 * noise(q * 2.1) + .14 * noise(q * 4.3);
      float light = (.025 + .16 * shafts * shafts) * fan * exp(-.65 * length(p));
      light += .075 * smoothstep(.24, .82, clouds) * (.8 + .2 * sin(phase));
      light += .48 * dust(p) * (.3 + .7 * fan);
      gl_FragColor = vec4(vec3(1.0, .76, .39) * light, 1.0);
    }`

  function createRenderer() {
    const program = gl.createProgram()
    for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]]) {
      const shader = gl.createShader(type)
      gl.shaderSource(shader, source)
      gl.compileShader(shader)
      gl.attachShader(program, shader)
      gl.deleteShader(shader)
    }
    gl.linkProgram(program)
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      gl.deleteProgram(program)
      return null
    }
    gl.useProgram(program)
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW)
    const position = gl.getAttribLocation(program, 'position')
    gl.enableVertexAttribArray(position)
    gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 0, 0)
    const time = gl.getUniformLocation(program, 'uTime')
    const shift = gl.getUniformLocation(program, 'uShift')
    const aspect = gl.getUniformLocation(program, 'uAspect')
    gl.uniform2f(gl.getUniformLocation(program, 'uSunPos'), .92, .06)
    return (seconds, x, y) => {
      gl.viewport(0, 0, canvas.width, canvas.height)
      gl.uniform1f(aspect, canvas.width / canvas.height)
      gl.uniform1f(time, seconds)
      gl.uniform2f(shift, x, y)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
    }
  }

  let draw = createRenderer()
  if (!draw) return
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const hero = canvas.closest('.opening')
  let visible = !('IntersectionObserver' in window)
  let frame, previous, seconds = 0
  let x = 0, y = 0, targetX = 0, targetY = 0

  function animate(now) {
    frame = requestAnimationFrame(animate)
    if (previous !== undefined && now - previous < 1000 / 24) return
    const dt = Math.min((now - (previous ?? now)) / 1000, .1)
    previous = now
    seconds += dt
    const ease = 1 - Math.exp(-dt * 2.4)
    x += (targetX - x) * ease
    y += (targetY - y) * ease
    draw(seconds, x, y)
  }

  function refresh() {
    cancelAnimationFrame(frame)
    previous = undefined
    if (!draw || !visible || document.hidden) return
    const { clientWidth: w, clientHeight: h } = canvas
    if (!w || !h) return
    // The photograph stays full resolution. Limit only the diffuse light layer.
    const scale = Math.min(devicePixelRatio || 1, 1.75, Math.sqrt(900000 / (w * h)))
    canvas.width = Math.round(w * scale)
    canvas.height = Math.round(h * scale)
    if (reduced.matches) draw(0, 0, 0)
    else frame = requestAnimationFrame(animate)
  }

  hero.addEventListener('pointermove', event => {
    if (event.pointerType !== 'mouse' || reduced.matches || !visible) return
    targetX = (event.clientX / innerWidth - .5) * .009
    targetY = (event.clientY / innerHeight - .5) * .016
  })
  hero.addEventListener('pointerleave', () => { targetX = targetY = 0 })
  canvas.addEventListener('webglcontextlost', event => {
    event.preventDefault()
    draw = null
    refresh()
  })
  canvas.addEventListener('webglcontextrestored', () => {
    draw = createRenderer()
    refresh()
  })
  document.addEventListener('visibilitychange', refresh)
  reduced.addEventListener('change', refresh)
  window.addEventListener('resize', refresh)
  if ('IntersectionObserver' in window) {
    new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      refresh()
    }).observe(canvas)
  } else refresh()
})()

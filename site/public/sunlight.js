// Daylight-style dappled window light, swaying foliage shadows, and subtle tactile grain.
;(() => {
  const canvas = document.querySelector('.opening > .sunlight')
  if (!canvas) return
  const gl = canvas.getContext('webgl', {
    alpha: false,
    antialias: false,
    depth: false,
    powerPreference: 'low-power'
  })
  if (!gl) return

  const vertex = `
    attribute vec2 position;
    varying vec2 uv;
    void main() {
      uv = position * vec2(0.5, -0.5) + 0.5;
      gl_Position = vec4(position, 0.0, 1.0);
    }`

  // Rendered with CSS mix-blend-mode: multiply over the light hero:
  // white (1.0) = full bright daylight; soft warm-gray (0.72..0.95) = real cast shadow.
  const fragment = `
    precision highp float;
    varying vec2 uv;
    uniform float uTime, uAspect;
    uniform vec2 uShift;

    float hash(vec2 p) {
      vec3 q = fract(p.xyx * vec3(.1031, .1030, .0973));
      q += dot(q, q.yzx + 33.33);
      return fract((q.x + q.y) * q.z);
    }

    float noise(vec2 p) {
      vec2 i = floor(p);
      vec2 f = fract(p);
      f = f * f * (3.0 - 2.0 * f);
      return mix(
        mix(hash(i), hash(i + vec2(1.0, 0.0)), f.x),
        mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), f.x),
        f.y
      );
    }

    float fbm(vec2 p) {
      float v = 0.0;
      float a = 0.55;
      for (int i = 0; i < 4; i++) {
        v += a * noise(p);
        p = p * 2.02 + vec2(4.1, 7.3);
        a *= 0.5;
      }
      return v;
    }

    void main() {
      // Aspect-corrected coordinates with gentle pointer parallax.
      vec2 p = (uv - vec2(0.5, 0.35) + uShift) * vec2(uAspect, 1.0);

      // ~28 deg diagonal sunlight axis (upper-right -> lower-left).
      vec2 rayDir  = normalize(vec2(-0.88, 0.47));
      vec2 rayPerp = vec2(-rayDir.y, rayDir.x);
      float along  = dot(p, rayDir);
      float across = dot(p, rayPerp);

      // Gentle real-time breeze swaying leaves outside the window.
      float breeze = sin(uTime * 0.78 + across * 2.4) * 0.19
                   + sin(uTime * 1.38 - along * 1.6 + 1.1) * 0.085;
      float slowDrift = sin(uTime * 0.34) * 0.26;

      // 1. Soft diagonal window-blind / architectural sun shafts cutting across the room.
      float blindCoord = across * 11.5 + slowDrift + breeze * 0.7 + noise(vec2(across * 2.5, along * 0.7)) * 0.65;
      float slats = smoothstep(-0.35, 0.72, sin(blindCoord));
      float wideBeams = smoothstep(-0.15, 0.85, sin(across * 4.8 - slowDrift * 0.6 + 0.9));
      float lightSlits = clamp(slats * 0.62 + wideBeams * 0.38, 0.0, 1.0);

      // 2. Swaying dappled tree-leaf light gaps (soft elongated sunlit bokeh spots).
      vec2 canopy = vec2(across * 5.2 + breeze * 1.5, along * 1.9 - uTime * 0.06);
      float leavesA = fbm(canopy);
      float leavesB = fbm(canopy * 1.85 + vec2(-breeze * 1.2 + 2.7, uTime * 0.04));
      float leafSpots = smoothstep(0.54, 0.79, leavesA * 0.62 + leavesB * 0.38);

      // Combine bright sunlit gaps vs. cast shadow canopy.
      float sunlit = clamp(lightSlits * 0.68 + leafSpots * 0.62, 0.0, 1.0);
      float shadowPattern = 1.0 - sunlit;

      // 3. Daylight-style directional falloff: open airy light on the left, deeper cast shadow on the right.
      float rightShade = smoothstep(0.10, 0.98, uv.x * 0.88 + uv.y * 0.24);
      // Fade shadow away smoothly once entering the lower workspace dark band.
      float lowerFade = 1.0 - smoothstep(0.56, 0.82, uv.y);

      float ambientShade = rightShade * 0.16;
      float castShadow = shadowPattern * (0.05 + 0.26 * rightShade);
      float totalShadow = (ambientShade + castShadow) * lowerFade;

      // Subtle tactile organic paper/film grain (no harsh digital banding).
      float grain = (hash(gl_FragCoord.xy + fract(uTime) * 7.0) - 0.5) * 0.022 * lowerFade;

      // Pure white where sunlight hits; soft warm-neutral room shadow in shaded zones.
      vec3 shadowTint = vec3(0.955, 0.958, 0.962); // subtle cool-neutral daylight shadow
      vec3 color = mix(vec3(1.0), vec3(0.52, 0.53, 0.52) * shadowTint, clamp(totalShadow, 0.0, 0.42));
      color = clamp(color + grain, 0.0, 1.0);

      gl_FragColor = vec4(color, 1.0);
    }`

  function createRenderer() {
    const program = gl.createProgram()
    for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]]) {
      const shader = gl.createShader(type)
      gl.shaderSource(shader, source)
      gl.compileShader(shader)
      if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
        console.warn('sunlight shader compile error:', gl.getShaderInfoLog(shader))
        gl.deleteShader(shader)
        gl.deleteProgram(program)
        return null
      }
      gl.attachShader(program, shader)
      gl.deleteShader(shader)
    }
    gl.linkProgram(program)
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      console.warn('sunlight shader link error:', gl.getProgramInfoLog(program))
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
    return (seconds, x, y) => {
      gl.viewport(0, 0, canvas.width, canvas.height)
      gl.uniform1f(aspect, canvas.width / Math.max(canvas.height, 1))
      gl.uniform1f(time, seconds)
      gl.uniform2f(shift, x, y)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
    }
  }

  let draw = createRenderer()
  if (!draw) return
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const hero = canvas.closest('.opening')
  let visible = true
  let frame, previous, seconds = 2.4
  let x = 0, y = 0, targetX = 0, targetY = 0

  function animate(now) {
    frame = requestAnimationFrame(animate)
    const dt = Math.min((now - (previous ?? now)) / 1000, 0.08)
    previous = now
    seconds += dt
    const ease = 1 - Math.exp(-dt * 3.5)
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
    const scale = Math.min(devicePixelRatio || 1, 1.5, Math.sqrt(1200000 / (w * h)))
    canvas.width = Math.max(1, Math.round(w * scale))
    canvas.height = Math.max(1, Math.round(h * scale))
    if (reduced.matches) draw(2.4, 0, 0)
    else frame = requestAnimationFrame(animate)
  }

  hero.addEventListener('pointermove', event => {
    if (event.pointerType !== 'mouse' || reduced.matches || !visible) return
    targetX = (event.clientX / innerWidth - 0.5) * 0.04
    targetY = (event.clientY / innerHeight - 0.5) * 0.03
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
    }).observe(hero)
  }
  refresh()
})()

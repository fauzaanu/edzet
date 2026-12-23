// One fixed conductor, six agent hubs and their parallel sub-agents.
// Each beat starts a delegation and completes a different hub's return.
;(() => {
  const section = document.getElementById('ai-first')
  const canvas = section?.querySelector('.ai-first-bg')
  if (!canvas) return

  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const stacked = matchMedia('(max-width: 820px)')
  const beatSeconds = 1.65
  const stillBeat = 0.52

  const screenVertex = `
    attribute vec2 aPosition;
    void main() {
      gl_Position = vec4(aPosition, 0.0, 1.0);
    }`

  const fieldFragment = `
    #ifdef GL_FRAGMENT_PRECISION_HIGH
      precision highp float;
    #else
      precision mediump float;
    #endif
    uniform vec2 uSize;
    uniform vec2 uCore;
    uniform float uScale;
    uniform float uClock;

    void main() {
      vec2 p = (gl_FragCoord.xy - uCore * uSize) / uScale;
      float r = length(p);
      // One agent finishes on every whole beat.
      float sinceReturn = fract(uClock);
      float wave = r - 0.014 - 0.205 * sinceReturn;
      float ring = exp(-abs(wave) * 310.0) * (1.0 - sinceReturn);
      float arrival = min(sinceReturn, (1.0 - sinceReturn) * 2.0);
      float breath = 1.0 + 0.08 * cos(2.094395 * uClock) + 0.18 * exp(-arrival * 7.0);

      // Hot centre, broad amber scattering and a fine diffraction streak.
      vec3 gold = vec3(1.0, 0.61, 0.22);
      vec3 light = vec3(1.0, 0.95, 0.78) * (1.0 - smoothstep(0.012, 0.015, r));
      light += gold * (1.45 * exp(-r * 82.0) + 0.38 * exp(-r * 11.0)) * breath;
      light += gold * (0.32 * exp(-abs(p.y) * 530.0 - r * 10.0) + ring * 0.33);
      float band = p.y - 0.28 * p.x;
      light += vec3(0.009, 0.094, 0.081) * exp(-6.0 * band * band - 2.7 * r);

      vec2 grain = fract(gl_FragCoord.xy * vec2(0.06711, 0.00584));
      float noise = fract(52.982 * fract(grain.x + grain.y)) - 0.5;
      gl_FragColor = vec4(light + noise * min(0.032, light.g), 1.0);
    }`

  const swarmVertex = `
    precision highp float;
    attribute vec4 aLane;
    attribute vec3 aParticle;
    uniform vec2 uSize;
    uniform vec2 uCore;
    uniform float uClock;
    uniform float uScale;
    uniform float uDpr;
    varying mediump vec3 vLight;

    const float PI = 3.14159265;
    const vec3 gold = vec3(1.0, 0.65, 0.23);
    const vec3 mint = vec3(0.11, 0.94, 0.76);

    void main() {
      float angle = aLane.x;
      float beat = mod(uClock + aLane.y, 6.0);
      float branch = aLane.z;
      float strand = aLane.w;
      float age = aParticle.x;
      bool trail = age >= 0.0;
      float phase = uClock * PI / 3.0;
      float seed = 0.5 + 0.5 * sin(angle * 7.0 + branch * 13.0);
      float drift = sin(phase + angle);
      float theta = angle + 0.055 * drift;
      vec2 axis = vec2(cos(theta), sin(theta));
      vec2 side = vec2(-axis.y, axis.x);
      vec3 hub = vec3(axis * (0.183 + 0.012 * sin(angle * 3.0 + phase)), 0.08 * sin(theta));
      vec3 path;
      vec3 color;
      float energy;
      float size;

      if (branch > 2.0) {
        // One pin and two soft layers per hub. Flash at handoff and synthesis.
        float handoff = exp(-7.0 * abs(beat - 1.0));
        float result = exp(-7.0 * abs(beat - 5.0));
        path = hub;
        color = mix(mint, gold, 0.23 + 0.7 * handoff);
        size = strand * (1.0 + 0.17 * (handoff + result));
        energy = age * (1.0 + 1.5 * (handoff + result));
      } else {
        // Each wake samples the same journey slightly behind its leader.
        // Dust traces the routes even during the pauses between assignments.
        bool primary = branch > 1.0;
        float t = beat - max(age, 0.0) * (primary ? 0.52 : 1.0);
        float head = trail ? exp(-age * 28.0) : 0.0;
        float scatter = aParticle.y;
        float spark = 0.0;
        float taper;

        if (primary) {
          // Beat 0–1 goes out. Beat 5–6 brings the merged result home on
          // the opposite side of the same spoke.
          bool returning = strand < 0.0;
          float progress = returning ? mod(t, 6.0) - 5.0 : t;
          float u = trail ? clamp(progress, 0.0, 1.0) : fract(-age + uClock * 0.5);
          if (returning) u = 1.0 - u;
          taper = sin(PI * u);
          float bow = sign(strand) * (0.024 + 0.021 * abs(strand) + 0.008 * drift);
          path = hub * u + vec3(side * (bow + scatter * 0.04), 0.11 * strand) * taper;
          color = returning ? mix(mint, gold, 1.0 - u) : gold;
        } else {
          // Beats 1–5. Siblings launch at different times, turn at their
          // own apex, and converge on exactly the hub they came from.
          float start = 1.0 + 0.97 * seed + 0.17 * (1.0 + strand);
          float end = 5.0 - 0.69 * (1.0 - seed) - 0.17 * (1.0 - strand);
          float progress = (t - start) / (end - start);
          float u = trail ? clamp(progress, 0.0, 1.0) : fract(-age + uClock / 3.0);
          float arc = PI * u;
          taper = sin(arc);
          float twist = 0.69 * branch + 0.31 * sin(phase + angle + arc);
          float reach = (0.169 + 0.081 * seed + 0.009 * strand) * taper;
          float curl = sin(2.0 * arc) * (0.044 + 0.013 * strand);
          float width = reach * sin(twist) + curl + scatter * 0.045 * taper;
          float depth = 0.17 * sin(arc + angle + branch * 2.8) + 0.09 * strand;
          path = hub + vec3(axis * reach * cos(twist) + side * width, depth * taper);
          color = mix(vec3(0.015, 0.86, 0.4), vec3(0.34, 0.91, 1.0), seed);
          spark = head * exp(-abs(u - 0.5) * 38.0);
          color = mix(color, vec3(0.88, 1.0, 0.82), spark);
        }

        float blur = smoothstep(0.15, 0.43, abs(path.z));
        size = 3.2 + 6.0 * head + 10.0 * blur + 1.5 * aParticle.z + 7.0 * spark;
        bool mist = !trail && aParticle.z > 0.95;
        if (mist) size = 22.0;
        energy = trail ? (0.32 * (1.0 - age) + 0.88 * head + 1.08 * spark)
                       : (mist ? 0.031 : 0.36 * aParticle.z * aParticle.z);
        energy *= smoothstep(0.0, 0.16, taper) / (1.0 + 4.0 * blur);
      }

      // Cull sleeping wakes instead of blending invisible points at their hub.
      if (energy <= 0.0) {
        gl_Position = vec4(2.0, 2.0, 0.0, 1.0);
        gl_PointSize = 1.0;
        vLight = vec3(0.0);
        return;
      }
      float perspective = 1.58 / (1.58 - path.z);
      vec2 stretch = vec2(1.0, min(1.39, 0.96 * uSize.y / uScale));
      vec2 position = uCore + path.xy * stretch * perspective * uScale / uSize;
      gl_Position = vec4(position * 2.0 - 1.0, 0.0, 1.0);
      gl_PointSize = size * perspective * uDpr * clamp(uScale / uDpr / 650.0, 0.58, 1.25);
      vLight = color * energy;
    }`

  const swarmFragment = `
    precision mediump float;
    varying mediump vec3 vLight;
    void main() {
      vec2 p = 2.0 * gl_PointCoord - 1.0;
      float r2 = dot(p, p);
      float glow = exp(-7.0 * r2) + 0.08 * exp(-2.5 * r2);
      gl_FragColor = vec4(vLight * glow, 1.0);
    }`

  // Six staggered hubs. Each has four delegation filaments, four returns
  // and eight sub-agent loops with four filaments apiece.
  function particles() {
    const wake = 138, dust = 216, branches = 8, filaments = 4
    const offsets = [0, 3, 1, 4, 2, 5]
    const perHub = (branches + 2) * filaments * (wake + dust) + 3
    const data = new Float32Array(offsets.length * perHub * 7)
    let state = 12345, index = 0
    function random() {
      state = (state * 16807) % 2147483647
      return state / 2147483647
    }
    offsets.forEach((offset, i) => {
      const angle = (i + 0.23) * Math.PI / 3
      function add(branch, strand, age, scatter, brightness) {
        data[index++] = angle
        data[index++] = offset
        data[index++] = branch
        data[index++] = strand
        data[index++] = age
        data[index++] = scatter
        data[index++] = brightness
      }
      // Marker layers encode diameter and brightness in place of strand and age.
      add(3, 16, 3.5, 0, 0)
      add(3, 44, 0.47, 0, 0)
      add(3, 108, 0.12, 0, 0)
      function ribbon(branch, strand) {
        for (let j = 0; j < wake; j++) add(branch, strand, j / wake, 0, random())
        for (let j = 0; j < dust; j++) add(branch, strand, -random(), (random() * 2 - 1) ** 5, random())
      }
      for (let f = 0; f < filaments; f++) {
        const spread = (f + 0.5) / filaments
        ribbon(2, spread)  // delegation
        ribbon(2, -spread) // return
        for (let b = 0; b < branches; b++) {
          ribbon(2 * b / (branches - 1) - 1, 2 * spread - 1)
        }
      }
    })
    return data
  }

  function shader(type, source) {
    const handle = gl.createShader(type)
    if (!handle) throw new Error('Cannot allocate shader')
    gl.shaderSource(handle, source)
    gl.compileShader(handle)
    if (!gl.getShaderParameter(handle, gl.COMPILE_STATUS)) {
      const message = gl.getShaderInfoLog(handle)
      gl.deleteShader(handle)
      throw new Error(message)
    }
    return handle
  }

  function pass(vertex, fragment, data, attributes) {
    const program = gl.createProgram()
    if (!program) throw new Error('Cannot allocate program')
    for (const [type, source] of [[gl.VERTEX_SHADER, vertex], [gl.FRAGMENT_SHADER, fragment]]) {
      const handle = shader(type, source)
      gl.attachShader(program, handle)
      gl.deleteShader(handle)
    }
    gl.linkProgram(program)
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
      const message = gl.getProgramInfoLog(program)
      gl.deleteProgram(program)
      throw new Error(message)
    }
    const buffer = gl.createBuffer()
    if (!buffer) throw new Error('Cannot allocate vertex buffer')
    gl.bindBuffer(gl.ARRAY_BUFFER, buffer)
    gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW)
    const stride = attributes.reduce((sum, [, size]) => sum + size, 0)
    const count = data.length / stride
    const layout = attributes.map(([name, size]) => [gl.getAttribLocation(program, name), size])
    const uniform = name => gl.getUniformLocation(program, name)
    const resolution = uniform('uSize'), core = uniform('uCore'), scale = uniform('uScale')
    const clock = uniform('uClock'), dpr = uniform('uDpr')

    return mode => {
      gl.useProgram(program)
      gl.bindBuffer(gl.ARRAY_BUFFER, buffer)
      let offset = 0
      for (const [location, size] of layout) {
        gl.enableVertexAttribArray(location)
        gl.vertexAttribPointer(location, size, gl.FLOAT, false, stride * 4, offset * 4)
        offset += size
      }
      gl.uniform2f(resolution, canvas.width, canvas.height)
      gl.uniform2f(core, stacked.matches ? 0.5 : 0.73, 0.5)
      gl.uniform1f(scale, Math.min(canvas.height * 0.96, canvas.width * (stacked.matches ? 0.84 : 0.51)))
      gl.uniform1f(clock, currentBeat)
      if (mode === gl.POINTS) gl.uniform1f(dpr, ratio)
      gl.drawArrays(mode, 0, count)
      for (const [location] of layout) gl.disableVertexAttribArray(location)
    }
  }

  let gl, field, swarm, ratio, frame = 0, last = 0, currentBeat = stillBeat
  let visible = !('IntersectionObserver' in window)

  function render(now) {
    frame = 0
    const dt = last ? Math.min((now - last) / 1000, 0.06) : 0
    last = now
    if (!reduced.matches) currentBeat = (currentBeat + dt / beatSeconds) % 6

    gl.disable(gl.BLEND)
    field(gl.TRIANGLES)
    gl.enable(gl.BLEND)
    gl.blendFunc(gl.ONE, gl.ONE)
    swarm(gl.POINTS)
    if (!gl.isContextLost()) section.classList.add('has-swarm')
    if (!reduced.matches) frame = requestAnimationFrame(render)
  }

  function refresh() {
    cancelAnimationFrame(frame)
    frame = last = 0
    if (!visible || document.hidden) return
    if (gl === undefined) setup()
    if (!swarm || gl.isContextLost()) return
    const { width, height } = canvas.getBoundingClientRect()
    if (!width || !height) return
    ratio = Math.min(devicePixelRatio || 1, 1.75, Math.sqrt(3600000 / (width * height)))
    const w = Math.round(width * ratio), h = Math.round(height * ratio)
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w
      canvas.height = h
    }
    gl.viewport(0, 0, w, h)
    if (reduced.matches) currentBeat = stillBeat
    frame = requestAnimationFrame(render)
  }

  function setup() {
    try {
      gl = canvas.getContext('webgl', { alpha: false, depth: false, antialias: false })
      if (!gl) return
      field = pass(screenVertex, fieldFragment, new Float32Array([-1, -1, 3, -1, -1, 3]), [['aPosition', 2]])
      swarm = pass(swarmVertex, swarmFragment, particles(), [['aLane', 4], ['aParticle', 3]])
    } catch (error) {
      if (!gl?.isContextLost()) console.warn('Edzet AI artwork unavailable', error)
      gl = null
    }
  }

  canvas.addEventListener('webglcontextlost', event => {
    event.preventDefault()
    cancelAnimationFrame(frame)
    field = swarm = null
    section.classList.remove('has-swarm')
  })
  canvas.addEventListener('webglcontextrestored', () => {
    gl = undefined
    refresh()
  })
  document.addEventListener('visibilitychange', refresh)
  window.addEventListener('resize', refresh)
  if (reduced.addEventListener) reduced.addEventListener('change', refresh)
  else reduced.addListener(refresh)
  if ('ResizeObserver' in window) new ResizeObserver(refresh).observe(canvas)
  if ('IntersectionObserver' in window) {
    new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      refresh()
    }).observe(section)
  }
  refresh()
})()

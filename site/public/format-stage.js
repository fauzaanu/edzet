// Keep each sample's text in one place. The terminal reads the same data as the previews.
const stage = document.querySelector('.file-pair')
const find = selector => stage.querySelector(selector)
const tabs = [...stage.querySelectorAll('[role=tab]')]
const views = [...stage.querySelectorAll('.format-view')]
const source = find('.format-source')
const play = find('.format-play')
const progress = find('.elapsed')
const prompt = find('.format-prompt code')
const reduced = matchMedia('(prefers-reduced-motion: reduce)')
const nodes = [...stage.querySelectorAll('[data-node]')]
const title = node => find(`[data-page="${node.dataset.node}"] h3`).textContent

function browserFile() {
  const active = find('[data-node][aria-current]')
  const links = nodes.map((node, i) => {
    const indent = '  '.repeat([0, 1, 2, 1][i])
    return `${indent}- [${node.dataset.node}] [${title(node)}](${node.dataset.url})${node === active ? ' *(active)*' : ''}`
  })
  return `kind: browser
title: Market & Standards
active_node: ${active.dataset.node}
zoom: 1
viewport: responsive
---

## Trail

${links.join('\n')}

## Annotations

### [n3] ${title(nodes[2])}
> "${find('.summary mark').textContent}"
<!-- edzet-anchor: {"id":"c1","node":"n3","selector":"main .summary p","color":"amber"} -->
${find('#trail-note p').textContent}`
}

function briefFile() {
  const [lead, route] = views[1].querySelectorAll('p')
  return `kind: article
title: Brief
edzet_layout:
  dialect: 2
  profile: english
---

FIELD NOTES / 04 · SUMMIT TEAM

# ${find('.brief-view h3').textContent}

${lead.textContent}

## ${find('.brief-view h4').textContent}

${route.textContent}

> ${find('.brief-view blockquote').textContent}

[Verified trail · W3C](${nodes[2].dataset.url})`
}

// Vault spreadsheets store one address<TAB>value per non-empty cell.
const rows = [...views[2].querySelectorAll('tbody tr')].map(row =>
  [...row.querySelectorAll('td')].map(cell => cell.textContent.replaceAll(',', '')))
const quarters = rows.slice(1, -1)
const amounts = quarters.map(row => Number(row[1]))
const peak = Math.max(...amounts)
find('.sheet-view [data-match]').textContent = amounts.reduce((sum, value) => sum + value, 0).toLocaleString('en-US')
for (const [label, value] of quarters) {
  const bar = document.createElement('div')
  bar.dataset.label = label
  bar.dataset.value = '$' + Number(value) / 1000 + 'k'
  bar.style.height = 100 * Number(value) / peak + '%'
  find('.chart-bars').append(bar)
}
rows.at(-1)[1] = find('.formula span').textContent
function sheetFile() {
  return `kind: spreadsheet
title: Revenue
workbook:
  sheets:
    - name: Summit
      charts:
        - {id: q4, type: column, range: A1:B5,
           title: Quarterly revenue}
---

## Summit

${rows.map(([a, b], i) => `A${i + 1}\t${a}\nB${i + 1}\t${b}`).join('\n')}`
}

function canvasFile() {
  const [first, second] = views[3].querySelectorAll('p')
  const objects = [
    { id: 'a', type: 'card', cardKind: 'document', docId: 'brief', title: 'Summit brief', x: 30, y: 132, width: 160, height: 136 },
    { id: 'b', type: 'note', text: first.textContent, x: 310, y: 16, width: 160, height: 136, rotation: 3, style: { fill: '#ffe69c' } },
    { id: 'c', type: 'note', text: second.textContent, x: 310, y: 248, width: 160, height: 136, rotation: -4, style: { fill: '#cdf3e0' } },
    ...['b', 'c'].map((id, i) => ({ id: 'to-' + id, type: 'connector', from: { objectId: 'a', x: 190, y: 200 }, to: { objectId: id, x: 310, y: i ? 315 : 85 } }))
  ]
  return `kind: canvas
title: Review
---

\`\`\`edzet-canvas
{"version":1,"objects":[
  ${objects.map(object => JSON.stringify(object)).join(',\n  ')}
]}
\`\`\``
}

function posterFile() {
  return `kind: article
title: Poster
html_css: |
  article { background: #f8eed6; color: #074c3a; padding: 5%; }
  h1 { font: 4em/1 serif; }
  .poster-art {
    aspect-ratio: 1.14;
    background: ${getComputedStyle(find('.poster-art')).getPropertyValue('--art').trim()};
  }
  p { display: flex; justify-content: space-between; }
---

<article>
  <span>FIELDWORK / 04</span>
  <h1>Open ground</h1>
  <div class="poster-art"></div>
  <p>Autumn summit <span>24 OCT</span></p>
</article>`
}

function deckFile() {
  const stats = [...views[5].querySelectorAll('.slide-stats p')]
  return `kind: presentation
title: Launch
deck:
  design: 2
  size: "16:9"
---

<!-- slide {"id":"cover","layout":"title"} -->
# Autumn summit

---

<!-- slide {"id":"results","layout":"stat"} -->
# Summit in numbers

${stats.map(stat => `- **${stat.firstChild.textContent}** ${stat.lastChild.textContent}`).join('\n')}

---

# Questions`
}

const files = [browserFile, briefFile, sheetFile, canvasFile, posterFile, deckFile]

// A small lexer for the YAML, Markdown and embedded snippets in these six buffers.
function highlight(line, text) {
  if (/^---|^\x60\x60\x60|^<!--/.test(text)) line.className = 'quiet'
  if (/^#/.test(text)) line.className = 'head'
  if (/^>/.test(text)) line.className = 'quote'
  if (/^\s*(?:- )?[\w_]+: /.test(text)) line.className = 'value'
  const tokens = /https?:\/\/[^)]+|=SUM\([^)]+\)|"[^"]*"|\[n\d\]|\*\(active\)\*|<\/?[a-z0-9]+>|\b[\w-]+(?=:)|\b[A-Z]\d(?=\t)|#[a-f\d]{6}|\b\d+(?:\.\d+)?\b/g
  let start = 0
  for (const match of text.matchAll(tokens)) {
    const token = match[0]
    const span = document.createElement('span')
    span.className = token.startsWith('http') ? 'url'
      : token.startsWith('=') ? 'formula-token'
      : /^[\d#[]/.test(token) ? 'number'
      : token.startsWith('"') && text[match.index + token.length] !== ':' ? 'value' : 'key'
    span.textContent = token
    line.append(text.slice(start, match.index), span)
    start = match.index + token.length
  }
  line.append(text.slice(start))
}

let index = 0
let elapsed = 0
let sweep = 1
let visible = false
let stopped = reduced.matches
let hovering = false
let override = false
let frame, previous, field
const duration = 5600

function display(next, animate = true) {
  const before = views[index]
  const view = views[next]
  const tab = tabs[next]
  const name = tab.getAttribute('aria-label')
  const moving = animate && !reduced.matches
  index = next
  elapsed = 0
  progress.style.strokeDashoffset = 1
  tabs.forEach((button, i) => {
    button.setAttribute('aria-selected', String(i === index))
    button.tabIndex = i === index ? 0 : -1
    views[i].getAnimations().forEach(animation => animation.cancel())
    views[i].hidden = i !== index
    views[i].inert = i !== index
  })
  find('#format-panes').setAttribute('aria-labelledby', tab.id)
  find('.file-sample-bar strong').textContent = name.slice(0, -6)
  find('.format-kind').textContent = view.dataset.kind
  const file = '---\nedzet: 1\n' + files[index]()
  const lines = file.split('\n')
  const node = find('[data-node][aria-current]')
  const target = index === 0 && node.dataset.node !== 'n3' ? node : view.querySelector('[data-match]')
  const match = target.dataset.match || '*(active)*'
  const cursor = Math.max(0, lines.findIndex(line => line.includes(match)))
  const elements = lines.map((text, i) => {
    const line = document.createElement('code')
    highlight(line, text)
    if (i === cursor) line.classList.add('is-linked')
    return line
  })
  source.replaceChildren(...elements)
  prompt.textContent = 'cat ' + (name.includes(' ') ? '"' + name + '"' : name)
  find('.format-status span').textContent = name
  find('.format-status small').textContent = lines.length + 'L, ' + new TextEncoder().encode(file).length + 'B'
  find('.format-status strong').textContent = (cursor + 1) + ':' + lines[cursor].length
  find('.format-command').textContent = ':e ' + name.replaceAll(' ', '\\ ')
  revealCursor()
  if (!moving) return

  sweep = 0
  if (before !== view) {
    before.hidden = false
    const exit = before.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 240, easing: 'ease-in' })
    exit.onfinish = () => { if (before.inert) before.hidden = true }
    view.animate([{ opacity: .15, transform: 'translateY(5px) scale(.987)' }, { opacity: 1, transform: 'none' }],
      { duration: 410, easing: 'cubic-bezier(.2,0,0,1)' })
    prompt.getAnimations().forEach(animation => animation.cancel())
    prompt.animate([{ clipPath: 'inset(0 100% 0 0)' }, { clipPath: 'inset(0)' }],
      { duration: 360, easing: `steps(${prompt.textContent.length})` })
  }
  elements.forEach((line, i) => line.animate([
    { opacity: .1, transform: 'translateX(-5px)' }, { opacity: 1, transform: 'none' }
  ], { duration: 230, delay: i * 8, fill: 'backwards', easing: 'ease-out' }))
  pulse(target, elements[cursor])
}

function pulse(...regions) {
  for (const region of regions) {
    region.animate([{ boxShadow: '0 0 0 0 #54e8ac00' }, { boxShadow: '0 0 0 3px #54e8acba, 0 0 18px #54e8ac80' }, {}],
      { duration: 1050, delay: 250, easing: 'ease-in-out' })
  }
}

function revealCursor() {
  const active = find('.is-linked')
  source.scrollTop = 0
  const overflow = active.getBoundingClientRect().bottom - source.getBoundingClientRect().bottom
  if (overflow <= 0) return
  // Align the top edge to a whole row, even when a URL wraps across rows.
  const style = getComputedStyle(source)
  const height = parseFloat(style.lineHeight)
  source.scrollTop = Math.ceil(overflow / height) * height + parseFloat(style.paddingTop)
}

function choose(i) {
  stopped = true
  display((i + tabs.length) % tabs.length)
  sync()
}
tabs.forEach((button, i) => button.addEventListener('click', () => choose(i)))
find('.format-files').addEventListener('keydown', event => {
  if (event.altKey || event.ctrlKey || event.metaKey) return
  const offsets = { ArrowRight: 1, ArrowDown: 1, j: 1, ArrowLeft: -1, ArrowUp: -1, k: -1, Home: -index, End: tabs.length - 1 - index }
  if (!Object.hasOwn(offsets, event.key)) return
  event.preventDefault()
  choose(index + offsets[event.key])
  tabs[index].focus({ preventScroll: true })
})
stage.addEventListener('trailchange', () => {
  if (index === 0) display(0)
})
stage.addEventListener('pointerenter', event => {
  if (event.pointerType === 'mouse') {
    hovering = true
    override = false
  }
})
stage.addEventListener('pointerleave', () => { hovering = false })
stage.addEventListener('focusin', () => { override = false })
stage.addEventListener('click', event => {
  if (event.target.closest('button.format-play')) return
  stopped = true
  sync()
})
play.addEventListener('click', () => {
  stopped = !stopped
  override = !stopped
  sync()
})
reduced.addEventListener('change', () => {
  stopped = reduced.matches
  if (stopped) {
    stage.getAnimations({ subtree: true }).forEach(animation => animation.cancel())
    for (const view of views) view.hidden = view.inert
  }
  sync()
})

function tick(now) {
  const dt = Math.max(0, Math.min(now - previous, 100))
  previous = now
  if (!stopped && (override || (!hovering && !stage.contains(document.activeElement)))) {
    elapsed += dt
    if (elapsed >= duration) display((index + 1) % tabs.length)
    progress.style.strokeDashoffset = 1 - elapsed / duration
  }
  sweep = Math.min(1, sweep + dt / 1050)
  if (field) field(dt, sweep)
  if (field || !stopped) frame = requestAnimationFrame(tick)
}

function sync() {
  play.toggleAttribute('data-stopped', stopped)
  play.setAttribute('aria-label', stopped ? 'Play slideshow' : 'Pause slideshow')
  cancelAnimationFrame(frame)
  if (!visible || document.hidden || reduced.matches) return
  field ??= makeField(find('.format-field'))
  previous = performance.now()
  frame = requestAnimationFrame(tick)
}

display(0, false)
new ResizeObserver(revealCursor).observe(source)
document.addEventListener('visibilitychange', sync)
let firstVisit = true
new IntersectionObserver(([entry]) => {
  visible = entry.isIntersecting
  if (visible && firstVisit) {
    firstVisit = false
    if (!reduced.matches && index === 0) pulse(find('#trail-note'), find('.is-linked'))
  }
  sync()
}).observe(find('#format-panes'))
sync()

// Draw at CSS resolution. Opaque panes cover most of the field, so only the
// narrow strip at the seam needs the more expensive moving filaments.
function makeField(canvas) {
  const gl = canvas.getContext('webgl', { alpha: false, antialias: false, depth: false })
  if (!gl) return false
  const program = gl.createProgram()
  function attach(type, code) {
    const shader = gl.createShader(type)
    gl.shaderSource(shader, code)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
    gl.deleteShader(shader)
  }
  attach(gl.VERTEX_SHADER, `
    attribute vec2 vertex;
    varying vec2 uv;
    void main() {
      gl_Position = vec4(vertex, 0., 1.);
      uv = vertex * .5 + .5;
    }`)
  attach(gl.FRAGMENT_SHADER, `
    precision mediump float;
    varying vec2 uv;
    uniform float clock, sweep, stacked;
    uniform vec2 mouse;
    void main() {
      vec2 p = mix(uv, vec2(1. - uv.y, uv.x), stacked) - .5;
      float glow = exp(-7. * length(uv - mouse));
      float wave = p.x - (sweep - .5) * 1.5 + .05 * sin(9. * p.y - sweep * 7.);
      float flash = exp(-18. * abs(wave)) * sin(sweep * 3.14159);
      float light = .5 + .32 * sin(8. * p.x + 4. * p.y + clock * .55);
      vec3 col = mix(vec3(.91,.94,.87), vec3(.46,.91,.72), light * .62 + flash + glow * .24);
      if (abs(p.x) < .08) {
        float energy = exp(-abs(p.x) * 43.);
        col = mix(col, vec3(.02,.62,.42), energy * .72);
        for (int i = 0; i < 5; i++) {
          float f = float(i);
          float flow = p.y * 13. - clock * 1.25 + f * 1.3;
          float strand = p.x + (.01 + flash * .012) * sin(flow)
            + .004 * sin(p.y * 27. + f + clock) + (mouse.x - .5) * .009;
          float ray = exp(-abs(strand) * 850.);
          float spark = pow(.5 + .5 * cos(flow * 2. + f * 1.2), 12.);
          col += vec3(.53,1.,.83) * ray * (.23 + spark + flash);
        }
      }
      gl_FragColor = vec4(col + vec3(.12,.26,.17) * flash, 1.);
    }`)
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    canvas.hidden = true
    gl.deleteProgram(program)
    return false
  }
  gl.useProgram(program)
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1,-1, 3,-1, -1,3]), gl.STATIC_DRAW)
  const vertex = gl.getAttribLocation(program, 'vertex')
  gl.enableVertexAttribArray(vertex)
  gl.vertexAttribPointer(vertex, 2, gl.FLOAT, false, 0, 0)
  const location = name => gl.getUniformLocation(program, name)
  const time = location('clock'), wave = location('sweep'), pointer = location('mouse')
  const stacked = location('stacked')
  let clock = 0, x = .5, y = .5, targetX = .5, targetY = .5
  const bounds = new ResizeObserver(([entry]) => {
    canvas.width = entry.contentRect.width
    canvas.height = entry.contentRect.height
    gl.viewport(0, 0, canvas.width, canvas.height)
    gl.uniform1f(stacked, canvas.height > canvas.width ? 1 : 0)
  })
  bounds.observe(canvas)
  const panes = canvas.parentElement
  panes.addEventListener('pointermove', event => {
    const rect = panes.getBoundingClientRect()
    targetX = (event.clientX - rect.left) / rect.width
    targetY = 1 - (event.clientY - rect.top) / rect.height
  })
  panes.addEventListener('pointerleave', () => { targetX = targetY = .5 })
  canvas.addEventListener('webglcontextlost', () => {
    canvas.hidden = true
    bounds.disconnect()
    field = false
  })
  return (dt, sweep) => {
    clock += dt / 1000
    x += (targetX - x) * (1 - Math.exp(-dt / 140))
    y += (targetY - y) * (1 - Math.exp(-dt / 140))
    gl.uniform1f(time, clock)
    gl.uniform1f(wave, sweep)
    gl.uniform2f(pointer, x, y)
    gl.drawArrays(gl.TRIANGLES, 0, 3)
  }
}

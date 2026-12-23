// The static site uses the same Lucide glyphs as the desktop components.
/* ISC License

Copyright (c) 2026 Lucide Icons and Contributors

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

---

For icons derived from Feather
The MIT License (MIT)

Copyright (c) 2013-present Cole Bemis

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE. */
;(() => {
  const studio = document.querySelector('.demo-wrap .project .studio')
  if (!studio) return
  const playback = studio.closest('.demo-wrap').querySelector('.studio-playback')
  const glyphs = {
    "file-text": '<path d="M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"/><path d="M14 2v5a1 1 0 0 0 1 1h5"/><path d="M10 9H8"/><path d="M16 13H8"/><path d="M16 17H8"/>',
    "sheet": '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><line x1="3" x2="21" y1="9" y2="9"/><line x1="3" x2="21" y1="15" y2="15"/><line x1="9" x2="9" y1="9" y2="21"/><line x1="15" x2="15" y1="9" y2="21"/>',
    "vector-square": '<path d="M17.055 4.533a24 24 0 00-10.11 0"/><path d="M19.467 17.055a24 24 0 000-10.11"/><path d="M4.533 6.945a24 24 0 000 10.11"/><path d="M6.945 19.467a24 24 0 0010.11 0"/><circle cx="19" cy="19" r="2"/><circle cx="19" cy="5" r="2"/><circle cx="5" cy="19" r="2"/><circle cx="5" cy="5" r="2"/>',
    "pen-tool": '<path d="m18 13-.654-4.736a4 4 0 00-2.756-3.266l-9.163-2.9a2 2 0 00-2.017.493l-.82.819a2 2 0 00-.492 2.017l2.9 9.163a4 4 0 003.266 2.756L13 18"/><path d="M18.648 12.352a1.205 1.205 0 011.704 0l1.296 1.296a1.205 1.205 0 010 1.704l-6.296 6.296a1.205 1.205 0 01-1.704 0l-1.296-1.296a1.205 1.205 0 010-1.704z"/><path d="m3 3 6.586 6.586"/><circle cx="11" cy="11" r="2"/>',
    "presentation": '<path d="M2 3h20"/><path d="M21 3v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V3"/><path d="m7 21 5-5 5 5"/>',
    "globe": '<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>',
    "bot": '<path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/>',
    "clipboard-check": '<rect width="8" height="4" x="8" y="2" rx="1" ry="1"/><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/><path d="m9 14 2 2 4-4"/>',
    "image": '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>',
    "clock": '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
    "loader": '<path d="M12 2v4"/><path d="m16.2 7.8 2.9-2.9"/><path d="M18 12h4"/><path d="m16.2 16.2 2.9 2.9"/><path d="M12 18v4"/><path d="m4.9 19.1 2.9-2.9"/><path d="M2 12h4"/><path d="m4.9 4.9 2.9 2.9"/>',
    "check": '<path d="M20 6 9 17l-5-5"/>',
    "wrench": '<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.106-3.105c.32-.322.863-.22.983.218a6 6 0 0 1-8.259 7.057l-7.91 7.91a1 1 0 0 1-2.999-3l7.91-7.91a6 6 0 0 1 7.057-8.259c.438.12.54.662.219.984z"/>',
    "loader-circle": '<path d="M21 12a9 9 0 1 1-6.219-8.56"/>',
    "chevron-right": '<path d="m9 18 6-6-6-6"/>',
    "pen-line": '<path d="M13 21h8"/><path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"/>',
    "rotate-ccw": '<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>',
    "pause": '<rect x="14" y="3" width="5" height="18" rx="1"/><rect x="5" y="3" width="5" height="18" rx="1"/>',
    "play": '<path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"/>',
  }
  const icon = (name, size, stroke = 1.75) =>
    `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none"
      stroke="currentColor" stroke-width="${stroke}" stroke-linecap="round" stroke-linejoin="round">${glyphs[name]}</svg>`
  const provider = (id, size) =>
    `<svg width="${size}" height="${size}" aria-hidden="true"><use href="#i-${id}"/></svg>`

  // DocumentTree order and file kinds in the Q4 Launch Review capture.
  const files = {
    doc: ['Q4 Operations Brief', 'file-text'],
    sheet: ['Revenue &amp; Costs', 'sheet'],
    board: ['Q4 Launch &amp; Operations', 'vector-square'],
    design: ['Annual Summit Poster', 'pen-tool'],
    slides: ['Q4 Stakeholder Review', 'presentation'],
    report: ['Executive Report', 'file-text', 'Revenue is forecast to rise 20% to MVR 1.20m. Operating margin is expected to reach 28%.'],
    web: ['Market &amp; Standards', 'globe'],
    agenda: ['Speaker Schedule', 'file-text', '19 November, Malé\n\n08:30   Doors open\n09:00   Welcome\n09:15   Q4 review\n10:00   Panel discussion'],
    access: ['Venue Access Checklist', 'file-text', '7 October\n\nConfirm the step-free route from the entrance to the stage and seating areas.\n\nReserve MVR 24,000 for live captions.'],
    invite: ['ދަޢުވަތުނާމާ', 'file-text', 'ނޮވެމްބަރު 19 ވަނަ ދުވަހު މާލޭގައި ބާއްވާ އަހަރީ ސަމިޓަށް މަރުޙަބާ.'],
  }
  const projects = `<div class="sd-projects" role="group" aria-label="Projects · Q4 Launch Review">
    <div class="sd-files">${Object.entries(files).map(([key, [name, kind]]) =>
      `<button type="button" data-file="${key}" title="${name}">
        ${icon(kind, 15)}<bdi dir="auto">${name}</bdi>
        ${key === 'web' ? '<span class="sd-count" aria-hidden="true">0</span>' : ''}
        <span class="sd-glow" aria-hidden="true"></span>
      </button>`).join('')}
    </div>
  </div>`

  // RunActivity groups consecutive calls, then inserts each delegated task
  // at its call site. A live SubagentCard has no result snippet.
  const tasks = [
    ['clipboard-check', 'Review', 'codex', 'GPT-5', 'Check the Q4 forecast', 'MVR 1.20m revenue at a 28% margin.'],
    ['bot', 'General', 'claude', 'Sonnet', 'Update the bilingual brief', 'Updated both languages and the budget.'],
    ['image', 'Image', 'antigravity', 'Gemini', 'Refresh the deck and poster', 'Used the summit artwork in both files.'],
  ]
  const states = {
    queued: ['clock', 'Queued'], running: ['loader', 'Running'], done: ['check', 'Done'],
  }
  function card([roleIcon, role, harness, model, title, result], state) {
    const [glyph, label] = states[state]
    return `<article class="sd-agent" aria-label="Sub-agent: ${title}">
      <div class="sd-top">${icon(roleIcon, 13, 1.9)}<span class="sd-title" dir="auto">${title}</span>
        <span class="sd-badge ${state}">${icon(glyph, 11, 2.4)}${label}</span>
      </div>
      <div class="sd-meta">${provider(harness, 13)}<span dir="auto">${model}</span><span>${role}</span></div>
      ${state === 'done' ? `<p dir="auto">${result}</p>` : ''}
      <div class="sd-actions">${state !== 'queued' ? '<span>Open thread</span>' : ''}${state !== 'done' ? '<span>Cancel task</span>' : ''}</div>
    </article>`
  }
  function toolGroup(running) {
    return `<div class="sd-tools">${icon('wrench', 14, 1.8)}<span>2 tool calls</span>
      <span>${running ? 'edzet_get_document' : 'edzet_list_documents, edzet_get_document'}</span>
      <span class="sd-badge ${running ? 'running' : 'done'}">
        ${running ? icon('loader-circle', 11, 2.4) + 'Running' : icon('check', 11, 2.8) + 'Done'}
      </span>${icon('chevron-right', 12, 2)}
    </div>`
  }
  const identity = `<div class="sd-identity"><span>${provider('claude', 16)}</span>Sonnet<time>just now</time></div>`
  const chat = `<div class="sd-chat" role="group" aria-label="Chat · Q4 Launch Review">
    <div class="sd-timeline">
      <div class="sd-thread">
        <div class="sd-bubble" dir="auto">Check the Q4 forecast. Update the brief in Dhivehi and English, then refresh the deck and poster.</div>
        <div class="sd-turn">${identity}<div class="sd-activity"></div></div>
      </div>
    </div>
  </div>`

  // ThaanaEditor renders changes within the paragraph. InlineSlip owns
  // the review bar underneath it, after the agent releases the document.
  const review = `<div class="sd-review">
    <div class="sd-target">Forecast costs are MVR 864,000. That leaves MVR 36,000 under the approved ceiling for access services and contingency. Present the quote to the steering group <del>next week.</del> <ins>on 7 October.</ins></div>
    <div class="sd-slip">
      <span>1/1 kept</span><span>${icon('pen-line', 14)}Refine the result</span>
      <span>${icon('rotate-ccw', 14, 1.9)}</span><span>Discard</span><span>${icon('check', 14, 1.9)}Apply</span>
    </div>
  </div>`

  // Keep the original workspace pixels, including native toolbar, grid,
  // artboard, notes and status areas. Masthead is docked beside Projects,
  // so skip the 44px undocked title row. Chat folds for wide editors.
  const views = {
    doc: `<div class="sd-paragraph"></div>${review}<div class="sd-reading">Reading</div>`,
    sheet: '<div class="sd-grid"></div><div class="sd-tabs"></div>',
    slides: '<div class="sd-ribbon"></div><div class="sd-strip"></div><div class="sd-slide"></div><div class="sd-notes"></div>',
    design: '<div class="sd-layers"></div><div class="sd-artboard"></div><div class="sd-zoom"></div><div class="sd-inspector"></div>',
    board: '<div class="sd-canvas"></div><div class="sd-canvas-status"></div>',
    web: '',
  }
  for (const [key, [name, , body]] of Object.entries(files)) {
    if (!body) continue
    const count = (name + ' ' + body).split(/\s+/).length
    const isThaana = /[\u0780-\u07BF]/.test(name + body)
    const dirAttr = isThaana ? 'dir="rtl" lang="dv"' : 'dir="auto"'
    views[key] = `<div class="sd-page" ${dirAttr}><strong dir="auto">${name}</strong><p dir="auto">${body}</p></div>
      <span class="sd-words">${count} words</span>`
  }

  studio.innerHTML = `<div class="sd-film">
    ${projects}
    <div class="sd-stage">${Object.entries(views).map(([key, html]) =>
      `<div data-view="${key}" role="group" aria-label="${files[key][0]}" hidden>${html}</div>`).join('')}
    </div>
    ${chat}
  </div>`

  const film = studio.querySelector('.sd-film')
  const buttons = film.querySelectorAll('[data-file]')
  const panels = film.querySelectorAll('[data-view]')
  const activity = film.querySelector('.sd-activity')
  const timeline = film.querySelector('.sd-timeline')
  const motion = matchMedia('(prefers-reduced-motion: reduce)')

  // Each entry is held for its own duration. Empty task lists precede delegation.
  const cues = [
    { ms: 1900, file: 'doc', phase: 'read', tasks: [] },
    { ms: 2800, file: 'doc', phase: 'delegate', tasks: ['running', 'queued', 'queued'] },
    { ms: 3500, file: 'sheet', phase: 'forecast', tasks: ['running', 'queued', 'queued'] },
    { ms: 3000, file: 'doc', phase: 'write', tasks: ['done', 'running', 'running'] },
    { ms: 3600, file: 'doc', phase: 'review', tasks: ['done', 'done', 'running'] },
    { ms: 3400, file: 'slides', phase: 'deck', tasks: ['done', 'done', 'running'] },
    { ms: 3300, file: 'design', phase: 'poster', tasks: ['done', 'done', 'running'] },
    { ms: 4800, file: 'doc', phase: 'summary', tasks: ['done', 'done', 'done'] },
  ]
  const still = cues.at(-1)
  function present({ file, phase, tasks: status }) {
    if (film.dataset.file !== file) film.querySelector('.sd-stage').scrollLeft = 0
    film.dataset.phase = phase
    film.dataset.file = file
    film.classList.toggle('sd-wide', files[file][1] !== 'file-text')
    for (const panel of panels) panel.hidden = panel.dataset.view !== file
    for (const button of buttons) {
      const key = button.dataset.file
      button.setAttribute('aria-pressed', key === file)
      button.classList.toggle('sd-busy',
        (key === 'sheet' && status[0] === 'running') ||
        (key === 'doc' && (phase === 'read' || phase === 'write')) ||
        (key === (phase === 'poster' ? 'design' : 'slides') && status[2] === 'running'))
    }
    const summary = phase === 'summary'
    activity.innerHTML = toolGroup(phase === 'read') + status.map((state, i) => card(tasks[i], state)).join('') +
      (summary ? '<div class="sd-reply">Revenue is up <b>20%</b> from Q3. The bilingual brief, slides and poster are ready.</div>' : '')
    timeline.scrollTop = timeline.scrollHeight
  }

  // Scale from the capture's logical pixel grid, independent of the bezel's
  // perspective. Stack the workspace above the two sidebars on small screens.
  function resize(width) {
    const stacked = width < 760
    film.classList.toggle('sd-stacked', stacked)
    const scale = width / (stacked ? 719 : 1420)
    film.style.transform = `scale(${scale})`
    studio.style.height = (stacked ? 1680 : 840) * scale + 'px'
  }
  resize(studio.clientWidth)
  new ResizeObserver(([entry]) => resize(entry.contentRect.width)).observe(studio)

  let index = 0
  let paused = false
  let visible = !('IntersectionObserver' in window)
  let timer
  let deadline
  let remaining

  function sync() {
    if (timer !== undefined) {
      clearTimeout(timer)
      timer = undefined
      remaining = Math.max(0, deadline - performance.now())
    }
    const playing = !paused && visible && !document.hidden && !motion.matches
    film.classList.toggle('sd-playing', playing)
    playback.hidden = motion.matches
    playback.innerHTML = icon(paused ? 'play' : 'pause', 14, 2) + (paused ? 'Play demo' : 'Pause demo')
    if (!playing) return
    deadline = performance.now() + remaining
    timer = setTimeout(() => {
      timer = undefined
      show((index + 1) % cues.length)
    }, remaining)
  }
  function show(next, cue = cues[next]) {
    clearTimeout(timer)
    timer = undefined
    index = next
    remaining = cue.ms
    present(cue)
    sync()
  }
  function reset() {
    paused = motion.matches
    show(paused ? cues.length - 1 : 0)
  }
  for (const button of buttons) button.addEventListener('click', () => {
    paused = true
    const file = button.dataset.file
    const next = cues.findIndex(cue => cue.file === file && (file !== 'doc' || cue.phase === 'review'))
    if (motion.matches || next < 0) show(cues.length - 1, { ...still, file })
    else show(next)
  })
  playback.addEventListener('click', () => {
    paused = !paused
    sync()
  })
  motion.addEventListener('change', reset)
  document.addEventListener('visibilitychange', sync)
  reset()
  if ('IntersectionObserver' in window) {
    new IntersectionObserver(entries => {
      visible = entries.at(-1).isIntersecting
      sync()
    }).observe(studio.closest('.project'))
  }
})()

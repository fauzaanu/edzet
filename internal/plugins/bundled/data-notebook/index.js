import { importTable, quote, vault } from './database.js'
import { createInitialContent, execute, kinds, parse, registerTools, serialize } from './notebook.js'
import { button, el, markdown, renderOutput } from './render.js'

function field(label, value, change) {
  const input = el('input')
  input.dir = 'auto'
  input.value = value || ''
  input.placeholder = label
  input.setAttribute('aria-label', label)
  input.oninput = () => change(input.value)
  return input
}

function editor(api, ctx, book, container) {
  const controller = new AbortController()
  const { signal } = controller
  const dirty = () => ctx.setDirty(true)
  let busy = false
  const editing = new Set()
  const cards = new Map()
  const root = el('div', 'data-notebook')
  root.dir = 'ltr'
  root.lang = 'en'
  const bar = el('header', 'nb-bar')
  const identity = el('div', 'nb-identity')
  const status = el('span', 'nb-status')
  const actions = el('div', 'nb-actions')
  const body = el('div', 'nb-body')
  const canvas = el('div', 'nb-canvas')
  const list = el('div', 'nb-list')
  const add = el('div', 'nb-add')
  const drawer = el('aside', 'nb-drawer')
  drawer.hidden = true
  const tables = el('div', 'nb-tables')
  const feedback = el('div', 'nb-feedback')
  feedback.setAttribute('role', 'status')
  const file = el('input')
  file.type = 'file'
  file.accept = '.csv,.json'
  file.hidden = true
  const importButton = button('Import CSV/JSON', () => file.click(), 'import')
  const toggle = button('SQLite Schema', () => {
    drawer.hidden = !drawer.hidden
    toggle.setAttribute('aria-expanded', String(!drawer.hidden))
    if (!drawer.hidden) void refresh()
    else toggle.focus()
  }, 'schema')
  toggle.setAttribute('aria-expanded', 'false')
  const runAll = button('Run All', () => run(book.cells), 'play')
  runAll.className = 'nb-primary'
  const clear = button('Clear Outputs', () => {
    if (busy) return
    for (const cell of book.cells) delete cell.output
    draw()
    dirty()
  })
  const title = field('Notebook title', book.title, value => { book.title = value; dirty() })
  identity.append(title, status)
  actions.append(runAll, clear, toggle)
  bar.append(identity, actions)
  const drawerBar = el('div', 'nb-row')
  drawerBar.append(el('strong', '', 'SQLite Schema'), button('Refresh schema', refresh, 'refresh', true),
    button('Close schema', () => toggle.click(), 'close', true))
  drawer.append(drawerBar, el('p', '', 'Shared by Data Notebooks in this vault.'), file, importButton, feedback, tables)
  canvas.append(list, add)
  body.append(canvas, drawer)
  root.append(bar, body)
  container.append(root)

  let goStatus = 'Checking', dbStatus = 'Checking', pythonStatus = 'Checking'
  function updateStatus() {
    status.textContent = 'Go ' + goStatus + ' · SQLite ' + dbStatus + ' · Python ' + pythonStatus
  }
  let inventory = 0
  async function runtimes() {
    const request = ++inventory
    try {
      const { go, python } = await api.runtime.status()
      if (signal.aborted || request !== inventory) return
      goStatus = go.ready ? 'Ready' : 'Unavailable'
      pythonStatus = python.ready ? 'Ready' : python.installed ? 'Unavailable' : 'Not installed'
      updateStatus()
      return python
    } catch {
      if (signal.aborted || request !== inventory) return
      goStatus = pythonStatus = 'Unavailable'
      updateStatus()
    }
  }

  let revision = 0
  async function refresh() {
    const request = ++revision
    const stale = () => signal.aborted || revision !== request
    try {
      const info = await api.db.info(vault)
      if (stale()) return
      dbStatus = 'Ready'
      updateStatus()
      if (drawer.hidden) return
      tables.replaceChildren()
      if (!info.tables?.length) tables.append(el('p', '', 'Run a SQL cell or import data to create a table.'))
      for (const name of info.tables || []) {
        if (stale() || drawer.hidden) return
        const identifier = quote(name)
        const [count, schema] = await Promise.all([
          api.db.query('SELECT count(*) AS n FROM ' + identifier, [], vault),
          api.db.query('PRAGMA table_info(' + identifier + ')', [], vault),
        ])
        if (stale()) return
        const entry = el('section')
        const label = el('strong', '', name)
        label.dir = 'auto'
        const n = count.rows[0].n
        entry.append(label, el('span', '', n + (n === 1 ? ' row' : ' rows')))
        for (const column of schema.rows) {
          const line = el('div', 'nb-row')
          const key = el('code', '', column.name)
          key.dir = 'auto'
          line.append(key, el('small', '', column.type))
          entry.append(line)
        }
        entry.append(button('Add query', () => insert('sql', 'SELECT * FROM ' + identifier + ' LIMIT 100;'), 'plus'))
        tables.append(entry)
      }
    } catch (error) {
      if (stale()) return
      dbStatus = 'Unavailable'
      updateStatus()
      tables.replaceChildren(el('p', 'nb-error', error.message || error))
    }
  }

  file.onchange = async () => {
    const selected = file.files[0]
    if (!selected || busy) return
    file.value = ''
    importButton.disabled = true
    feedback.textContent = 'Importing…'
    try {
      const name = await importTable(api.db, selected, signal)
      if (signal.aborted) return
      feedback.textContent = 'Imported ' + name
      await refresh()
    } catch (error) {
      if (!signal.aborted) feedback.textContent = error.message || String(error)
    } finally {
      importButton.disabled = false
    }
  }

  function showResult(cell) {
    const { output, badge, card } = cards.get(cell)
    const result = cell.output
    badge.textContent = result?.engine && Number.isFinite(result.runtimeMs) ? result.runtimeMs + ' ms · ' + result.engine : ''
    renderOutput(output, result)
    card.removeAttribute('aria-busy')
  }

  async function run(cells) {
    if (busy || signal.aborted || !cells.length) return
    busy = true
    runAll.disabled = clear.disabled = true
    const controls = [...canvas.querySelectorAll('button:enabled, select, textarea')]
    for (const control of controls) {
      if (control.localName === 'textarea') control.readOnly = true
      else control.disabled = true
    }
    try {
      const python = cells.some(c => c.kind === 'python') ? await runtimes() : null
      for (const cell of cells) {
        if (signal.aborted) return
        const view = cards.get(cell)
        view.card.setAttribute('aria-busy', 'true')
        view.badge.textContent = 'Running…'
        const result = await execute(api, book, cell, python, signal)
        if (signal.aborted) return
        cell.output = result
        if (cell.kind === 'markdown') {
          editing.delete(cell)
          view.preview()
        }
        showResult(cell)
        dirty()
        if (cell.kind === 'sql') void refresh()
      }
    } finally {
      busy = false
      runAll.disabled = clear.disabled = false
      for (const control of controls) {
        if (control.localName === 'textarea') control.readOnly = false
        else control.disabled = false
      }
    }
  }

  function insert(kind, source = '', index = book.cells.length, title = '') {
    if (busy) return
    const cell = { id: crypto.randomUUID(), kind, title, source }
    book.cells.splice(index, 0, cell)
    editing.add(cell)
    draw(cell)
    dirty()
  }

  function makeCard(cell, index) {
    const card = el('article', 'nb-cell')
    const head = el('div', 'nb-head')
    const group = el('div', 'nb-group')
    const tools = el('div', 'nb-tools')
    const badge = el('span', 'nb-timing')
    const output = el('div', 'nb-output')
    const select = el('select')
    select.setAttribute('aria-label', 'Cell kind')
    for (const [value, label] of Object.entries(kinds)) {
      const option = el('option', '', label)
      option.value = value
      select.append(option)
    }
    select.value = cell.kind
    select.onchange = () => {
      cell.kind = select.value
      delete cell.output
      editing.add(cell)
      draw(cell)
      dirty()
    }
    const name = field('Cell title', cell.title, value => { cell.title = value; dirty() })
    group.append(el('span', 'nb-index', String(index + 1).padStart(2, '0')), select, name)
    const md = cell.kind === 'markdown'
    const source = el('textarea', 'nb-source')
    source.dir = md ? 'auto' : 'ltr'
    source.spellcheck = md
    source.value = cell.source
    source.placeholder = md ? 'Write Markdown…' : 'Enter ' + kinds[cell.kind] + '…'
    source.setAttribute('aria-label', kinds[cell.kind] + ' source')
    const resize = () => { source.rows = Math.min(20, Math.max(4, source.value.split('\n').length)) }
    resize()
    source.oninput = () => {
      cell.source = source.value
      if (cell.output) { delete cell.output; showResult(cell) }
      resize()
      dirty()
    }
    source.onkeydown = event => {
      if (event.isComposing || busy) return
      if (event.key === 'Enter' && event.shiftKey) {
        event.preventDefault()
        void run([cell])
      } else if (event.key === 'Tab' && !event.shiftKey && !event.metaKey && !event.ctrlKey && !event.altKey) {
        event.preventDefault()
        const { selectionStart: from, selectionEnd: to } = source
        const indent = cell.kind === 'python' ? '    ' : '  '
        const selected = source.value.slice(from, to)
        source.setRangeText(indent + selected.replaceAll('\n', '\n' + indent), from, to, selected ? 'select' : 'end')
        source.dispatchEvent(new Event('input'))
      }
    }

    const prose = el('div')
    const edit = button('Edit', () => {
      if (editing.has(cell)) editing.delete(cell)
      else editing.add(cell)
      preview()
      if (editing.has(cell)) source.focus()
    })
    function preview() {
      const show = md && !editing.has(cell)
      source.hidden = show
      prose.hidden = !show
      if (show) prose.replaceChildren(markdown(cell.source))
      const label = show ? 'Edit' : 'Preview'
      edit.title = label
      edit.setAttribute('aria-label', label)
      edit.textContent = label
    }
    if (md) tools.append(edit)
    preview()
    const play = button('Run', () => run([cell]), 'play')
    play.title = 'Run cell (Shift+Enter)'
    play.className = 'nb-run'
    const move = delta => {
      if (busy) return
      book.cells.splice(index, 1)
      book.cells.splice(index + delta, 0, cell)
      draw(cell)
      dirty()
    }
    const up = button('Move up', () => move(-1), 'up', true)
    const down = button('Move down', () => move(1), 'down', true)
    up.disabled = index === 0
    down.disabled = index === book.cells.length - 1
    tools.append(play, up, down,
      button('Duplicate', () => insert(cell.kind, cell.source, index + 1, cell.title), 'copy', true),
      button('Delete', () => {
        if (busy) return
        book.cells.splice(index, 1)
        editing.delete(cell)
        draw()
        dirty()
      }, 'delete', true))
    head.append(group, badge, tools)
    card.append(head, source, prose, output)
    cards.set(cell, { card, source, output, badge, preview })
    showResult(cell)
    return card
  }

  function draw(focus) {
    cards.clear()
    list.replaceChildren(...book.cells.map(makeCard))
    if (focus) {
      const { source, card } = cards.get(focus)
      card.scrollIntoView({ block: 'nearest' })
      if (!source.hidden) source.focus({ preventScroll: true })
    }
  }

  for (const [kind, name] of Object.entries(kinds)) add.append(button(name, () => insert(kind), 'plus'))
  draw()
  updateStatus()
  void runtimes()
  void refresh()
  return {
    refresh,
    dispose() {
      controller.abort()
      cards.clear()
      root.replaceChildren()
      root.remove()
    },
  }
}

export function activate(api) {
  let active
  registerTools(api, () => { if (active) void active.refresh() })
  api.editor.registerFileFormatEditor('data-notebook', {
    createInitialContent,
    async mount(container, ctx) {
      let book = parse(await ctx.file.readText())
      ctx.signal.throwIfAborted()
      let view = active = editor(api, ctx, book, container)
      function dispose() {
        ctx.signal.removeEventListener('abort', dispose)
        if (active === view) active = null
        view.dispose()
      }
      ctx.signal.addEventListener('abort', dispose, { once: true })
      return {
        serialize: () => serialize(book),
        reload(bytes) {
          const next = parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
          view.dispose()
          book = next
          view = active = editor(api, ctx, book, container)
        },
        dispose,
      }
    },
  })
}

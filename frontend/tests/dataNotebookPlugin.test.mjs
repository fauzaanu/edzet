import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { container, manifest, startHarness } from './pluginHarness.mjs'

const folder = new URL('../../internal/plugins/bundled/data-notebook/', import.meta.url)
const read = name => readFileSync(new URL(name, folder), 'utf8')
const declared = JSON.parse(read('edzet-plugin.json'))
const id = declared.id
const table = { columns: ['Quarter', 'Revenue'], rows: [{ Quarter: 'Q1', Revenue: 100 }, { Quarter: 'Q2', Revenue: 120 }] }
let h, handler, installed, scripts, batches

const tree = node => [node, ...node.children.flatMap(tree)]
const all = (node, tag) => tree(node).filter(el => el.localName === tag)
const get = (node, label) => tree(node).find(el => el.getAttribute('aria-label') === label)
const content = node => tree(node).map(n => n.textContent).join(' ')
const byClass = (node, name) => tree(node).find(n => n.className === name)
const cells = node => all(node, 'article')

// Extend the plugin harness's detached elements with the controls used by
// the notebook. XML parsing and real layout are checked in Chromium.
class Element extends container().constructor {
  constructor(tag, text = '') {
    super(tag)
    this.localName = tag
    this.textContent = text
    this.attrs = {}
  }
  append(...nodes) { super.append(...nodes.map(n => typeof n === 'string' ? new Element('#text', n) : n)) }
  setAttribute(name, value) { this.attrs[name] = value }
  getAttribute(name) { return this.attrs[name] ?? null }
  removeAttribute(name) { delete this.attrs[name] }
  scrollIntoView() {}
  querySelectorAll(selector) {
    assert.equal(selector, 'button:enabled, select, textarea')
    return tree(this).filter(n => ['button', 'select', 'textarea'].includes(n.localName) && !n.disabled)
  }
  click() { if (!this.disabled) return this.onclick() }
  edit(value) { this.value = value; this.oninput() }
}

before(async () => {
  h = await startHarness(id)
  const editors = (await h.load('/src/lib/plugins/fileEditors.svelte.ts')).fileEditors
  document.createElement = tag => new Element(tag)
  document.createElementNS = (_, tag) => new Element(tag)
  globalThis.DOMParser = class {
    parseFromString(text, mime) {
      assert.equal(mime, 'image/svg+xml')
      assert.match(text, /^<svg/)
      const root = new Element('svg')
      root.setAttribute('viewBox', '0 0 120 10')
      const rect = new Element('rect')
      rect.setAttribute('width', '120')
      rect.setAttribute('onclick', 'unsafe()')
      root.append(rect, new Element('script'), new Element('foreignObject'))
      return { documentElement: root }
    }
  }
  h.sources[id] = Object.fromEntries(readdirSync(folder).filter(f => /\.js$/.test(f)).map(f =>
    [f, read(f).replace(/from '\.\//g, "from '/edzet-plugins/" + id + '/')]))
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': () => {},
    'pluginhostservice.RegisterFileFormat': () => {},
    'pluginhostservice.UnregisterFileFormat': () => {},
    'pluginhostservice.RuntimeStatus': () => ({ go: { ready: true }, python: { ready: installed, installed } }),
    'pluginhostservice.DBInfo': () => ({ tables: ['quarterly_metrics'] }),
    'pluginhostservice.DBTransaction': (_id, statements) => {
      batches.push(statements)
      return { results: statements.map(() => ({ rowsAffected: 1 })) }
    },
    'pluginhostservice.DBQuery': (_id, { sql }) => {
      if (sql.startsWith('PRAGMA')) return { rows: [{ name: 'Revenue', type: 'REAL' }] }
      if (sql.startsWith('SELECT count')) return { rows: [{ n: 2 }] }
      return structuredClone(table)
    },
    'pluginhostservice.DBExec': () => ({ rowsAffected: 1 }),
    'pluginhostservice.RunScript': (_id, lang, request) => {
      scripts.push({ lang, ...request })
      if (request.code) return { ok: true, value: {
        helper: lang === 'go' ? 'runner.go' : 'helper.py', rows: request.input.table.rows,
      } }
      if (lang === 'go') return { ok: true, value: {
        kpis: [{ label: 'Total', value: 220 }], svg: '<svg viewBox="0 0 120 10"><rect width="120"/></svg>',
      } }
      return { ok: true, value: { table, json: { growth: 0.2 } }, stdout: 'Python ready' }
    },
  })
  await h.use(manifest(id, { ...declared, source: 'bundled' }))
  const owner = editors.entries.find(e => e.pluginId === id)
  assert.equal(owner?.spec.defaultExtension, '.edzet-nb', h.plugins.status[id]?.error)
  handler = owner.handler
})
after(async () => { await h?.use(); await h?.server.close() })

async function mount(t, python = true) {
  installed = python
  scripts = []
  batches = []
  const node = new Element('main')
  const controller = new AbortController()
  let edits = 0
  const start = handler.createInitialContent({ name: 'Quarterly.edzet-nb' })
  const view = await handler.mount(node, {
    signal: controller.signal, file: { readText: async () => start },
    setDirty(value) { assert.equal(value, true); edits++ },
  })
  t.after(() => view.dispose())
  await h.flush()
  assert.equal(edits, 0)
  assert.deepEqual(scripts, [])
  assert.deepEqual(batches, [])
  return { node, view, controller, edits: () => edits, book: () => JSON.parse(view.serialize()) }
}

test('the four starter cells pass SQLite output through Go and optional Python and save rich results', async t => {
  const { node, view, book, edits } = await mount(t, false)
  assert.equal(book().version, 1)
  assert.equal(book().title, 'Quarterly')
  assert.deepEqual(book().cells.map(c => c.kind), ['markdown', 'sql', 'go', 'python'])
  assert.equal(get(node, 'Markdown source').dir, 'auto')
  assert.equal(get(node, 'SQL source').dir, 'ltr')
  await get(node, 'Run All').click()
  assert.equal(edits(), 4)
  assert.match(batches[0][0].sql, /CREATE TABLE IF NOT EXISTS quarterly_metrics/)
  assert.match(batches[0][1].sql, /INSERT OR IGNORE/)
  assert.deepEqual(scripts[0].input.prev.table, table)
  assert.deepEqual(scripts[0].input.cells[1].table, table)
  assert.equal(scripts[1].file, 'runner.go')
  assert.deepEqual(scripts[1].input.rows, table.rows)
  assert.equal(scripts.length, 2)
  assert.ok(book().cells[2].output.ok)
  assert.match(content(node), /Total 220/)
  assert.match(content(node), /Python not installed.*Settings → Runtimes/)
  const svg = byClass(node, 'nb-chart').children[0]
  assert.deepEqual(svg.children.map(n => n.localName), ['rect'])
  assert.deepEqual(svg.children[0].attrs, { width: '120' })
  const sort = get(node, 'Revenue')
  sort.click()
  sort.click()
  assert.match(content(all(node, 'tbody')[0]), /Q2 120.*Q1 100/)
  assert.deepEqual(book().cells[1].output.table, table, 'sorting leaves execution order intact')

  installed = true
  await get(cells(node)[3], 'Run').click()
  assert.equal(scripts[2].input.prev.kpis[0].value, 220)
  assert.equal(scripts[3].file, 'helper.py')
  assert.deepEqual(scripts[3].input.rows, table.rows)
  assert.match(content(node), /Python Ready/)
  assert.equal(book().cells[3].output.json.growth, 0.2)
  assert.equal(book().cells[3].output.stdout, 'Python ready')
  const saved = view.serialize()
  get(node, 'Clear Outputs').click()
  assert.ok(book().cells.every(c => !c.output))
  view.reload(new TextEncoder().encode(saved))
  assert.equal(view.serialize(), saved)
  assert.equal(scripts.length, 4, 'reload must not execute code')
  assert.throws(() => view.reload(new TextEncoder().encode('{}')), /version 1/)
  assert.equal(view.serialize(), saved)
  view.dispose()
  assert.equal(node.children.length, 0)
})

test('editing, Markdown preview, cell operations and abort preserve the serialized draft', async t => {
  const { node, book, controller, edits } = await mount(t)
  get(node, 'Notebook title').edit('ދިވެހި')
  get(node, 'Edit').click()
  get(node, 'Markdown source').edit('# Heading\n<img src=x onerror=bad()> **safe**')
  get(node, 'Preview').click()
  assert.equal(all(node, 'img').length, 0)
  assert.equal(all(node, 'strong')[0].textContent, 'safe')
  get(node, 'Go').click()
  const added = cells(node).at(-1)
  get(added, 'Cell title').edit('Copied')
  get(added, 'Go source').edit('return 7')
  get(added, 'Duplicate').click()
  assert.equal(new Set(book().cells.map(c => c.id)).size, 6)
  assert.equal(book().cells[5].source, 'return 7')
  const copy = book().cells[5].id
  get(cells(node)[5], 'Move up').click()
  assert.equal(book().cells[4].id, copy)
  get(cells(node)[4], 'Move down').click()
  assert.equal(book().cells[5].id, copy)
  get(cells(node)[4], 'Delete').click()
  assert.equal(cells(node).length, 5)
  assert.equal(book().title, 'ދިވެހި')
  assert.equal(book().cells.at(-1).title, 'Copied')
  assert.equal(edits(), 9)
  controller.abort()
  assert.equal(node.children.length, 0)
})

test('schema imports quote identifiers, bind values and share only the vault database with AI tools', async t => {
  const { node } = await mount(t)
  get(node, 'SQLite Schema').click()
  await h.flush()
  assert.match(content(byClass(node, 'nb-tables')), /quarterly_metrics 2 rows.*Revenue REAL/)
  const file = all(node, 'input').find(n => n.type === 'file')
  async function upload(name, data) {
    file.files = [{ name, size: data.length, text: async () => data }]
    await file.onchange()
  }
  await upload('Team "A".csv', 'key,Sales,Note\r\n001,12,"two, ""quotes""\nlines"\r\n002,17,')
  assert.equal(batches[0][0].sql, 'CREATE TABLE "Team ""A""" ("key" TEXT, "Sales" REAL, "Note" TEXT)')
  assert.deepEqual(batches[0][1].params, ['001', '12', 'two, "quotes"\nlines', '002', '17', null])
  await upload('data.json', '[{"a":1},{"a":2,"b":"DROP TABLE sales"}]')
  assert.deepEqual(batches[1][1].params, [1, null, 2, 'DROP TABLE sales'])
  assert.doesNotMatch(batches[1][1].sql, /DROP/)
  await upload('bad.csv', 'x,X\n1,2')
  assert.match(content(node), /unique, nonempty/)
  assert.equal(batches.length, 2)
  const tool = name => h.plugins.aiTools.find(tool => tool.name === name)
  await tool('notebook_analyze_go').execute({ rows: table.rows })
  assert.equal(scripts[0].file, 'runner.go')
  const query = tool('notebook_sql_query')
  await query.execute({ sql: "/* ; */ SELECT 'a;b', ? -- ;", params: ['test'] })
  await query.execute({ sql: 'UPDATE t SET x=?', params: [4] })
  await assert.rejects(query.execute({ sql: 'DELETE FROM t; DROP TABLE t' }), /one SQL statement/)
  const calls = h.backend.calls.filter(([name]) => name.startsWith('pluginhostservice.DB'))
  assert.ok(calls.every(([, plugin, ...args]) => plugin === id && args.at(-1).scope === 'vault'))
  assert.ok(calls.some(([name, , stmt]) => name.endsWith('DBQuery') && stmt.params[0] === 'test'))
  assert.ok(calls.some(([name, , stmt]) => name.endsWith('DBExec') && stmt.params[0] === 4))
})

test('aborting a pending run prevents later cells from starting or overwriting a reload', async t => {
  const { node, view, book, edits } = await mount(t)
  const original = h.backend.handlers['pluginhostservice.DBQuery']
  let resume
  h.backend.handlers['pluginhostservice.DBQuery'] = () => new Promise(resolve => { resume = resolve })
  t.after(() => { h.backend.handlers['pluginhostservice.DBQuery'] = original })
  const running = get(node, 'Run All').click()
  await h.flush()
  view.reload(new TextEncoder().encode(handler.createInitialContent()))
  resume(table)
  await running
  assert.equal(edits(), 1)
  assert.ok(book().cells.every(c => !c.output))
  assert.equal(scripts.length, 0)
})

test('Shift+Enter respects composition and the host saves edits and run results through serialize', async t => {
  const editors = (await h.load('/src/lib/plugins/fileEditors.svelte.ts')).fileEditors
  const file = { path: 'Review.edzet-nb', name: 'Review.edzet-nb', formatId: id, pluginId: id, extension: '.edzet-nb', revision: 'one' }
  let saved
  Object.assign(h.backend.handlers, {
    'workspaceservice.SetPluginFileOpen': () => {},
    'pluginhostservice.ReadVaultFile': () => ({ file, base64: Buffer.from(handler.createInitialContent(file)).toString('base64') }),
    'pluginhostservice.SaveVaultFile': (_id, format, path, base64, expected) => {
      assert.deepEqual([format, path, expected], [id, file.path, 'one'])
      saved = JSON.parse(Buffer.from(base64, 'base64').toString())
      return { ...file, revision: 'two' }
    },
  })
  batches = []
  const node = new Element('main')
  editors.select(file)
  t.after(() => editors.close())
  const active = editors.active
  await active.mount(node)
  assert.equal(active.error, '')
  const source = get(node, 'SQL source')
  const event = { key: 'Enter', shiftKey: true, preventDefault() { this.handled = true } }
  source.onkeydown({ ...event, isComposing: true })
  assert.equal(batches.length, 0)
  source.onkeydown(event)
  await h.flush()
  assert.equal(event.handled, true)
  assert.equal(batches.length, 1)
  assert.equal(active.dirty, true)
  get(node, 'Notebook title').edit('Revised')
  assert.equal(await active.save(), true)
  assert.equal(active.dirty, false)
  assert.equal(saved.title, 'Revised')
  assert.deepEqual(saved.cells[1].output.table, table)
  assert.equal(saved.cells[2].output, undefined)
})

test('a changed Python cell requires confirmation even during Run All', async t => {
  const { node, book } = await mount(t)
  get(node, 'Python source').edit('print("custom")')
  const running = get(node, 'Run All').click()
  await h.flush()
  assert.equal(h.plugins.activeConfirm.title, 'Run Python code?')
  assert.ok(scripts.every(s => s.lang === 'go'))
  h.plugins.activeConfirm.resolve(false)
  await running
  assert.match(book().cells[3].output.error, /canceled/)
  assert.ok(scripts.every(s => s.lang === 'go'))
})

// Stand-ins for the Presentations (#62) and Spreadsheets (#63) plugins, built
// only from the public API.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { documentRecord, manifest, startHarness } from './pluginHarness.mjs'

let h, bytes = [], imported
before(async () => {
  h = await startHarness('extensibility')
  Object.assign(h.backend.handlers, {
    'exportservice.SaveCustomExportBytes': (name, ext, data) => {
      bytes.push([name, ext, [...Buffer.from(data, 'base64')]])
      return '/exports/' + name + ext
    },
    'writingservice.ImportPluginDocument': (...args) => { imported = args; return documentRecord('imported', { title: args[1] }) },
    'writingservice.SetDocumentMeta': (id, namespace, data) => ({ ...data }),
    'writingservice.GetDocumentMeta': () => ({ theme: 'ocean' }),
  })
  h.sources.presentations = { 'index.js': `
    export function activate(api) {
      globalThis.__slides = api
      api.workspace.registerDocumentKind({ id: 'presentation', label: 'Presentation', preferredView: 'slides' })
      globalThis.__view = api.ui.registerDocumentView({ id: 'slides', label: 'Slides', icon: 'Presentation', mode: 'split',
        when: context => context.kind === 'presentation',
        render(container, document) { container.textContent = document.title; return () => { container.textContent = '' } } })
      api.ui.registerDocumentView({ id: 'broken', label: 'Broken', async render() { throw new Error('render exploded') } })
      api.ui.injectCSS('.slide { aspect-ratio: 16 / 9 }')
      api.ui.registerExportFormat({ id: 'pptx', label: 'PowerPoint', ext: 'pptx', run: () => new Uint8Array([80, 75, 3, 4]) })
      api.ai.registerInlineAction({ id: 'to-slides', label: 'Make Slides', prompt: 'Turn into slides.', supportsRegister: true })
      api.ai.registerTool({ name: 'count_slides', description: 'Count slides',
        execute: () => ({ slides: api.editor.getContent().split('\\n---\\n').length }) })
      api.commands.registerCommand({ id: 'present', name: 'Present', shortcut: 'mod+shift+p', run: () => globalThis.__view.open() })
    }` }
  h.sources.sheets = { 'index.js': `
    export function activate(api) {
      globalThis.__sheets = api
      api.workspace.registerDocumentKind({ id: 'spreadsheet', label: 'Spreadsheet' })
      api.io.registerImporter({ id: 'csv', label: 'CSV', extensions: ['csv'],
        import: file => ({ body: file.text.split('\\n').map(row => '| ' + row.split(',').join(' | ') + ' |').join('\\n'),
          kind: 'spreadsheet', meta: { columns: 2 } }) })
      api.editor.registerBlockRenderer({ id: 'sheet', language: 'sheet',
        render: source => '<table onclick="x()"><tr><td>' + source + '</td></tr></table><script>1</scr' + 'ipt>' })
      api.editor.registerInputRule({ id: 'sum', match: /=sum$/, replace: () => 'Σ' })
      const status = api.ui.registerStatusItem({ id: 'cells', text: '0 cells', priority: 5 })
      status.update({ text: '4 cells' })
      api.ui.registerContextMenuItem({ id: 'sort', target: 'canvas', label: 'Sort rows', run: () => {} })
      api.ui.registerSidebarBadge({ id: 'kind', forDocument: d => d.kind === 'spreadsheet' ? { text: 'Sheet' } : null })
      api.ui.registerPublisher?.length
      api.io.registerPublisher({ id: 'web', label: 'Web', publish: (d, c) => { c.progress('Sending', 0.5); return { url: 'https://x.test/' + d.id } } })
      api.settings.onChange(values => { globalThis.__settings = values })
    }` }
  h.backend.documents.set('deck', documentRecord('deck', { kind: 'presentation', title: 'Deck', body: 'One\n---\nTwo' }))
})
after(() => h?.server.close())

const schema = [{ key: 'delimiter', label: 'Delimiter', type: 'string', default: ',' },
  { key: 'rows', label: 'Rows', type: 'number', default: 10, max: 100 }]

test('both plugins register a kind, view, theme CSS, exporter, importer, inline action and tool', async () => {
  await h.use(manifest('presentations'), manifest('sheets', { settingsSchema: schema }))
  assert.deepEqual(h.plugins.status.presentations, { state: 'active', error: '' })
  assert.deepEqual(h.plugins.status.sheets, { state: 'active', error: '' })
  assert.deepEqual((await globalThis.__slides.workspace.listDocumentKinds()).map(k => k.id), ['presentation', 'spreadsheet'])

  await h.editor.open('deck')
  await h.flush()
  const [view, broken] = h.plugins.documentViews
  assert.equal(h.plugins.isVisible(view), true)
  const container = {}
  const cleanup = h.plugins.renderDocumentView(view, container, globalThis.__slides.editor.getActiveDocument())
  assert.equal(container.textContent, 'Deck')
  cleanup()
  const failing = h.plugins.renderDocumentView(broken, {}, globalThis.__slides.editor.getActiveDocument())
  await assert.rejects(failing.ready, /render exploded/)
  assert.match(h.plugins.status.presentations.error, /render exploded/)

  assert.equal(h.plugins.handleKeyboardEvent({ key: 'p', code: 'KeyP', metaKey: true, ctrlKey: false, shiftKey: true }) ||
    h.plugins.handleKeyboardEvent({ key: 'p', code: 'KeyP', ctrlKey: true, shiftKey: true }), true)
  assert.equal(h.plugins.activeDocumentViewId, 'presentations:view:slides')

  const seen = []
  h.hooks.addAction('export:before', info => seen.push(info.format))
  assert.deepEqual(await h.plugins.runExportFormat(h.plugins.exportFormats[0]), { path: '/exports/Deck.pptx', filename: 'Deck.pptx' })
  assert.deepEqual(bytes, [['Deck', '.pptx', [80, 75, 3, 4]]])
  assert.deepEqual(seen, ['presentations:export:pptx'])

  assert.deepEqual(h.plugins.inlineRequestFields(h.plugins.inlineActions[0]),
    { action: 'plugin:presentations:to-slides', customPrompt: 'Turn into slides.', customSystemHint: '', actionLabel: 'Make Slides' })
  assert.equal(JSON.parse((await h.plugins.testTool('presentations', 'count_slides')).output).slides, 2)

  assert.equal(await globalThis.__slides.document.getMeta('theme'), 'ocean')
  await globalThis.__slides.document.setMeta('theme', 'sand')
  assert.deepEqual(h.backend.calls.at(-1), ['writingservice.SetDocumentMeta', 'deck', 'presentations', { theme: 'sand' }])

  await h.plugins.runImporter(h.plugins.importers[0], { name: 'data.csv', data: new TextEncoder().encode('a,b') })
  assert.deepEqual(imported, ['', 'data', '| a | b |', 'spreadsheet', { sheets: { columns: 2 } }])

  assert.equal(h.plugins.renderBlock('sheet', 'A1'), '<table><tr><td>A1</td></tr></table>')
  assert.equal(h.plugins.matchInputRule('x =sum').text, 'Σ')
  assert.equal(h.plugins.statusItems[0].text, '4 cells')
  assert.equal(h.plugins.contextMenuFor('canvas').length, 1)
  assert.equal(h.plugins.badgesFor('document', { kind: 'spreadsheet' })[0].text, 'Sheet')
  await h.plugins.runPublisher(h.plugins.publishers[0])
  assert.deepEqual([h.plugins.activePublish.status, h.plugins.activePublish.url], ['done', 'https://x.test/deck'])

  const inspected = h.plugins.inspect('sheets')
  assert.equal(inspected.importers.length, 1)
  assert.equal(typeof inspected.activationMs, 'number')
})

test('settings start from schema defaults and notify on Studio and plugin changes', async () => {
  const { settings } = globalThis.__sheets
  assert.deepEqual(await settings.getAll(), { delimiter: ',', rows: 10 })
  await h.plugins.updateSettings('sheets', { rows: 20 })
  await h.flush()
  assert.equal(globalThis.__settings.rows, 20)
  await settings.set('delimiter', ';')
  assert.equal(await settings.get('delimiter'), ';')
  await assert.rejects(settings.set('rows', 500), /not valid/)
  await h.plugins.resetSettings('sheets')
  await h.flush()
  assert.deepEqual(globalThis.__settings, { delimiter: ',', rows: 10 })
})

test('dialogs resolve, and are cancelled when their plugin unloads', async () => {
  const api = globalThis.__slides
  const confirmed = api.ui.confirm({ title: 'Sure?' })
  h.plugins.activeConfirm.resolve(true)
  assert.equal(await confirmed, true)
  const pick = api.ui.showQuickPick([{ id: 'a', label: 'A' }])
  api.ui.openModal({ title: 'Notes', render() {} })
  await h.plugins.fullReload('presentations')
  await h.flush()
  assert.equal(await pick, null)
  assert.equal(h.plugins.activeModal, null)
  assert.equal(h.plugins.activeDocumentViewId, null)
  assert.equal(h.plugins.commands.length, 1)
  await h.use()
  assert.equal(h.plugins.documentViews.length + h.plugins.importers.length + h.plugins.documentKinds.length, 0)
})

test('only the selected theme pack applies, and switching fires theme:change', async () => {
  for (const id of ['paper', 'night']) {
    h.sources[id] = { 'index.js': `export function activate(api) { api.hooks.addFilter('html:css', css => css + '/*${id}*/') }` }
  }
  const changes = []
  h.hooks.addAction('theme:change', info => changes.push([info.themeId, info.appearance]))
  const theme = id => manifest(id, { kind: 'theme', styles: ['s.css'], theme: { tokens: { '--accent': 'teal' }, fonts: { ui: 'serif' } } })
  await h.use(theme('paper'), theme('night'))
  const media = id => h.head.children.filter(node => node.dataset.themePlugin === id).map(node => node.media)
  assert.equal(h.plugins.activeThemeId, 'paper')
  assert.deepEqual([media('paper'), media('night')], [['', ''], ['not all', 'not all']])
  assert.equal(await h.hooks.applyFilters('html:css', ''), '/*paper*/')
  h.plugins.setActiveTheme('night')
  assert.deepEqual([media('paper'), media('night')], [['not all', 'not all'], ['', '']])
  assert.equal(await h.hooks.applyFilters('html:css', ''), '/*night*/')
  h.plugins.setActiveTheme(null)
  assert.equal(await h.hooks.applyFilters('html:css', ''), '')
  h.plugins.noteAppearance('light')
  h.plugins.noteAppearance('dark')
  assert.deepEqual(changes.at(-1), [null, 'dark'])
  assert.ok(h.head.children.some(node => node.textContent.includes('--ui-font: serif')))
  await h.use()
})

test('manifest icon names resolve, with a fallback for unknown ones', async () => {
  const { resolvePluginIcon } = await h.load('/src/lib/plugins/icons.ts')
  assert.equal(resolvePluginIcon('list-tree'), resolvePluginIcon('ListTree'))
  assert.notEqual(resolvePluginIcon('Palette'), resolvePluginIcon('Nope'))
  assert.equal(resolvePluginIcon('Nope'), resolvePluginIcon())
})

// Headless checks for plugin workspace tabs and pages, Document subtypes and
// plugin settings pages: registration, restoring the tab Edzet closed on,
// falling back to Docs when a plugin stops, and leaving nothing behind. The
// real runtime and stores load through Vite's SSR loader. No window opens.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { ALL, container, documentRecord, manifest, startHarness } from './pluginHarness.mjs'
import { isCoreMode, isPluginMode, kindBadge, kindName, modeForKind, pickForMode } from '../src/lib/modeOpen.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const boardTab = 'plugin:kanban:tab:board'
let h, modes, runtime, render, modeChanges = []

before(async () => {
  // Edzet last closed on the kanban plugin's Board tab.
  h = await startHarness('tabs-settings', { storage: { 'edzet.workspace-mode': boardTab } })
  modes = await h.load('/src/lib/stores/mode.svelte.ts')
  runtime = await h.load('/src/lib/plugins/runtime.svelte.ts')
  ;({ render } = await h.load('svelte/server'))
  h.hooks.addAction('mode:change', change => modeChanges.push([change.previous, change.mode]))
  h.sources.kanban = { 'index.js': `
    export function activate(api) {
      const seen = globalThis.__kanban = { api, mounts: 0, cleanups: 0, contexts: [], settings: [] }
      const page = label => (container, context) => {
        seen.mounts++
        seen.contexts.push(context)
        const node = document.createElement('div')
        node.textContent = label
        container.append(node)
        return () => { seen.cleanups++ }
      }
      seen.board = api.ui.registerWorkspaceTab({ id: 'board', label: 'Board', title: 'Kanban board', icon: 'FolderKanban', render: page('board') })
      seen.page = api.ui.registerPage({ id: 'archive', title: 'Archived cards', render: page('archive') })
      api.ui.registerDocumentView({ id: 'board', label: 'Board', render: page('view') })
      api.workspace.registerDocumentKind({ id: 'kanban-card', label: 'Card' })
      seen.settingsTab = api.ui.registerSettingsTab({ id: 'account', title: 'Account', render: async (container, context) => {
        seen.settings.push(context)
        const node = document.createElement('form')
        container.append(node)
        return () => { seen.cleanups++ }
      } })
    }` }
  h.sources.notes = { 'index.js': `
    export function activate(api) {
      globalThis.__notes = { api }
      globalThis.__notes.tab = api.ui.registerWorkspaceTab({ id: 'graph', label: 'Graph', openOnLoad: true, render() {} })
    }` }
  h.sources.bare = { 'index.js': 'export function activate(api) { globalThis.__bare = api }' }
})
after(() => h?.server.close())

const kanban = (overrides = {}) => manifest('kanban', { name: 'Kanban', documentKinds: [
  { id: 'kanban-board', label: 'Board', icon: 'FolderKanban', defaultTemplate: 'board', preferredView: 'board',
    frontmatterDefaults: { status: 'todo', columns: ['Todo', 'Done'], direction: 'rtl', title: 'ignored', kind: 'ignored', skipped: null } },
  { id: 'note', label: 'Shadow of a core kind' }, { id: 'presentation', label: 'Not a deck' },
], ...overrides })

test('Docs, Slides, Sheets, Canvas and Design cannot be removed, replaced or reordered', () => {
  const { workspaceMode, workspaceModes, CORE_MODES } = modes
  assert.deepEqual(workspaceModes.map(mode => [mode.id, mode.label]), [['documents', 'Docs'], ['presentations', 'Slides'], ['spreadsheets', 'Sheets'], ['canvases', 'Canvas'], ['designs', 'Design']])
  assert.deepEqual([...CORE_MODES], ['documents', 'presentations', 'spreadsheets', 'canvases', 'designs'])
  assert.ok(Object.isFrozen(workspaceModes) && workspaceModes.every(Object.isFrozen))
  assert.throws(() => workspaceModes.splice(0, 1), TypeError)
  assert.throws(() => { workspaceModes[0].label = 'Mine' }, TypeError)
  // A plugin tab can never take a core mode's id.
  for (const id of ['documents', 'presentations', 'spreadsheets', 'canvases', 'designs', 'plugins', '']) {
    assert.throws(() => workspaceMode.registerTab({ id, pluginId: 'x', label: 'X', title: 'X', icon: '', slot: true, openOnLoad: false }), /plugin:/)
  }
  assert.equal(workspaceMode.pluginTabs.length, 0)

  // Plugin views remain reachable from Files view. Browser opens from its own files.
  const menu = read('../src/lib/components/DocumentTree.svelte')
  assert.match(menu, /workspaceMode.tabs.filter\(tab => tab.id !== BROWSER_WORKSPACE_MODE\)/)
  assert.match(menu, /onmode\(tab.id\)/)

  // Unknown Markdown subtypes keep document routing. Standalone files bypass it.
  for (const kind of ['kanban-board', 'kanban-card', 'whisper-model', 'dataset']) {
    assert.equal(modeForKind(kind), 'documents')
    assert.equal(kindBadge(kind), 'doc')
    assert.equal(kindName(kind), 'Document')
  }
  assert.equal(isPluginMode(boardTab), true)
  assert.equal(isPluginMode('documents'), false)
  assert.equal(isCoreMode(boardTab), false)
  assert.equal(pickForMode([{ id: 'a', kind: 'note' }], boardTab, 'a'), null, 'a plugin tab opens no file')
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.doesNotMatch(tree, /workspaceTabs|pluginTabs|registerWorkspaceTab/, 'plugin tabs add nothing to the sidebar')
  assert.match(tree, /newItemLabels\[workspaceMode\.core\]/)
})

test('the tab Edzet closed on is restored once its plugin registers it, and only then', async () => {
  const { workspaceMode } = modes
  assert.equal(workspaceMode.current, 'documents', 'until the tab registers, Docs shows')
  assert.equal(workspaceMode.pluginTab, null)

  // Another plugin's tab does not take the restore, and its openOnLoad hint loses to a saved mode.
  await h.use(manifest('notes'))
  assert.equal(workspaceMode.current, 'documents')
  assert.deepEqual(workspaceMode.tabs.map(tab => tab.id), ['plugin:notes:tab:graph'])

  await h.use(manifest('notes'), kanban())
  assert.equal(workspaceMode.current, boardTab)
  assert.equal(workspaceMode.core, 'documents')
  assert.deepEqual(workspaceMode.pluginTab, { id: boardTab, pluginId: 'kanban', label: 'Board', title: 'Kanban board',
    icon: 'FolderKanban', slot: true, openOnLoad: false })
  // The page has no slot in the top bar.
  assert.deepEqual(workspaceMode.tabs.map(tab => tab.id), ['plugin:notes:tab:graph', boardTab])
  assert.deepEqual(workspaceMode.pluginTabs.map(tab => [tab.id, tab.slot]),
    [['plugin:notes:tab:graph', true], [boardTab, true], ['plugin:kanban:page:archive', false]])
  assert.deepEqual(h.plugins.inspect('kanban').workspaceTabs.map(tab => tab.key), [boardTab, 'plugin:kanban:page:archive'])

  // Separate stores show the other startup cases without a second app.
  const { WorkspaceModeStore } = modes
  const tab = (id, openOnLoad = false) => ({ id, pluginId: 'p', label: 'T', title: 'T', icon: '', slot: true, openOnLoad })
  let clock = 0
  const late = new WorkspaceModeStore(() => clock)
  clock = 60_000
  late.registerTab(tab(boardTab))
  assert.equal(late.current, 'documents', 'a tab that registers long after launch does not pull the user away')

  const picked = new WorkspaceModeStore()
  picked.set('spreadsheets')
  picked.registerTab(tab(boardTab))
  assert.equal(picked.current, 'spreadsheets', 'a mode picked meanwhile wins over the restore')
  h.stored.set('edzet.workspace-mode', 'presentations')
  const core = new WorkspaceModeStore()
  assert.equal(core.current, 'presentations')
  core.registerTab(tab('plugin:p:tab:hint', true))
  assert.equal(core.current, 'presentations', 'openOnLoad never overrides a saved mode')
  h.stored.delete('edzet.workspace-mode')
  const fresh = new WorkspaceModeStore()
  fresh.registerTab(tab('plugin:p:tab:plain'))
  assert.equal(fresh.current, 'documents')
  fresh.registerTab(tab('plugin:p:tab:hint', true))
  assert.equal(fresh.current, 'plugin:p:tab:hint', 'openOnLoad applies only while no mode was ever picked')
  assert.equal(h.stored.get('edzet.workspace-mode'), undefined, 'a hint is not saved as the user\'s choice')
  h.stored.set('edzet.workspace-mode', boardTab)
  await h.flush()
})

test('a tab renders without an open document and is activated by the user or the plugin', async () => {
  const { workspaceMode } = modes
  const seen = globalThis.__kanban
  assert.equal(h.editor.draft, null, 'no document is open')
  const entry = h.plugins.workspaceTabs.find(tab => tab.key === boardTab)
  const host = container()
  const unmount = h.plugins.mountWorkspacePage(entry, host)
  assert.deepEqual(host.children.map(node => node.textContent), ['board'])
  assert.equal(seen.mounts, 1)
  assert.equal(seen.contexts[0].vaultName, '')
  assert.equal(seen.contexts[0].signal.aborted, false)
  unmount()
  assert.deepEqual([host.children.length, seen.cleanups, seen.contexts[0].signal.aborted], [0, 1, true])
  unmount()
  assert.equal(seen.cleanups, 1, 'unmounting twice cleans up once')

  // The user picks Sheets; the plugin brings its tab forward again, by handle and by id.
  modeChanges = []
  workspaceMode.set('spreadsheets')
  assert.equal(h.stored.get('edzet.workspace-mode'), 'spreadsheets')
  seen.board.activate()
  assert.equal(workspaceMode.current, boardTab)
  assert.equal(h.stored.get('edzet.workspace-mode'), boardTab)
  workspaceMode.set('documents')
  seen.api.ui.activateTab('board')
  assert.equal(workspaceMode.current, boardTab)
  await h.flush()
  assert.deepEqual(modeChanges, [['plugin:kanban:tab:board', 'spreadsheets'], ['spreadsheets', boardTab], [boardTab, 'documents'], ['documents', boardTab]])
  assert.throws(() => seen.api.ui.activateTab('missing'), /not registered/)
  assert.throws(() => seen.api.ui.activateTab('graph'), /not registered/, 'a plugin opens only its own tabs')

  // A page opens over the core mode it was opened from, is not remembered, and closes back to it.
  workspaceMode.set('presentations')
  seen.page.open()
  assert.equal(workspaceMode.current, 'plugin:kanban:page:archive')
  assert.equal(workspaceMode.core, 'presentations')
  assert.equal(workspaceMode.pluginTab.title, 'Archived cards')
  assert.equal(h.stored.get('edzet.workspace-mode'), 'presentations')
  seen.page.close()
  assert.equal(workspaceMode.current, 'presentations')
  seen.board.activate()
  seen.page.close()
  assert.equal(workspaceMode.current, boardTab, 'closing a page that is not open changes nothing')

  // Bad registrations are refused whole.
  const ui = seen.api.ui
  const count = h.plugins.workspaceTabs.length
  assert.throws(() => ui.registerWorkspaceTab({ id: 'board', label: 'Again', render() {} }), /already registered/)
  assert.throws(() => ui.registerWorkspaceTab({ id: 'long', label: 'One two three four', render() {} }), /three words/)
  assert.throws(() => ui.registerWorkspaceTab({ id: 'Bad Id', label: 'X', render() {} }), /id/)
  assert.throws(() => ui.registerWorkspaceTab({ id: 'norender', label: 'X' }), /function/)
  assert.throws(() => ui.registerPage({ id: 'untitled', render() {} }), /title/)
  assert.equal(h.plugins.workspaceTabs.length, count)
  assert.equal(workspaceMode.pluginTabs.length, count)

  // Tabs are chrome: they need ui:chrome.
  await h.use(manifest('notes'), kanban(), manifest('bare', { permissions: ALL.filter(name => name !== 'ui:chrome') }))
  for (const call of [() => globalThis.__bare.ui.registerWorkspaceTab({ id: 't', label: 'T', render() {} }),
    () => globalThis.__bare.ui.registerPage({ id: 'p', title: 'P', render() {} }), () => globalThis.__bare.ui.activateTab('t'),
    () => globalThis.__bare.ui.registerSettingsTab({ id: 's', title: 'S', render() {} })]) {
    assert.throws(call, /needs the "ui:chrome" permission/)
  }
})

test('disabling the plugin of the open tab returns to Docs and leaves nothing behind', async () => {
  const { workspaceMode } = modes
  const seen = globalThis.__kanban
  seen.board.activate()
  assert.equal(workspaceMode.current, boardTab)
  const entry = h.plugins.workspaceTabs.find(tab => tab.key === boardTab)
  const host = container()
  h.plugins.mountWorkspacePage(entry, host)
  const context = seen.contexts.at(-1)
  const cleanups = seen.cleanups
  assert.equal(host.children.length, 1)

  modeChanges = []
  await h.use(manifest('notes'), kanban({ enabled: false }))
  assert.equal(workspaceMode.current, 'documents')
  assert.equal(workspaceMode.pluginTab, null)
  assert.equal(h.stored.get('edzet.workspace-mode'), 'documents')
  assert.deepEqual(modeChanges, [[boardTab, 'documents']])
  // The page was emptied by the runtime itself, before any component could react.
  assert.equal(host.children.length, 0, 'no DOM node of the plugin is left in the page')
  assert.equal(seen.cleanups, cleanups + 1)
  assert.equal(context.signal.aborted, true)
  assert.deepEqual(h.plugins.workspaceTabs.map(tab => tab.pluginId), ['notes'])
  assert.deepEqual(workspaceMode.pluginTabs.map(tab => tab.id), ['plugin:notes:tab:graph'])
  assert.deepEqual(h.plugins.settingsTabs, [])
  assert.equal(h.plugins.inspect('kanban').workspaceTabs.length, 0)
  // A stale handle and a stale mount do nothing.
  seen.board.activate()
  seen.page.open()
  assert.equal(workspaceMode.current, 'documents')
  const stale = container()
  h.plugins.mountWorkspacePage(entry, stale)()
  assert.equal(stale.children.length, 0)

  // The shell falls back with it: the page host shows only while the tab is registered.
  const app = read('../src/App.svelte')
  assert.match(app, /const pluginTab = \$derived\(workspaceMode\.pluginTab \? plugins\.workspaceTabs\.find\(tab => tab\.key === workspaceMode\.current\) : undefined\)/)
  assert.match(app, /\{#if pluginTab && !hostWorkspaceTab\}<div class=\"tab-slot\" hidden=\{!!studioView\} inert=\{!!studioView\}><PluginWorkspacePage tab=\{pluginTab\} \/><\/div>\{\/if\}/)
  assert.match(app, /<main class="writing-pane"[^>]*\s+hidden=\{!!pluginTab \|\| !!studioView\} inert=\{!!pluginTab \|\| !!studioView\}>/, 'the open item stays mounted beneath')
  assert.match(app, /if \(isPluginMode\(mode\)\) return/, 'switching to a plugin tab does not close the open item')
  const page = read('../src/lib/components/PluginWorkspacePage.svelte')
  assert.match(page, /plugins\.mountWorkspacePage\(entry, node,/)
  assert.match(page, /destroy\(\)\s*\{\s*abort\.abort\(\)\s*unmount\(\)\s*\}/)
  assert.doesNotMatch(page, /editor\.draft/, 'the page does not depend on an open document')

  // Reloading brings the tab back; removing the plugin clears it again, tab not open this time.
  await h.use(manifest('notes'), kanban({ revision: 2 }))
  assert.deepEqual(workspaceMode.tabs.map(tab => tab.id), ['plugin:notes:tab:graph', boardTab])
  assert.equal(workspaceMode.current, 'documents', 'a tab that comes back later does not take over')
})

test('document kinds are Document subtypes with a template, frontmatter defaults and a preferred view', async () => {
  await h.use(kanban({ revision: 3 }))
  // Manifest kinds and kinds registered at runtime; ids of Edzet's own kinds are never taken over.
  assert.deepEqual(h.plugins.documentKindList.map(info => [info.pluginId, info.spec.id, info.spec.label]),
    [['kanban', 'kanban-card', 'Card'], ['kanban', 'kanban-board', 'Board']])
  assert.equal(h.plugins.documentKindFor('note'), null)
  assert.equal(h.plugins.documentKindFor('presentation'), null)
  assert.equal(h.plugins.documentKindFor(undefined), null)

  assert.deepEqual(runtime.kindFrontmatter({ status: 'todo', direction: 'rtl', Title: 'x', id: 'y', meta: {}, html_css: 'z', n: 0, off: false, gone: null }),
    { meta: { status: 'todo', n: 0, off: false }, direction: 'rtl' })
  assert.deepEqual(runtime.kindFrontmatter({ direction: 'sideways' }), { meta: {}, direction: undefined })
  assert.deepEqual(runtime.kindFrontmatter(undefined), { meta: {}, direction: undefined })
  const templates = [{ id: 't1', name: 'board', content: { body: 'by name' } }, { id: 'plugin:kanban:board', name: 'Board', content: '{"body":"# Board"}' },
    { id: 'plugin:other:board', name: 'Other', content: { body: 'other plugin' } }, { id: 'broken', name: 'Broken', content: '{not json' }]
  assert.equal(runtime.kindTemplateBody(templates, 'kanban', 'board'), '# Board', 'the plugin\'s own template wins over a same-named one')
  assert.equal(runtime.kindTemplateBody(templates, 'kanban', 't1'), 'by name')
  assert.equal(runtime.kindTemplateBody(templates, 'nobody', 'board'), 'by name')
  for (const missing of ['missing', 'broken', undefined, '']) assert.equal(runtime.kindTemplateBody(templates, 'kanban', missing), '')

  const created = []
  Object.assign(h.backend.handlers, {
    'libraryservice.ListTemplates': () => templates,
    'writingservice.CreateDocument': item => { created.push(item); const row = documentRecord('new', { ...item, id: 'new' }); h.backend.documents.set('new', row); return row },
    'writingservice.SetDocumentMeta': (id, namespace, data) => { created.push([id, namespace, data]); return data },
  })
  const row = await h.plugins.createDocumentOfKind('kanban-board', { projectId: 'p', folderId: 'f1', title: 'Sprint', position: 4 })
  assert.equal(row.id, 'new')
  const [document, meta] = created
  assert.deepEqual({ kind: document.kind, title: document.title, body: document.body, folderId: document.folderId, position: document.position,
    direction: document.direction, projectId: document.projectId },
    { kind: 'kanban-board', title: 'Sprint', body: '# Board', folderId: 'f1', position: 4, direction: 'rtl', projectId: 'p' })
  // Defaults go under meta.<plugin id>; keys Edzet owns are left out.
  assert.deepEqual(meta, ['new', 'kanban', { status: 'todo', columns: ['Todo', 'Done'] }])
  // The new file is an ordinary document for the sidebar.
  assert.deepEqual([modeForKind(row.kind), kindBadge(row.kind)], ['documents', 'doc'])

  // A kind without defaults creates a blank document and writes no meta.
  created.length = 0
  await h.plugins.createDocumentOfKind('kanban-card', { projectId: 'p', folderId: null, title: 'Card', position: 0 })
  assert.equal(created.length, 1)
  assert.deepEqual([created[0].kind, created[0].body, 'direction' in created[0]], ['kanban-card', '', false])
  await assert.rejects(h.plugins.createDocumentOfKind('note', { projectId: 'p', folderId: null, title: 'x', position: 0 }), /not available/)

  // The preferred view resolves to the plugin's own registered view, and goes when the plugin does.
  assert.equal(h.plugins.preferredViewFor('kanban-board').key, 'kanban:view:board')
  assert.equal(h.plugins.preferredViewFor('kanban-card'), null)
  assert.equal(h.plugins.preferredViewFor('note'), null)
  const app = read('../src/App.svelte')
  assert.match(app, /const preferredView = \$derived\(editor\.draft \? plugins\.preferredViewFor\(editor\.draft\.document\.kind\) : null\)/)
  assert.match(app, /if \(autoView\?\.id === id \|\| keptInEditor\.has\(id\) \|\| !plugins\.isVisible\(view\)\) return\s*autoView = \{ id, key: view\.key \}\s*plugins\.openDocumentView\(view\.key\)/)
  assert.match(app, /if \(id && !key && autoView\?\.id === id\) keptInEditor\.add\(id\)/, 'returning to the editor is respected')

  // The sidebar offers subtypes under Document and keeps its doc badge.
  const tree = read('../src/lib/components/DocumentTree.svelte')
  assert.match(tree, /\{#each subtypes as subtype \(subtype\.spec\.id\)\}/)
  assert.match(tree, /void inCard\(card, \(\) => createOfKind\(subtype\)\)/)
  assert.match(tree, /plugins\.createDocumentOfKind\(info\.spec\.id,/)
  assert.match(tree, /\{@const badge = kindBadge\(document\.kind\)\}[^]*?\{@const kindLabel = kindTitle\(document\)\}[^]*?data-kind=\{badge\} title=\{kindLabel\}/)

  await h.use(kanban({ revision: 3, enabled: false }))
  assert.deepEqual(h.plugins.documentKindList, [])
  assert.equal(h.plugins.preferredViewFor('kanban-board'), null)
})

test('a settings page mounts with the plugin\'s own settings and secrets and cleans up', async () => {
  await h.use(kanban({ revision: 4 }), manifest('bare', { revision: 2, permissions: ['ui:chrome'] }))
  const seen = globalThis.__kanban
  const entry = h.plugins.settingsTabs[0]
  assert.deepEqual([entry.key, entry.pluginId, entry.id, entry.title], ['kanban:settings:account', 'kanban', 'account', 'Account'])
  assert.deepEqual(h.plugins.inspect('kanban').settingsTabs, [entry])

  const host = container()
  const unmount = h.plugins.mountSettingsTab(entry, host)
  await h.flush()
  assert.equal(host.children.length, 1)
  const context = seen.settings.at(-1)
  await context.setSetting('server', 'https://edzet.com')
  await context.setSetting('column', 'Todo', 'vault')
  assert.deepEqual(h.backend.global.kanban, { server: 'https://edzet.com' })
  assert.deepEqual(h.backend.vault.kanban, { column: 'Todo' })
  assert.equal((await context.getSettings()).server, 'https://edzet.com')
  await context.setSecret('token', 'sk-secret-value')
  assert.equal(await context.getSecret('token'), 'sk-secret-value')
  await context.deleteSecret('token')
  assert.equal(await context.getSecret('token'), null)
  assert.deepEqual(h.backend.secrets, { kanban: {} }, 'a page reaches its own plugin\'s secrets only')

  const cleanups = seen.cleanups
  unmount()
  assert.deepEqual([host.children.length, seen.cleanups, context.signal.aborted], [0, cleanups + 1, true])

  // A page still mounted when the plugin stops is emptied, and its context goes dead with the plugin.
  const again = container()
  h.plugins.mountSettingsTab(entry, again)
  await h.flush()
  const live = seen.settings.at(-1)
  await h.use(manifest('bare', { revision: 2, permissions: ['ui:chrome'] }))
  assert.equal(again.children.length, 0)
  assert.equal(live.signal.aborted, true)
  assert.deepEqual(h.plugins.settingsTabs, [])
  await assert.rejects(live.setSetting('server', 'x'), /not active/)
  assert.equal(h.plugins.mountSettingsTab(entry, container())(), undefined, 'a stale entry mounts nothing')

  // Without the storage permission the page draws, and its context is refused.
  let refused
  globalThis.__bare.ui.registerSettingsTab({ id: 'prefs', title: 'Prefs', render: (_node, ctx) => { refused = ctx } })
  h.plugins.mountSettingsTab(h.plugins.settingsTabs[0], container())
  await assert.rejects(refused.getSettings(), /needs the "storage" permission/)
  await assert.rejects(refused.setSecret('k', 'value'), /needs the "storage" permission/)
})

test('a settings schema is laid out in sections and groups, with conditional fields', async t => {
  const { settingsLayout, settingVisible } = runtime
  const schema = [
    { key: 'sync', label: 'Sync', type: 'boolean', section: 'Sync', group: 'Account' },
    { key: 'theme', label: 'Theme', type: 'string' },
    { key: 'host', label: 'Host', type: 'string', section: 'Sync', group: 'Account', when: { key: 'sync', truthy: true } },
    { key: 'provider', label: 'Provider', type: 'select', section: 'Sync', options: [{ label: 'A', value: 'a' }, { label: 'B', value: 'b' }],
      when: { key: 'sync', truthy: true } },
    { key: 'region', label: 'Region', type: 'string', section: 'Sync', when: { key: 'provider', equals: 'a' } },
    { key: 'manual', label: 'Manual', type: 'string', section: 'Advanced', when: { key: 'sync', truthy: false } },
    { key: 'retries', label: 'Retries', type: 'number', section: 'Advanced', when: { key: 'provider', notEquals: 'b' } },
    { key: 'token', label: 'Token', type: 'secret', section: 'Sync', group: 'Account' },
  ]
  const shape = values => settingsLayout(schema, values).map(section =>
    [section.title, section.groups.map(group => [group.title, group.fields.map(field => field.key)])])
  assert.deepEqual(shape({}), [
    ['Sync', [['Account', ['sync', 'token']]]],
    ['', [['', ['theme']]]],
    ['Advanced', [['', ['manual']]]],
  ], 'sections and groups keep the declared order, and hidden fields are left out')
  assert.deepEqual(shape({ sync: true, provider: 'a' }), [
    ['Sync', [['Account', ['sync', 'host', 'token']], ['', ['provider', 'region']]]],
    ['', [['', ['theme']]]],
    ['Advanced', [['', ['retries']]]],
  ])
  assert.deepEqual(shape({ sync: true, provider: 'b' })[0], ['Sync', [['Account', ['sync', 'host', 'token']], ['', ['provider']]]])
  assert.equal(shape({ sync: true, provider: 'b' }).length, 2, 'a section with nothing to show is left out')
  // A field follows the field it depends on: region hides with provider, although provider still holds "a".
  assert.equal(settingVisible(schema[4], { sync: false, provider: 'a' }, schema), false)
  assert.equal(settingVisible(schema[4], { sync: true, provider: 'a' }, schema), true)
  // Conditions that point at each other end instead of looping.
  const loop = [{ key: 'a', label: 'A', type: 'boolean', when: { key: 'b', truthy: true } }, { key: 'b', label: 'B', type: 'boolean', when: { key: 'a', truthy: true } }]
  assert.equal(settingVisible(loop[0], { a: true, b: true }, loop), true)
  assert.deepEqual(settingsLayout(null, {}), [])

  // The host draws them: headings and fieldsets, no disclosure chevrons, user text with dir="auto".
  // The fake plugin DOM would make Bits UI detect a browser during server rendering.
  const pluginDocument = globalThis.document
  delete globalThis.document
  t.after(() => { globalThis.document = pluginDocument })
  const Host = (await h.load('/src/lib/components/PluginSettingsHost.svelte')).default
  const { body } = render(Host, { props: { plugin: manifest('kanban', { name: 'Kanban', settingsSchema: schema }) } })
  assert.match(body, /<h4 class="section-title[^"]*" dir="auto">Sync<\/h4>/)
  assert.match(body, /<h4 class="section-title[^"]*" dir="auto">Advanced<\/h4>/)
  assert.match(body, /<fieldset class="settings-group[^"]*"><legend dir="auto"[^>]*>Account<\/legend>/)
  for (const key of ['sync', 'theme', 'manual', 'token']) assert.match(body, new RegExp('data-setting="' + key + '"'), key)
  for (const key of ['host', 'provider', 'region', 'retries']) assert.doesNotMatch(body, new RegExp('data-setting="' + key + '"'), key + ' waits for its condition')
  assert.match(body, /type="password"/, 'a secret is never drawn as text')
  assert.doesNotMatch(body, /[▸▼▶▾]|<details|<summary/)

  const host = read('../src/lib/components/PluginSettingsHost.svelte')
  assert.match(host, /const sections = \$derived\(settingsLayout\(schema, values\)\)/)
  assert.match(host, /plugins\.mountSettingsTab\(entry, node, fail\)/)
  assert.match(host, /destroy\(\)\s*\{\s*abort\.abort\(\)\s*destroy\(\)\s*\}/)
  assert.doesNotMatch(host, /border-radius: 50%|[▸▼]/, 'no status dots and no chevrons')
  // Plugins Studio and the Settings view both use the host.
  const studio = read('../src/lib/components/PluginsView.svelte')
  assert.match(studio, /<PluginSettingsHost \{plugin\} control=\{settingControl\}/)
  assert.match(studio, /plugins\.settingsTabs\.some\(tab => tab\.pluginId === inspecting\?\.id\)/, 'a custom page earns the Settings tab')
  const view = read('../src/lib/components/SettingsView.svelte')
  assert.match(view, /<PluginSettingsHost [^>]*plugin=\{settingsPlugin\} \/>/)
  assert.match(view, /\.\.\.coreSections,\s*\.\.\.\(pluginsWithSettings\.length \? \[\{ id: 'plugins' as const, label: 'Plugins', icon: Puzzle \}\] : \[\]\)/)
})

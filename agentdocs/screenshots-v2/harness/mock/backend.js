// In-browser mock of Edzet's Go services for headless screenshots. Data comes
// from ../../content/content.json. No AI provider, CLI or network is touched:
// AI runs are scripted event sequences played back locally.
import content from '../../content/content.json'
import { defaultSettings, serialize } from '/src/lib/presentations/deck.ts'

const P = 'p1'
const minute = 60_000
const now = Date.now()
const ago = text => {
  const t = String(text)
  const n = parseInt(t) || 1
  if (/min/.test(t)) return n * minute
  if (/hr|hour/.test(t)) return n * 60 * minute
  if (/Yesterday/.test(t)) return 26 * 60 * minute
  if (/days?/.test(t)) return n * 24 * 60 * minute
  if (/Last week/.test(t)) return 8 * 24 * 60 * minute
  if (/weeks?/.test(t)) return n * 7 * 24 * 60 * minute
  return 0
}
const iso = ms => new Date(now - ms).toISOString()
const rec = (id, updated = 0) => ({ id, version: 3, createdAt: iso(30 * 24 * 60 * minute), updatedAt: iso(updated), deletedAt: null })

// ---------------------------------------------------------------- vault data
const folders = content.vault.folders.map((f, i) => ({ ...rec('f' + (i + 1)), projectId: P, parentId: null, name: f.name, position: i }))
const full = {
  [content.documents.formalLetter.title]: content.documents.formalLetter,
  [content.documents.newsReport.title]: content.documents.newsReport,
  [content.documents.literaryStory.title]: content.documents.literaryStory,
}
const docs = []
const add = (item, folderId, position, kind = 'note') => {
  const known = full[item.title]
  const id = known?.id ?? 'd' + (docs.length + 1)
  docs.push({
    ...rec(id, ago(item.updated)), projectId: P, folderId, kind: known ? (id === 'a' ? 'letter' : id === 'c' ? 'story' : 'article') : kind,
    title: item.title, body: known?.markdown ?? `# ${item.title}\n\n${item.excerpt.replace(/\.\.\.$/, '')}`,
    direction: 'auto', styleId: known ? 's-' + known.register : null, position,
  })
}
content.vault.rootDocuments.forEach((d, i) => add(d, null, i))
const scene = new URLSearchParams(location.search).get('scene') ?? ''
content.vault.folders.forEach((f, i) => f.documents.forEach((d, j) => add(d, 'f' + (i + 1), j)))

/**
 * The diff scene starts from the polished text with a few phrases put back in
 * the plain version's wording, so Polish returns the polished text verbatim as
 * a word-level diff (a full rewrite would show as a replace preview instead).
 */
export function inlineParagraph(scene) {
  if (scene !== 'inline-diff') return content.inline.polish.plain
  return [
    ['ބޭއްވުނު', 'ބޭއްވި'],
    ['ގިނަ ޢަދަދެއްގެ ރައްޔިތުން ބައިވެރިވެވަޑައިގަތެވެ', 'ވަރަށް ގިނަ މީހުން ބައިވެރިވިއެވެ'],
    ['މައިގަނޑު ގޮތެއްގައި މަޝްވަރާ ކުރެވުނީ', 'ވާހަކަ ދެކެވުނީ'],
    ['ސާފުތާހިރުކޮށް', 'ސާފުކޮށް'],
    ['ގުޅޭގޮތުންނެވެ', 'ބެހޭގޮތުންނެވެ'],
  ].reduce((text, [polished, plain]) => text.replace(polished, plain), content.inline.polish.polished)
}

// The inline scenes work on the sample polish paragraph, placed at the end of the report.
if (scene.startsWith('inline')) {
  const report = docs.find(d => d.id === 'b')
  report.body = report.body.replace('## ކުރިއަށް ހުރި ޕްރޮގްރާމްތައް', inlineParagraph(scene) + '\n\n## ކުރިއަށް ހުރި ޕްރޮގްރާމްތައް')
}

// The presentation and spreadsheet live in the vault root.
const deck = (() => {
  const settings = defaultSettings('16:9')
  settings.theme = { name: content.presentation.theme, background: '#fbf7ef', text: '#1d2b33', accent: '#0f6b74', accent2: '#b7791f', headingFont: 'Faruma', bodyFont: 'Faruma' }
  const slides = content.presentation.slides.map((s, i) => ({
    id: 's' + (i + 1), layout: 'blank', notes: s.speakerNotes,
    elements: [
      { id: 'img', type: 'image', x: 40, y: 40, w: 520, h: 640, src: `assets/slide-${i + 1}.svg`, alt: s.imageDescription },
      { id: 'title', type: 'text', x: 600, y: 60, w: 640, h: 120, text: s.title, style: { fontSize: 44, bold: true, align: 'right', color: '#0f4f57' } },
      { id: 'rule', type: 'shape', shape: 'rect', x: 1100, y: 190, w: 140, h: 6, style: { fill: '#b7791f' } },
      { id: 'body', type: 'text', x: 600, y: 230, w: 640, h: 440, text: s.bullets.map(b => '- ' + b).join('\n'), style: { fontSize: 26, align: 'right', color: '#1d2b33' } },
    ],
  }))
  return serialize({ settings, slides })
})()
docs.push({ ...rec('deck', 9 * minute), projectId: P, folderId: null, kind: 'presentation', title: content.presentation.title, body: deck, direction: 'auto', styleId: null, position: 2 })
docs.push({ ...rec('sheet', 20 * minute), projectId: P, folderId: null, kind: 'spreadsheet', title: content.spreadsheet.title, body: '', direction: 'auto', styleId: null, position: 3 })

function workbook() {
  const s = content.spreadsheet
  const cells = {}
  const styles = {}
  'ABCDE'.split('').forEach((c, i) => { cells[c + '1'] = s.columns[i]; styles[c + '1'] = { bold: true, fill: '#e6f2ef', color: '#0f4f57', align: 'center', border: { bottom: 'thin' } } })
  s.rows.forEach((r, i) => {
    const n = i + 2
    cells['A' + n] = r.item; cells['B' + n] = String(r.quantity); cells['C' + n] = String(r.unitPrice)
    cells['D' + n] = r.totalFormula; cells['E' + n] = r.notes
    styles['C' + n] = { format: 'number', decimals: 2 }
    styles['D' + n] = { format: 'number', decimals: 2 }
  })
  const t = s.rows.length + 2
  cells['A' + t] = s.totalRow.label; cells['D' + t] = s.totalRow.totalFormula
  for (const c of 'ABCDE') styles[c + t] = { bold: true, fill: '#fdf3df', border: { top: 'thin' } }
  styles['D' + t] = { ...styles['D' + t], format: 'number', decimals: 2 }
  return { active: 0, sheets: [{ name: 'ބަޖެޓް', rtl: true, cells, cols: { A: 300, B: 90, C: 150, D: 150, E: 240 }, rows: {}, freeze: { rows: 1, cols: 0 },
    styles, validation: [], conditional: [], charts: [], print: { fitWidth: true, repeatRows: 1 } }] }
}

const styleProfiles = content.styles.map(s => ({ ...rec('s-' + s.key), projectId: null, name: s.label, register: s.key, instructions: s.description }))
const templates = content.templates.map((t, i) => ({
  ...rec('t' + (i + 1)), projectId: null, name: t.name, kind: ['letter', 'article', 'note', 'story'][i],
  content: { kind: ['letter', 'article', 'note', 'story'][i], title: t.name, htmlCss: null,
    body: [content.documents.formalLetter.markdown, content.documents.newsReport.markdown,
      `# ${t.name}\n\n${content.vault.folders[0].documents[0].excerpt}`, content.documents.literaryStory.markdown][i] },
}))
const project = { ...rec(P), name: content.vault.name, defaultStyleId: 's-formal' }
const openFolder = { path: '/Users/writer/Documents/' + content.vault.name, name: content.vault.name, workspace: project }
const cards = [
  { path: openFolder.path, name: content.vault.name, documents: docs.length, active: true, missing: false },
  { path: '/Users/writer/Documents/ސްކޫލް', name: 'ސްކޫލް', documents: 14, active: false, missing: false },
]
const settings = [
  ['dhivehiFontFamily', 'Faruma'], ['englishFontFamily', ''], ['fontSize', 18], ['lineHeight', 1.9], ['theme', 'light'], ['autoCheckUpdates', true],
].map(([key, value]) => ({ key, value, version: 1, updatedAt: iso(0) }))
const fonts = [
  ['Faruma', true, false], ['MV Boli', true, true], ['Helvetica Neue', false, true], ['Georgia', false, true], ['Avenir Next', false, true],
  ['Iowan Old Style', false, true], ['SF Pro', false, true], ['Menlo', false, true],
].map(([family, thaana, latin]) => ({ family, thaana, latin }))

// ---------------------------------------------------------------- AI data
const harnesses = [
  { id: 'antigravity', label: 'Antigravity', available: true, image: true },
  { id: 'codex', label: 'Codex', available: true, image: true },
  { id: 'claude', label: 'Claude Code', available: true },
  { id: 'openrouter', label: 'OpenRouter', available: true, image: true },
]
const E = ['low', 'medium', 'high']
const models = {
  antigravity: [
    { id: '', label: 'Default' },
    { id: 'gemini-4-hydrogen-low', label: 'Gemini 4 Hydrogen (Low)' }, { id: 'gemini-4-hydrogen-high', label: 'Gemini 4 Hydrogen (High)' },
    { id: 'gemini-3.5-flash', label: 'Gemini 3.5 Flash' },
    { id: 'claude-sonnet-5-5', label: 'Claude Sonnet 5.5' },
  ],
  codex: [
    { id: '', label: 'Default' },
    { id: 'gpt-5.5', label: 'GPT-5.5', efforts: [...E, 'xhigh'] },
    { id: 'gpt-5.5-mini', label: 'GPT-5.5 mini', efforts: E },
    { id: 'gpt-5.3-codex', label: 'GPT-5.3 Codex', efforts: E },
  ],
  claude: [
    { id: '', label: 'Default' },
    { id: 'opus', label: 'Opus', efforts: [...E, 'xhigh', 'max'] },
    { id: 'sonnet', label: 'Sonnet', efforts: [...E, 'xhigh', 'max'] },
    { id: 'haiku', label: 'Haiku', efforts: E },
  ],
  openrouter: [
    { id: '', label: 'Default' },
    { id: 'google/gemini-3.5-pro', label: 'Google: Gemini 3.5 Pro', efforts: E },
    { id: 'anthropic/claude-sonnet-5.5', label: 'Anthropic: Claude Sonnet 5.5', efforts: E },
    { id: 'openai/gpt-5.5', label: 'OpenAI: GPT-5.5', efforts: E },
    { id: 'deepseek/deepseek-v4', label: 'DeepSeek: DeepSeek V4' },
    { id: 'qwen/qwen-4-max', label: 'Qwen: Qwen 4 Max' },
  ],
}
const reset = h => new Date(now + h * 60 * minute).toISOString()
const usage = () => [
  { harness: 'codex', label: 'Codex', available: true, plan: 'Plus', checkedAt: iso(0), observedAt: iso(0),
    quota: [{ period: '5h', leftPercent: 72, resetAt: reset(3.2) }, { period: '7d', leftPercent: 64, resetAt: reset(80) }] },
  { harness: 'claude', label: 'Claude Code', available: true, plan: 'Pro', checkedAt: iso(0), observedAt: iso(4 * minute),
    quota: [{ period: '5h', leftPercent: 41, resetAt: reset(1.6) }, { period: '7d', leftPercent: 77, resetAt: reset(110) }] },
  { harness: 'agy', label: 'Antigravity', available: true, plan: 'Pro', checkedAt: iso(0), observedAt: iso(0),
    quota: [{ group: 'Gemini', period: '5h', leftPercent: 88, resetAt: reset(4.1) }, { group: 'Claude', period: '5h', leftPercent: 60, resetAt: reset(2.4) }] },
]

// ---------------------------------------------------------------- runs
// window.__mock.next = { text, thinking, tools: [{name, args, status}], hold }
// describes the next run. Playback emits ai:run events on the local bus.
const runs = {}
let runCount = 0
function startRun(scope, harness, kind) {
  const plan = window.__mock.next?.[kind] ?? window.__mock.next ?? {}
  const id = 'run-' + (++runCount)
  const run = { runId: id, scope, harness, status: 'running', text: '', sessionId: 'session-' + id, events: [] }
  runs[id] = run
  const emit = event => {
    const full = { runId: id, sequence: run.events.length + 1, scope, harness, ...event }
    run.events.push(full)
    if (event.kind === 'status') run.status = event.status
    if (event.kind === 'response') run.text = event.text
    window.__mockEmit?.('ai:run', full)
  }
  const steps = []
  steps.push(() => emit({ kind: 'status', status: 'running' }))
  steps.push(() => emit({ kind: 'session', sessionId: run.sessionId }))
  if (plan.thinking) steps.push(() => emit({ kind: 'thinking', text: plan.thinking }))
  for (const [i, tool] of (plan.tools ?? []).entries()) {
    const callId = id + '-call-' + i
    const args = JSON.stringify(tool.args ?? {}, null, 2)
    steps.push(() => emit({ kind: 'mcp', callId, toolName: tool.name, arguments: args, status: 'Running' }))
    if (tool.status !== 'Running') steps.push(() => emit({ kind: 'mcp', callId, toolName: tool.name, arguments: args, status: tool.status ?? 'Done' }))
    if (tool.thinking) steps.push(() => emit({ kind: 'thinking', text: plan.thinking + '\n\n' + tool.thinking }))
  }
  if (!plan.hold) {
    if (plan.text) steps.push(() => emit({ kind: 'response', text: plan.text }))
    steps.push(() => emit({ kind: 'status', status: 'completed' }))
  }
  let delay = 30
  for (const step of steps) { setTimeout(step, delay); delay += plan.stepMs ?? 60 }
  return id
}

// ---------------------------------------------------------------- dispatch
const changed = (operation, ids = []) => ({ operation, projectIds: [P], documentIds: ids, entityIds: ids, versions: {} })
const pluginIds = ['html-design', 'dhivehi-thaana', 'writing-assistant', 'workspace-organizer', 'plugin-builder', 'reading-stats', 'callouts', 'toc-generator', 'editorial-theme']
const enabled = new Set(['html-design', 'dhivehi-thaana', 'plugin-builder', 'workspace-organizer', 'writing-assistant', 'reading-stats'])
let pluginCache
async function listPlugins() {
  pluginCache ??= await Promise.all(pluginIds.map(async id => {
    const manifest = await (await fetch(`/edzet-plugins/${id}/edzet-plugin.json`)).json()
    return { styles: [], permissions: [], ...manifest, source: 'bundled', repo: '', ref: '', commit: '', path: '', enabled: enabled.has(id) }
  }))
  return pluginCache.map(p => ({ ...p, enabled: enabled.has(p.id) }))
}
const skills = [
  ['document-designer', 'html-design', 'Designs a document as a publication with HTML and CSS.'],
  ['dhivehi-thaana', 'dhivehi-thaana', 'Writes natural Dhivehi in Thaana with correct registers and punctuation.'],
  ['plugin-builder', 'plugin-builder', 'Builds and edits Edzet plugins.'],
  ['workspace-organizer', 'workspace-organizer', 'Organizes folders, titles and templates in the vault.'],
  ['writing-assistant', 'writing-assistant', 'Drafts, edits and reviews documents in the chosen style.'],
].map(([name, owner, description]) => ({ name, description, source: 'plugin', owner, enabled: true, editable: false, hasReferences: false }))

const docById = id => docs.find(d => d.id === id)
const handlers = {
  'workspaceservice.GetOpenFolder': () => openFolder,
  'workspaceservice.ListRecentFolders': () => [openFolder.path],
  'workspaceservice.ListFolderCards': () => cards,
  'workspaceservice.ListFolders': () => folders,
  'workspaceservice.GetFolder': id => folders.find(f => f.id === id),
  'workspaceservice.GetSettings': () => settings,
  'workspaceservice.UpdateSettings': updates => {
    for (const u of updates ?? []) {
      const s = settings.find(x => x.key === u.key)
      if (s) { s.value = u.value; s.version++ } else settings.push({ key: u.key, value: u.value, version: 1, updatedAt: iso(0) })
    }
    return settings
  },
  'workspaceservice.GetWorkspace': () => ({ ready: true, schemaVersion: 12 }),
  'workspaceservice.ListSystemFonts': () => fonts,
  'workspaceservice.ListMedia': () => content.presentation.slides.map((s, i) => ({
    path: `assets/slide-${i + 1}.svg`, name: `slide-${i + 1}.svg`, size: 4200, kind: 'image', mime: 'image/svg+xml', modifiedAt: iso(0), documentIds: ['deck'], orphan: false })),
  'workspaceservice.RefreshVault': () => changed('refresh'),
  'writingservice.ListProjectDocuments': () => docs,
  'writingservice.ListDocuments': (_p, folderId) => docs.filter(d => d.folderId === folderId),
  'writingservice.GetDocument': id => docById(id),
  'writingservice.UpdateDocument': item => {
    const d = docById(item.id)
    Object.assign(d, item, { version: d.version + 1, updatedAt: new Date().toISOString() })
    return d
  },
  'writingservice.ListRevisions': () => [],
  'writingservice.SearchDocuments': () => [],
  'writingservice.GetDocumentMeta': () => ({}),
  'writingservice.SetDocumentMeta': (_id, _ns, data) => data,
  'libraryservice.ListTemplates': () => templates,
  'libraryservice.ListStyles': () => styleProfiles,
  'libraryservice.GetStyle': id => styleProfiles.find(s => s.id === id),
  'libraryservice.GetTemplate': id => templates.find(t => t.id === id),
  'aiservice.ListHarnesses': () => harnesses,
  'aiservice.ListModels': h => models[h] ?? [],
  'aiservice.GetUsage': () => usage(),
  'aiservice.HasOpenRouterKey': () => true,
  'aiservice.StartChat': request => startRun(request.scope, request.harness, 'chat'),
  'aiservice.StartInlineAction': request => startRun(request.scope, request.harness, 'inline'),
  'aiservice.GetRun': id => runs[id],
  'aiservice.CancelRun': id => { if (runs[id]) runs[id].status = 'cancelled' },
  'exportservice.Platform': () => 'darwin',
  'exportservice.PreviewHTML': id => `<article dir="auto">${docById(id)?.body ?? ''}</article>`,
  'pluginservice.ListPlugins': listPlugins,
  'pluginservice.ListDocumentKinds': () => [],
  'pluginservice.GetPluginSettings': () => ({}),
  'pluginservice.GetScopedPluginSettings': () => ({}),
  'pluginservice.SyncPluginTools': () => null,
  'pluginservice.SetPluginEnabled': async (id, on) => { on ? enabled.add(id) : enabled.delete(id); return (await listPlugins()).find(p => p.id === id) },
  'pluginservice.InspectPlugin': async id => ({ plugin: (await listPlugins()).find(p => p.id === id), files: [] }),
  'skillsservice.ListSkills': () => skills,
  'skillsservice.ReloadSkills': () => skills,
  'spreadsheetservice.ListSpreadsheets': () => [{ id: 'sheet', projectId: P, folderId: null, title: content.spreadsheet.title, version: 3, updatedAt: iso(20 * minute), sheets: ['ބަޖެޓް'] }],
  'spreadsheetservice.GetWorkbook': id => ({ id, projectId: P, folderId: null, title: content.spreadsheet.title, version: 3, updatedAt: iso(20 * minute), workbook: workbook() }),
  'spreadsheetservice.SaveWorkbook': (_id, version) => ({ version: version + 1 }),
  'updateservice.GetUpdateStatus': () => ({ state: 'up_to_date', currentVersion: __EDZET_VERSION__, repository: 'fauzaanu/edzet',
    progress: { stage: 'idle', downloadedBytes: 0, totalBytes: 0, percent: 0 }, lastCheck: null, error: '', installable: false, installNote: '', autoCheck: false }),
}

export function handle(name, args) {
  const handler = handlers[name]
  if (!handler) {
    ;(window.__mock.missing ??= new Set()).add(name)
    return null
  }
  return handler(...args)
}

window.__mock = Object.assign(window.__mock ?? {}, { docs, runs, content, startRun })

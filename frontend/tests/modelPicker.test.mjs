// Headless checks for the Model Picker: grouping, writer picks, sections and
// search, provider switching, pinned models persistence, thinking/effort levels, keyboard
// shortcuts, and SSR trigger rendering. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))

const stored = new Map()
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: {
    getItem: key => stored.get(key) ?? null,
    setItem: (key, value) => void stored.set(key, String(value)),
    removeItem: key => void stored.delete(key),
    clear: () => void stored.clear(),
  },
})

const runtimeStub = `
  export class RuntimeError extends Error {}
  export const Call = { ByName: async () => [], RuntimeError }
  export class CancellablePromise extends Promise { cancel() {} }
  export const Browser = { OpenURL: async () => undefined }
  export const Clipboard = { SetText: async () => true, Text: async () => '' }
  export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
  export const isDesktopRuntime = () => false
`

const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) {
    if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime'
  },
  load(id) {
    if (id === '\0edzet-runtime') return runtimeStub
  },
}

// Render the open popover in SSR without adding a test-only prop to the picker.
const openPickerPlugin = {
  name: 'open-model-picker-fixture',
  enforce: 'pre',
  resolveId(id) {
    if (id === 'open-model-picker') return root + 'src/lib/components/OpenModelPicker.svelte'
  },
  load(id) {
    if (id.endsWith('/OpenModelPicker.svelte')) {
      return readFileSync(new URL('../src/lib/components/ModelPicker.svelte', import.meta.url), 'utf8')
        .replace('let open = $state(false)', 'let open = $state(true)')
    }
  },
}

let server
let picker
let modelPickerStore
let assistantStore
let ModelPickerComponent
let renderSvelte
let ThinkingComponent
let MCPActivityComponent

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-modelPicker', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, openPickerPlugin],
    optimizeDeps: { noDiscovery: true },
  })

  picker = await server.ssrLoadModule('/src/lib/ai/modelPicker.ts')
  const storeMod = await server.ssrLoadModule('/src/lib/stores/modelPicker.svelte.ts')
  const assistantMod = await server.ssrLoadModule('/src/lib/stores/assistant.svelte.ts')
  const componentMod = await server.ssrLoadModule('/src/lib/components/ModelPicker.svelte')
  const svelteServer = await server.ssrLoadModule('svelte/server')
  ThinkingComponent = (await server.ssrLoadModule('/src/lib/ai/Thinking.svelte')).default
  MCPActivityComponent = (await server.ssrLoadModule('/src/lib/ai/MCPActivity.svelte')).default

  // A plugin provider, as Go lists the bundled OpenRouter plugin.
  const providersMod = await server.ssrLoadModule('/src/lib/ai/providers.svelte.ts')
  providersMod.setProviderList([{ id: 'openrouter', name: 'OpenRouter', source: 'plugin', pluginId: 'openrouter', image: true, history: true }])
  modelPickerStore = storeMod.modelPicker
  assistantStore = assistantMod.assistant
  ModelPickerComponent = componentMod.default
  renderSvelte = svelteServer.render
})

after(async () => {
  await server?.close()
})

test('groups explicit thinking-level variants while keeping non-variant IDs intact', () => {
  const entries = picker.groupProviderModels('antigravity', [
    { id: '', label: 'Default' },
    { id: 'gemini-4-hydrogen-low', label: 'Gemini 4 Hydrogen (Low)' },
    { id: 'gemini-4-hydrogen-medium', label: 'Gemini 4 Hydrogen (Medium)' },
    { id: 'gemini-4-hydrogen-high', label: 'Gemini 4 Hydrogen (High)' },
    { id: 'claude-opus-5-5', label: 'Claude Opus 5.5', efforts: ['low', 'medium', 'high'] },
    { id: 'gemini-4-flash', label: 'Gemini 4 Flash' },
    { id: 'imagen-4', label: 'Imagen 4', image: true, imageOnly: true },
  ])

  assert.equal(entries.length, 4)
  assert.equal(entries[0].isDefault, true)
  assert.equal(entries[0].label, 'Default')

  const hydrogen = entries[1]
  assert.equal(hydrogen.baseId, 'gemini-4-hydrogen')
  assert.equal(hydrogen.label, 'Gemini 4 Hydrogen')
  assert.equal(hydrogen.shortLabel, '4 Hydrogen')
  assert.equal(hydrogen.hasExplicitVariants, true)
  assert.deepEqual(hydrogen.levels, ['low', 'medium', 'high'])
  assert.equal(picker.resolveRawModelId(hydrogen, 'low'), 'gemini-4-hydrogen-low')
  assert.equal(picker.resolveRawModelId(hydrogen, 'high'), 'gemini-4-hydrogen-high')

  const opus = entries[2]
  assert.equal(opus.baseId, 'claude-opus-5-5')
  assert.equal(opus.label, 'Claude Opus 5.5')
  assert.equal(opus.shortLabel, 'Opus 5.5')
  assert.equal(opus.hasExplicitVariants, false)
  assert.deepEqual(opus.levels, ['low', 'medium', 'high'])
  // No Default level: a model with levels starts at Low and sends it.
  assert.equal(picker.pickInitialLevel(opus), 'low')
  assert.equal(picker.effortForLevel(opus, picker.pickInitialLevel(opus)), 'low')
  assert.equal(picker.pickInitialLevel({ ...opus, levels: ['medium', 'high'] }), 'medium')
  assert.equal(picker.resolveRawModelId(opus, 'high'), 'claude-opus-5-5')
  assert.equal(picker.effortForLevel(opus, 'high'), 'high')
  assert.equal(picker.effortForLevel(opus, 'extra'), '')
  assert.equal(picker.effortForLevel(hydrogen, 'high'), '')

  // A model whose provider reports no efforts offers no Thinking Level.
  assert.deepEqual(entries[3].levels, [])
  assert.equal(picker.effortForLevel(entries[3], 'high'), '')

  const matched = picker.findEntryAndLevel(entries, 'gemini-4-hydrogen-high')
  assert.equal(matched.entry?.baseId, 'gemini-4-hydrogen')
  assert.equal(matched.level, 'high')

  const grokEntries = picker.groupProviderModels('grok', [
    { id: '', label: 'Default' },
    { id: 'grok-4.6', label: 'Grok 4.6', efforts: ['low', 'medium', 'high', 'xhigh'] },
    { id: 'grok-4.5', label: 'Grok 4.5', efforts: ['low', 'medium', 'high'] },
  ])
  assert.equal(grokEntries.length, 3)
  assert.equal(grokEntries[1].baseId, 'grok-4.6')
  assert.equal(grokEntries[1].label, 'Grok 4.6')
  assert.deepEqual(grokEntries[1].levels, ['low', 'medium', 'high', 'extra'])
  assert.equal(picker.effortForLevel(grokEntries[1], 'extra'), 'xhigh')
  assert.equal(picker.pickInitialLevel(grokEntries[1]), 'low')
  assert.deepEqual(grokEntries[2].levels, ['low', 'medium', 'high'])
})

function writerFixture() {
  return {
    antigravity: picker.groupProviderModels('antigravity', [
      { id: 'gemini-4-neon-high', label: 'Gemini 4 Neon (High)' },
      { id: 'gemini-4-hydrogen-low', label: 'Gemini 4 Hydrogen (Low)' },
      { id: 'gemini-4-hydrogen-high', label: 'Gemini 4 Hydrogen (High)' },
    ]),
    grok: picker.groupProviderModels('grok', [{ id: 'grok-4.6', label: 'Grok 4.6' }]),
    codex: picker.groupProviderModels('codex', [{ id: 'gpt-5.4', label: 'GPT-5.4' }]),
    claude: picker.groupProviderModels('claude', [
      { id: 'opus', label: 'Opus' },
      { id: 'sonnet', label: 'Sonnet' },
      { id: 'haiku', label: 'Haiku' },
    ]),
    openrouter: picker.groupProviderModels('openrouter', [
      { id: 'google/gemini-4-hydrogen', label: 'Google: Gemini 4 Hydrogen' },
      { id: 'anthropic/claude-haiku-5-5', label: 'Anthropic: Claude Haiku 5.5' },
      ...Array.from({ length: 20 }, (_, n) => ({ id: `vendor/model-${n}`, label: `Vendor Model ${n}` })),
    ]),
  }
}

test('resolves the writer picks from dhivehiFit, ready providers and quota left', () => {
  const byHarness = writerFixture()
  const all = new Set(['antigravity', 'codex', 'claude', 'openrouter'])
  const key = pick => `${pick.id}=${pick.entry.harness}:${pick.entry.baseId}`

  // Best overall is Gemini Hydrogen at Low; Cheapest good is Claude Haiku.
  const picks = picker.writerPicks(byHarness, { availableHarnesses: all })
  assert.deepEqual(picks.map(key), ['best=antigravity:gemini-4-hydrogen', 'cheapest=claude:haiku'])
  assert.equal(picks[0].level, 'low')
  assert.equal(picks[0].title, 'Best overall')
  assert.equal(picks[1].level, undefined)

  // A provider that is nearly out of quota hands the pick to the next one that offers it.
  const tight = picker.writerPicks(byHarness, {
    availableHarnesses: all,
    quotaLeft: { antigravity: 3, claude: 60, codex: 90 },
    savedModels: { codex: 'gpt-5.4' },
  })
  assert.deepEqual(tight.map(key), [
    'best=openrouter:google/gemini-4-hydrogen',
    'cheapest=claude:haiku',
    'quota=codex:gpt-5.4',
  ])
  assert.equal(tight[1].left, 60)
  assert.equal(tight[2].left, 90)

  // Most quota left needs two providers that report quota, and falls back to Default.
  const oneReport = picker.writerPicks(byHarness, { availableHarnesses: all, quotaLeft: { codex: 90 } })
  assert.equal(oneReport.some(pick => pick.id === 'quota'), false)
  const fallback = picker.writerPicks(byHarness, { availableHarnesses: all, quotaLeft: { codex: 90, claude: 20 } })
  assert.equal(fallback.at(-1).entry.isDefault, true)

  // No ready provider offers a pick.
  const codexOnly = picker.writerPicks(byHarness, { availableHarnesses: new Set(['codex']) })
  assert.deepEqual(codexOnly, [])
  // Ready providers that list no such model leave the pick out instead of guessing.
  const none = picker.writerPicks({ ...byHarness, antigravity: [], openrouter: [] }, {
    availableHarnesses: new Set(['antigravity', 'openrouter', 'claude']),
  })
  assert.deepEqual(none.map(key), ['cheapest=claude:haiku'])
})

test('lays the picker out as picks, pinned and ready providers, with every available model reachable', () => {
  const byHarness = writerFixture()
  const available = new Set(['antigravity', 'claude', 'openrouter'])
  const picks = picker.writerPicks(byHarness, { availableHarnesses: available })
  const favorites = new Set([picker.favoriteKey('claude', 'opus'), picker.favoriteKey('openrouter', 'vendor/model-19')])
  const options = { query: '', favorites, availableHarnesses: available, picks, activeKey: 'openrouter:vendor/model-12' }
  const ids = section => section.rows.map(row => row.kind === 'model' ? row.entry.baseId : row.kind === 'pick' ? row.pick.id : `+${row.hidden}`)

  const sections = picker.pickerSections(byHarness, options)
  assert.deepEqual(sections.map(section => section.id), ['picks', 'pinned', 'antigravity', 'claude', 'openrouter'])
  assert.deepEqual(ids(sections[0]), ['best', 'cheapest'])
  assert.deepEqual(ids(sections[1]), ['opus', 'vendor/model-19'])
  assert.deepEqual(ids(sections[2]), ['', 'gemini-4-neon', 'gemini-4-hydrogen'])
  assert.deepEqual(ids(sections[3]), ['', 'opus', 'sonnet', 'haiku'])
  // A long list keeps Default, the model in use, Dhivehi and pinned models, then offers the rest.
  assert.deepEqual(ids(sections[4]), [
    '', 'google/gemini-4-hydrogen', 'anthropic/claude-haiku-5-5', 'vendor/model-0', 'vendor/model-12', 'vendor/model-19', '+17',
  ])
  const keys = sections.flatMap(section => section.rows.map(row => row.key))
  assert.equal(new Set(keys).size, keys.length)

  const open = picker.pickerSections(byHarness, { ...options, expanded: new Set(['openrouter']) })
  assert.equal(open[4].rows.length, 23)
  assert.equal(open[4].rows.every(row => row.kind === 'model'), true)

  // Search includes collapsed models from ready providers.
  const search = picker.pickerSections(byHarness, { ...options, query: 'model-7' })
  assert.deepEqual(search.map(section => [section.id, ids(section)]), [['openrouter', ['vendor/model-7']]])
  const gpt = picker.pickerSections(byHarness, { ...options, query: 'codex gpt' })
  assert.deepEqual(gpt, [])

  // A writer can search by what they want, not only by name.
  const dhivehi = picker.pickerSections(byHarness, { ...options, query: 'dhivehi' })
  assert.deepEqual(dhivehi.map(section => [section.id, ids(section)]), [
    ['picks', ['best', 'cheapest']],
    ['antigravity', ['gemini-4-neon', 'gemini-4-hydrogen']],
    ['claude', ['opus', 'sonnet', 'haiku']],
    ['openrouter', ['google/gemini-4-hydrogen', 'anthropic/claude-haiku-5-5']],
  ])
  for (const query of ['thaana', 'ދިވެހި', 'ތާނަ']) {
    assert.deepEqual(picker.pickerSections(byHarness, { ...options, query }), dhivehi)
  }
  const cheap = picker.pickerSections(byHarness, { ...options, query: 'cheap' })
  assert.deepEqual(cheap.map(section => [section.id, ids(section)]), [
    ['picks', ['cheapest']],
    ['claude', ['haiku']],
    ['openrouter', ['anthropic/claude-haiku-5-5']],
  ])
})

test('filter chips narrow the list to a concept or one provider, and search still applies', () => {
  const byHarness = writerFixture()
  const available = new Set(['antigravity', 'claude', 'openrouter'])
  const picks = picker.writerPicks(byHarness, { availableHarnesses: available })
  const favorites = new Set([picker.favoriteKey('claude', 'opus'), picker.favoriteKey('openrouter', 'vendor/model-19')])
  const options = { query: '', favorites, availableHarnesses: available, picks, activeKey: 'openrouter:vendor/model-12' }
  const ids = section => section.rows.map(row => row.kind === 'model' ? row.entry.baseId : row.kind === 'pick' ? row.pick.id : `+${row.hidden}`)
  const lay = extra => picker.pickerSections(byHarness, { ...options, ...extra }).map(section => [section.id, ids(section)])

  assert.deepEqual(picker.PICKER_CONCEPT_FILTERS.map(item => item.label), ['All', 'Picks', 'Pinned'])
  assert.equal(picker.PICKER_CONCEPT_FILTERS.find(item => item.id === 'picks').title, 'Best overall, Cheapest good and Most quota left')
  assert.deepEqual(lay({ filter: 'picks', query: 'THAANA' }), [['picks', ['best', 'cheapest']]])
  assert.deepEqual(lay({ filter: 'pinned', query: 'dhivehi' }), [['pinned', ['opus']]])
  // All is the unfiltered sheet.
  assert.deepEqual(lay({ filter: 'all' }), lay({}))
  assert.deepEqual(lay({ filter: 'picks' }), [['picks', ['best', 'cheapest']]])
  assert.deepEqual(lay({ filter: 'pinned' }), [['pinned', ['opus', 'vendor/model-19']]])
  // Dhivehi lists every Gemini and Claude model from every provider, with nothing held back.
  assert.deepEqual(lay({ filter: 'dhivehi' }), [
    ['antigravity', ['gemini-4-neon', 'gemini-4-hydrogen']],
    ['claude', ['opus', 'sonnet', 'haiku']],
    ['openrouter', ['google/gemini-4-hydrogen', 'anthropic/claude-haiku-5-5']],
  ])
  // A provider chip shows that provider alone, with its whole list open and Default still first.
  assert.deepEqual(lay({ filter: 'claude' }), [['claude', ['', 'opus', 'sonnet', 'haiku']]])
  const router = picker.pickerSections(byHarness, { ...options, filter: 'openrouter' })
  assert.deepEqual(router.map(section => section.id), ['openrouter'])
  assert.equal(router[0].rows.length, 23)
  assert.equal(router[0].rows.every(row => row.kind === 'model'), true)
  assert.deepEqual(lay({ filter: 'codex' }), [])
  // Search runs inside the filter.
  assert.deepEqual(lay({ filter: 'openrouter', query: 'model-7' }), [['openrouter', ['vendor/model-7']]])
  assert.deepEqual(lay({ filter: 'claude', query: 'model-7' }), [])
  assert.deepEqual(lay({ filter: 'pinned', query: 'opus' }), [['pinned', ['opus']]])
  assert.deepEqual(lay({ filter: 'dhivehi', query: 'haiku' }), [['claude', ['haiku']], ['openrouter', ['anthropic/claude-haiku-5-5']]])
  assert.deepEqual(lay({ filter: 'picks', query: 'cheap' }), [['picks', ['cheapest']]])
  const keys = picker.pickerSections(byHarness, { ...options, filter: 'dhivehi' }).flatMap(section => section.rows.map(row => row.key))
  assert.equal(new Set(keys).size, keys.length)
})

test('cached models, picks and pins disappear when their providers become unavailable', () => {
  const entries = writerFixture()
  const availableHarnesses = new Set(['codex', 'antigravity'])
  const favorites = new Set(['claude:haiku', 'grok:grok-4.6', 'openrouter:vendor/model-7', 'codex:gpt-5.4'])
  const all = new Set(Object.keys(entries))
  const quotaLeft = { grok: 99, claude: 80, codex: 50 }
  const picks = picker.writerPicks(entries, { availableHarnesses: all, quotaLeft })
  const options = { availableHarnesses, favorites, picks, query: '' }
  const sections = extra => picker.pickerSections(entries, { ...options, ...extra })

  assert.deepEqual(picker.writerPicks(entries, { availableHarnesses, quotaLeft }).map(pick => pick.entry.harness), ['antigravity'])
  assert.deepEqual(sections().map(section => section.id), ['picks', 'pinned', 'antigravity', 'codex'])
  assert.deepEqual(sections({ filter: 'picks' })[0].rows.map(row => row.pick.entry.harness), ['antigravity'])
  assert.deepEqual(sections({ filter: 'pinned' })[0].rows.map(row => row.entry.harness), ['codex'])
  assert.deepEqual(sections({ filter: 'dhivehi' }).map(section => section.id), ['antigravity'])
  for (const query of ['claude', 'haiku', 'grok', 'openrouter', 'vendor/model-7']) {
    for (const filter of ['all', 'picks', 'pinned', 'dhivehi']) assert.deepEqual(sections({ filter, query }), [])
  }
  assert.deepEqual(sections({ availableHarnesses: new Set() }), [])
  assert.equal(sections({ filter: 'pinned', availableHarnesses: all })[0].rows.length, 4)
})

test('the open picker shows only ready provider chips and offers AI Setup when none are ready', async () => {
  const OpenPicker = (await server.ssrLoadModule('open-model-picker')).default
  const previous = assistantStore.harnesses
  const render = (...ready) => {
    assistantStore.harnesses = ['codex', 'antigravity', 'claude', 'grok', 'openrouter']
      .map(id => ({ id, available: ready.includes(id) }))
    return renderSvelte(OpenPicker, {
      props: { running: { harness: 'claude', model: 'haiku', effort: '' }, onsetup: () => {} },
    }).html
  }
  try {
    const two = render('codex', 'antigravity')
    assert.deepEqual([...two.matchAll(/<button[^>]*aria-label="([^"]+) models"/g)].map(match => match[1]), ['Codex', 'Antigravity'])
    assert.doesNotMatch(two, /claude|haiku|grok|openrouter|Not installed|Add an API key|Set up/i)
    const one = render('codex')
    assert.doesNotMatch(one, /class="providers|aria-label="Codex models"/)
    assert.match(one, /Filter models/)
    assert.match(one, /Open AI Setup/)
    const none = render()
    assert.doesNotMatch(none, /Filter models|Search models|class="providers|role="option"/)
    assert.match(none, /No AI providers are ready yet\./)
    assert.match(none.replace(/<!--.*?-->/g, ''), /<button[^>]*>Open AI Setup<\/button>/)
    assert.match(none, /title="Open AI Setup"/)
  } finally {
    assistantStore.harnesses = previous
  }
})

test('saved models missing from a ready provider stay out of the picker without losing their settings', async () => {
  const OpenPicker = (await server.ssrLoadModule('open-model-picker')).default
  const { harnesses, models, preference } = assistantStore
  const favorites = modelPickerStore.favorites
  try {
    assistantStore.harnesses = [{ id: 'codex', available: true }]
    assistantStore.models = { codex: [{ id: 'gpt-5.4', label: 'GPT-5.4' }] }
    assistantStore.preference = { ...preference, provider: 'codex', models: { codex: 'retired-model' } }
    modelPickerStore.favorites = new Set(['codex:retired-model'])
    const render = () => renderSvelte(OpenPicker, { props: { onsetup: () => {} } }).html
    const missing = render()
    assert.doesNotMatch(missing, /retired-model|Unpin/)
    assert.match(missing, /Choose model/)
    assert.match(missing, /GPT-5.4/)
    assert.equal(assistantStore.selectedModel('codex'), 'retired-model')
    assistantStore.models.codex.push({ id: 'retired-model', label: 'Restored model' })
    assert.match(render(), /Unpin Restored model/)
  } finally {
    Object.assign(assistantStore, { harnesses, models, preference })
    modelPickerStore.favorites = favorites
  }
})

test('the picker sheet matches the chat sidebar and stays compact in the slip', () => {
  const source = readFileSync(new URL('../src/lib/components/ModelPicker.svelte', import.meta.url), 'utf8')
  // Chips: three concepts, then the available provider chips.
  assert.match(source, /<div class="filters" role="toolbar" aria-label="Filter models">\s*\{#each PICKER_CONCEPT_FILTERS as item/)
  assert.doesNotMatch(source, /'openrouter'/)
  assert.match(source, /class="filter-chip provider"[^>]*aria-pressed=\{filter === harness\}\s*aria-label=[^]*?onclick=\{\(\) => setFilter\(harness\)\}>\s*<ProviderIcon provider=\{harness\}/)
  assert.match(source, /pickerSections\(entriesByHarness, \{\s*query,\s*filter,/)
  // In chat the sheet takes the sidebar's width and stays inside it; the slip panel is about 310px.
  assert.match(source, /variant === 'chat' \? trigger\.closest<HTMLElement>\('\.chat-sidebar, \.bottom-chat'\)\?\.getBoundingClientRect\(\)/)
  assert.match(source, /const maxWidth = host && host\.width > 0 \? Math\.max\(0, Math\.min\(host\.width - 16, vw - 2 \* edge\)\) : 0/)
  assert.match(source, /setStyle\('width', maxWidth > 0 \? maxWidth \+ 'px' : ''\)/)
  assert.match(source, /overlayBounds\(rect, vh, edge, gap, winTitleBarHeight\)/)
  assert.match(source, /setStyle\('bottom', aboveBottom \+ 'px'\)\s*setStyle\('top', 'auto'\)/)
  assert.match(source, /const maxH = Math\.max\(0, Math\.min\(480, placeAbove \? above : below\)\)/)
  assert.doesNotMatch(source, /requestAnimationFrame/)
  assert.match(source, /\.picker-shell \{[^}]*container: picker \/ inline-size;/)
  assert.doesNotMatch(source, /\.model-picker-popover \{[^}]*container:/)
  assert.match(source, /:global\(\.filter-chip\.provider\) \{ flex: 1 0 auto;/)
  assert.match(source, /\.model-list \{[^}]*min-block-size: 0;/)
  assert.match(source, /\.model-picker-popover\.slip \{ inline-size: min\(310px, calc\(100vw - 16px\)\); \}/)
  assert.doesNotMatch(source, /inline-size: min\(420px/)
  // Thinking Level stays one row and the writer's keys stay with the picker.
  assert.match(source, /<SegmentedControl label=\{`Thinking · \$\{thinkingEntry\.shortLabel\}`\} value=\{thinkingLevel\}[^]*?onchange=\{selectThinking\}/)
  assert.match(source, /\.thinking-strip :global\(\.ui-choices\) \{\s*flex-wrap: nowrap;/)
  assert.match(source, /document\.addEventListener\('keydown', handlePopoverKeydown, true\)/)
  assert.doesNotMatch(source, /border-radius: 50%/, 'no dots')
})

test('persists favorites and thinking levels in localStorage across reloads', () => {
  stored.clear()

  const favs = new Set([picker.favoriteKey('codex', 'gpt-5.4')])
  picker.saveFavorites(favs)
  const reloadedFavs = picker.loadFavorites()
  assert.equal(reloadedFavs.has('codex:gpt-5.4'), true)

  const thinking = {
    [picker.thinkingKey('codex', 'gpt-5.4')]: 'extra',
    [picker.thinkingKey('claude', 'opus')]: 'high',
  }
  picker.saveThinkingMap(thinking)
  const reloadedThinking = picker.loadThinkingMap()
  assert.equal(reloadedThinking['codex:gpt-5.4'], 'extra')
  assert.equal(reloadedThinking['claude:opus'], 'high')
})

test('modelPicker store switches providers, pins favorites, and persists thinking levels', () => {
  stored.clear()
  assistantStore.harnesses = [
    { id: 'antigravity', label: 'Antigravity', available: true },
    { id: 'codex', label: 'Codex', available: true },
    { id: 'claude', label: 'Claude Code', available: true },
    { id: 'openrouter', label: 'OpenRouter', available: false },
  ]
  assistantStore.models = {
    antigravity: [
      { id: '', label: 'Default' },
      { id: 'gemini-4-hydrogen-low', label: 'Gemini 4 Hydrogen (Low)' },
      { id: 'gemini-4-hydrogen-high', label: 'Gemini 4 Hydrogen (High)' },
    ],
    codex: [
      { id: '', label: 'Default' },
      { id: 'gpt-5.4', label: 'GPT-5.4', efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
    ],
    claude: [
      { id: '', label: 'Default' },
      { id: 'opus', label: 'Opus', efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
      { id: 'haiku', label: 'Haiku' },
    ],
  }

  // Toggle favorite on/off
  assert.equal(modelPickerStore.toggleFavorite('codex', 'gpt-5.4'), true)
  assert.equal(modelPickerStore.isFavorite('codex', 'gpt-5.4'), true)
  assert.equal(picker.loadFavorites().has('codex:gpt-5.4'), true)

  // Select grouped Antigravity model and switch thinking level
  const hydrogen = modelPickerStore.entriesFor('antigravity').find(e => e.baseId === 'gemini-4-hydrogen')
  assert.ok(hydrogen)
  modelPickerStore.selectEntry(hydrogen, 'low')
  assert.equal(assistantStore.defaultProvider, 'antigravity')
  assert.equal(assistantStore.selectedModel('antigravity'), 'gemini-4-hydrogen-low')
  assert.equal(modelPickerStore.activeSelection().effortLabel, 'Low')

  modelPickerStore.applyThinkingLevel(hydrogen, 'high')
  assert.equal(assistantStore.selectedModel('antigravity'), 'gemini-4-hydrogen-high')
  assert.equal(modelPickerStore.activeSelection().effortLabel, 'High')
  assert.equal(picker.loadThinkingMap()['antigravity:gemini-4-hydrogen'], 'high')

  // Switch provider to Codex with Extra thinking level
  const gpt = modelPickerStore.entriesFor('codex').find(e => e.baseId === 'gpt-5.4')
  assert.ok(gpt)
  assert.deepEqual(gpt.levels, ['low', 'medium', 'high', 'extra', 'max'])
  // Before the user picks a level the run sends Low.
  assert.equal(modelPickerStore.effortFor('codex', 'gpt-5.4'), 'low')
  modelPickerStore.selectEntry(gpt, 'extra')
  assert.equal(assistantStore.defaultProvider, 'codex')
  assert.equal(assistantStore.selectedModel('codex'), 'gpt-5.4')
  assert.equal(modelPickerStore.activeSelection().modelLabel, 'GPT-5.4')
  assert.equal(modelPickerStore.activeSelection().effortLabel, 'Extra')
  // The chosen level really reaches the run request as the provider effort.
  assert.equal(modelPickerStore.effortFor('codex', 'gpt-5.4'), 'xhigh')
  assert.equal(modelPickerStore.effortFor('antigravity', 'gemini-4-hydrogen-high'), '')
  assert.equal(modelPickerStore.effortFor('claude', 'haiku'), '')
  assert.equal(modelPickerStore.effortFor('codex', ''), '')
  // A stored Default from an older build falls back to Low.
  localStorage.setItem('edzet.model-thinking.v1', JSON.stringify({ 'claude:opus': 'default' }))
  assert.deepEqual(picker.loadThinkingMap(), {})
})

test('marks the models that are great at Dhivehi', () => {
  const fit = (harness, baseId, label = baseId) => picker.dhivehiFit({ harness, baseId, label, isDefault: false })
  assert.deepEqual(fit('antigravity', 'gemini-4-hydrogen', 'Gemini 4 Hydrogen'), { great: true, rank: 'best' })
  assert.deepEqual(fit('openrouter', 'google/gemini-4-hydrogen'), { great: true, rank: 'best' })
  assert.deepEqual(fit('antigravity', 'gemini-4-neon', 'Gemini 4 Neon'), { great: true, rank: '' })
  assert.deepEqual(fit('antigravity', 'claude-opus-5-5', 'Claude Opus 5.5'), { great: true, rank: '' })
  assert.deepEqual(fit('claude', 'haiku', 'Haiku'), { great: true, rank: 'cheapest' })
  assert.deepEqual(fit('claude', 'opus', 'Opus'), { great: true, rank: '' })
  assert.deepEqual(fit('openrouter', 'anthropic/claude-haiku-5-5', 'Anthropic: Claude Haiku 5.5'), { great: true, rank: 'cheapest' })
  assert.deepEqual(fit('codex', 'gpt-6.2-sol', 'GPT-6.2-Sol'), { great: false, rank: '' })
  assert.deepEqual(fit('openrouter', 'openai/gpt-hydrogen'), { great: false, rank: '' })
  assert.deepEqual(picker.dhivehiFit({ harness: 'claude', baseId: '', label: 'Default', isDefault: true }), { great: false, rank: '' })
})

test('resolves keyboard shortcuts (⌘1-⌘9, Arrow keys, Enter, Escape)', () => {
  // ⌘1..⌘9 on macOS
  const cmd3 = picker.resolvePickerKeyAction(
    { key: '3', metaKey: true },
    { highlightedIndex: 0, visibleCount: 8, mac: true, inSearchOrList: true },
  )
  assert.deepEqual(cmd3, { type: 'selectIndex', index: 2 })

  // Ctrl+2 on non-macOS
  const ctrl2 = picker.resolvePickerKeyAction(
    { key: '2', ctrlKey: true },
    { highlightedIndex: 0, visibleCount: 5, mac: false, inSearchOrList: true },
  )
  assert.deepEqual(ctrl2, { type: 'selectIndex', index: 1 })

  // Out-of-bounds shortcut ignored
  const cmd9 = picker.resolvePickerKeyAction(
    { key: '9', metaKey: true },
    { highlightedIndex: 0, visibleCount: 3, mac: true, inSearchOrList: true },
  )
  assert.equal(cmd9, null)

  // ArrowDown / ArrowUp wrap cleanly
  assert.deepEqual(
    picker.resolvePickerKeyAction(
      { key: 'ArrowDown' },
      { highlightedIndex: 3, visibleCount: 4, mac: true, inSearchOrList: true },
    ),
    { type: 'moveHighlight', nextIndex: 0 },
  )
  assert.deepEqual(
    picker.resolvePickerKeyAction(
      { key: 'ArrowUp' },
      { highlightedIndex: 0, visibleCount: 4, mac: true, inSearchOrList: true },
    ),
    { type: 'moveHighlight', nextIndex: 3 },
  )

  // Enter selects highlighted row from search or list
  assert.deepEqual(
    picker.resolvePickerKeyAction(
      { key: 'Enter' },
      { highlightedIndex: 2, visibleCount: 4, mac: true, inSearchOrList: true },
    ),
    { type: 'selectHighlighted' },
  )

  // Escape closes
  assert.deepEqual(
    picker.resolvePickerKeyAction(
      { key: 'Escape' },
      { highlightedIndex: 1, visibleCount: 4, mac: true, inSearchOrList: true },
    ),
    { type: 'close' },
  )

  // IME composition ignored
  assert.equal(
    picker.resolvePickerKeyAction(
      { key: 'Enter', isComposing: true },
      { highlightedIndex: 0, visibleCount: 4, mac: true, inSearchOrList: true },
    ),
    null,
  )
})

test('ModelPicker SSR renders trigger pill with active model, effort tag, and zero disclosure chevrons', async () => {
  const { html } = renderSvelte(ModelPickerComponent, {
    props: { disabled: false, onsetup: () => {} },
  })
  assert.ok(html.includes('GPT-5.4'))
  assert.ok(html.includes('Extra'))
  const { plugins } = await server.ssrLoadModule('/src/lib/plugins/runtime.svelte.ts')
  const trigger = () => renderSvelte(ModelPickerComponent, {
    props: { running: { harness: 'claude', model: 'haiku', effort: '' }, onsetup: () => {} },
  })
  assert.doesNotMatch(trigger().html, /Supports Dhivehi/)
  const previous = plugins.list
  plugins.list = [{ id: 'dhivehi-thaana', enabled: true }]
  const supported = trigger().html
  plugins.list = previous
  assert.match(supported, /aria-label="Claude Code · Haiku\. Supports Dhivehi\. Change model/)
  assert.doesNotMatch(html, /Supports Dhivehi/)
  // The inline action slip uses the same picker with a smaller trigger.
  const slip = renderSvelte(ModelPickerComponent, { props: { variant: 'slip', onsetup: () => {} } }).html
  assert.ok(slip.includes('picker-trigger') && slip.includes('slip'))
  assert.ok(slip.includes('GPT-5.4'))
  assert.equal(html.includes('▸'), false)
  assert.equal(html.includes('▼'), false)
})

test('Thinking renders a collapsed disclosure with a measured duration and no raw chevron glyphs', () => {
  const { html } = renderSvelte(ThinkingComponent, {
    props: { text: 'Private chain of reasoning', live: false, duration: 4 },
  })
  assert.ok(html.includes('Thought for 4s'))
  assert.ok(html.includes('aria-expanded="false"'))
  assert.equal(html.includes('Private chain of reasoning'), false)
  assert.equal(html.includes('▸'), false)
  assert.equal(html.includes('▼'), false)

  const live = renderSvelte(ThinkingComponent, { props: { text: '', live: true } }).html
  assert.ok(live.includes('Thinking…'))
})

test('MCP activity renders a compact tool pill with status and keeps arguments collapsed', () => {
  const { html } = renderSvelte(MCPActivityComponent, {
    props: { call: { kind: 'mcp', callId: 'c1', toolName: 'edzet_update_document', status: 'Running',
      arguments: '{"id":"doc-1","apiKey":"sk-live-secret"}' } },
  })
  assert.ok(html.includes('edzet_update_document'))
  assert.ok(html.includes('Running'))
  assert.ok(html.includes('aria-expanded="false"'))
  assert.equal(html.includes('sk-live-secret'), false)
  assert.equal(html.includes('{"id"'), false)
})

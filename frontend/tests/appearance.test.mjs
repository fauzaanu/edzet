import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
import postcss from 'postcss'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'

function createViteServer() {
  const root = fileURLToPath(new URL('..', import.meta.url))
  return createServer({ root })
}

function makeFakeDOM() {
  const props = new Map()
  const style = {
    setProperty(name, value) { props.set(name, String(value)) },
    removeProperty(name) { props.delete(name) },
    getPropertyValue(name) { return props.get(name) ?? '' },
  }
  return { props, document: { documentElement: { style } } }
}

function makeStorage(initial = {}) {
  const map = new Map(Object.entries(initial))
  return {
    map,
    api: {
      getItem: key => (map.has(key) ? map.get(key) : null),
      setItem: (key, value) => { map.set(key, String(value)) },
      removeItem: key => { map.delete(key) },
    },
  }
}

test('semantic design tokens apply and reset both --appearance-* and semantic CSS variables', async t => {
  const prevDoc = globalThis.document
  const prevStorage = globalThis.localStorage
  const dom = makeFakeDOM()
  const storage = makeStorage()
  globalThis.document = dom.document
  globalThis.localStorage = storage.api
  t.after(() => {
    globalThis.document = prevDoc
    globalThis.localStorage = prevStorage
  })

  const server = await createViteServer()
  t.after(() => server.close())

  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const { semanticTokens, primaryCssVar } = await server.ssrLoadModule('/src/lib/appearance/tokens.ts')

  // Curated catalog stays compact and every control has valid bounds.
  assert.ok(appearance.controls.length >= semanticTokens.length + 12)
  assert.ok(appearance.controls.length < 100)
  assert.equal(new Set(appearance.controls.map(c => c.id)).size, appearance.controls.length)
  for (const c of appearance.controls) {
    assert.match(c.id, /^[a-z0-9-]{1,160}$/)
    assert.ok(c.defaultValue >= c.min && c.defaultValue <= c.max, c.id)
  }

  // Semantic tokens emit both --appearance-* and semantic design token CSS vars.
  appearance.set('ui-scale', 115)
  assert.equal(dom.props.get('--appearance-ui-scale'), '115%')
  assert.equal(dom.props.get('--ui-scale'), '1.15')
  assert.equal(primaryCssVar('ui-scale'), '--ui-scale')

  appearance.set('ui-radius', 14)
  assert.equal(dom.props.get('--appearance-ui-radius'), '14px')
  assert.equal(dom.props.get('--ui-radius'), '14px')
  assert.equal(dom.props.get('--ui-radius-scale'), '1.75')

  appearance.set('ui-density', 90)
  assert.equal(dom.props.get('--appearance-ui-density'), '90%')
  assert.equal(dom.props.get('--ui-density'), '0.9')

  appearance.set('ui-spacing', 12)
  assert.equal(dom.props.get('--appearance-ui-spacing'), '12px')
  assert.equal(dom.props.get('--ui-spacing'), '12px')

  appearance.set('ui-font-size', 15)
  assert.equal(dom.props.get('--appearance-ui-font-size'), '15px')
  assert.equal(dom.props.get('--font-size-ui'), '15px')
  assert.equal(dom.props.get('--ui-font-scale'), '1.1111')

  appearance.set('ui-icon-size', 22)
  assert.equal(dom.props.get('--appearance-ui-icon-size'), '22px')
  assert.equal(dom.props.get('--ui-icon-size'), '22px')
  assert.equal(dom.props.get('--ui-icon-scale'), '1.375')
  assert.equal(primaryCssVar('ui-icon-size'), '--ui-icon-size')
  appearance.reset('ui-icon-size')
  assert.equal(appearance.value('ui-icon-size'), 16)
  assert.equal(dom.props.has('--ui-icon-size'), false)
  assert.equal(dom.props.has('--ui-icon-scale'), false)

  appearance.set('mono-font-size', 15)
  assert.equal(dom.props.get('--appearance-mono-font-size'), '15px')
  assert.equal(dom.props.get('--font-size-mono'), '15px')

  appearance.set('heading-scale', 125)
  assert.equal(dom.props.get('--appearance-heading-scale'), '125%')
  assert.equal(dom.props.get('--font-size-heading'), '1.25')

  appearance.set('files-width', 280)
  assert.equal(dom.props.get('--appearance-files-width'), '280px')
  assert.equal(dom.props.get('--sidebar-width'), '280px')

  appearance.set('document-width', 960)
  assert.equal(dom.props.get('--appearance-document-width'), '960px')

  // Persisted to localStorage.
  const persisted = JSON.parse(storage.map.get('edzet.appearance.v1'))
  assert.equal(persisted['ui-radius'], 14)
  assert.equal(persisted['document-width'], 960)
  assert.equal(persisted['files-width'], 280)

  // Single reset clears both --appearance-* and semantic vars for that token only.
  appearance.reset('ui-radius')
  assert.equal(dom.props.has('--appearance-ui-radius'), false)
  assert.equal(dom.props.has('--ui-radius'), false)
  assert.equal(dom.props.has('--ui-radius-scale'), false)
  assert.equal(appearance.modified('ui-radius'), false)
  assert.equal(appearance.value('ui-radius'), 8)
  assert.equal(appearance.modified('ui-scale'), true)

  // Reset all clears every override and CSS variable.
  appearance.reset()
  assert.equal(dom.props.size, 0)
  assert.equal(appearance.modifiedControls.length, 0)
})

test('persistence migrates stale legacy generated keys without throwing and preserves valid & plugin-dock widths', async t => {
  const prevDoc = globalThis.document
  const prevStorage = globalThis.localStorage
  const dom = makeFakeDOM()
  const storage = makeStorage({
    'edzet.appearance.v1': JSON.stringify({
      'masthead-settings-button-icon-size': 21,
      'app-button-padding-top': 12,
      'document-tree-div-scale': 120,
      'ui-radius': 12,
      'document-width': 900,
      'files-width': 999999, // out of range -> dropped
      'plugin-dock-demo-abc-width': 310,
      'corrupt-string': 'bad',
    }),
    'edzet.appearance.units.v1': JSON.stringify({
      'masthead-settings-button-icon-size': 'px',
    }),
  })
  globalThis.document = dom.document
  globalThis.localStorage = storage.api
  t.after(() => {
    globalThis.document = prevDoc
    globalThis.localStorage = prevStorage
  })

  const server = await createViteServer()
  t.after(() => server.close())

  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')

  // Valid overrides restored and applied to CSS vars.
  assert.equal(appearance.value('ui-radius'), 12)
  assert.equal(appearance.value('document-width'), 900)
  assert.equal(dom.props.get('--ui-radius'), '12px')
  assert.equal(dom.props.get('--appearance-document-width'), '900px')

  // Out-of-range value reverted to default.
  assert.equal(appearance.modified('files-width'), false)
  assert.equal(appearance.value('files-width'), 244)

  // Legacy units key deleted and stale AST keys pruned from persisted JSON.
  assert.equal(storage.map.has('edzet.appearance.units.v1'), false)
  const cleaned = JSON.parse(storage.map.get('edzet.appearance.v1'))
  assert.deepEqual(cleaned, {
    'plugin-dock-demo-abc-width': 310,
    'ui-radius': 12,
    'document-width': 900,
  })

  // Dynamic plugin dock width registration restores the dormant persisted width.
  appearance.register({
    id: 'plugin-dock-demo-abc-width',
    group: 'Layout',
    label: 'Left dock width · demo',
    defaultValue: 264,
    min: 200,
    max: 480,
    step: 1,
    unit: 'px',
  })
  assert.equal(appearance.value('plugin-dock-demo-abc-width'), 310)
  assert.equal(dom.props.get('--appearance-plugin-dock-demo-abc-width'), '310px')

  // Unregistering clears CSS var while preserving dormant width for re-registration.
  appearance.unregister('plugin-dock-demo-abc-width')
  assert.equal(dom.props.has('--appearance-plugin-dock-demo-abc-width'), false)
  appearance.register({
    id: 'plugin-dock-demo-abc-width',
    group: 'Layout',
    label: 'Left dock width · demo',
    defaultValue: 264,
    min: 200,
    max: 480,
    step: 1,
    unit: 'px',
  })
  assert.equal(appearance.value('plugin-dock-demo-abc-width'), 310)
  appearance.unregister('plugin-dock-demo-abc-width')
  appearance.reset()
})

test('MCP appearance tool handlers inspect, update, validate, navigate and reset controls', async t => {
  const server = await createViteServer()
  t.after(() => server.close())

  const { appearance } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const { handleAppearance } = await server.ssrLoadModule('/src/lib/appearance/tools.ts')
  const { connectAppearance } = await server.ssrLoadModule('/src/lib/studioView.ts')

  const visits = []
  t.after(connectAppearance({ open: async id => visits.push(id) }))

  const page = await handleAppearance({ action: 'get', query: 'corner radius' })
  assert.equal(page.controls.length, 1)
  assert.equal(page.controls[0].id, 'ui-radius')
  assert.equal(page.controls[0].value, 8)
  assert.equal(page.controls[0].modified, false)
  assert.deepEqual(visits, ['ui-radius'])

  await handleAppearance({
    action: 'update',
    values: { 'ui-radius': 12, 'files-width': 281, 'document-width': 920 },
    background: true,
  })
  assert.deepEqual(visits, ['ui-radius'])
  assert.equal(appearance.value('ui-radius'), 12)
  assert.equal(appearance.value('files-width'), 281)
  assert.equal(appearance.value('document-width'), 920)

  for (const [query, id] of [['icons size', 'ui-icon-size'], ['interface text size', 'ui-font-size']]) {
    const result = await handleAppearance({ action: 'get', query })
    assert.deepEqual(result.controls.map(c => c.id), [id])
    assert.equal(visits.at(-1), id)
  }

  const cards = await handleAppearance({ action: 'get', query: 'project card color' })
  assert.deepEqual(cards.controls.map(c => c.id), ['activeProjectColor', 'inactiveProjectColor'])
  assert.equal(visits.at(-1), 'activeProjectColor')

  // Atomic validation rejects invalid values without mutating valid sibling keys.
  for (const invalid of [
    { activeProjectColor: 'blue' },
    { inactiveProjectColor: '#1234' },
    { 'ui-icon-size': 23 },
    { 'chat-width': 0 },
    { 'ui-scale': 500 },
    { theme: 'missing' },
    { 'masthead-legacy-removed': 4 },
    { fontSize: '22' },
  ]) {
    await assert.rejects(handleAppearance({ action: 'update', values: { 'files-width': 320, ...invalid } }))
    assert.equal(appearance.value('files-width'), 281)
  }

  await handleAppearance({ action: 'reset', keys: ['ui-radius'] })
  assert.equal(appearance.value('ui-radius'), 8)
  assert.equal(appearance.modified('ui-radius'), false)
  assert.equal(appearance.modified('files-width'), true)

  await handleAppearance({ action: 'reset', all: true })
  assert.equal(appearance.modified('files-width'), false)
  assert.equal(appearance.modified('document-width'), false)
})

test('Appearance defaults resolve to the same values as the shared desktop and Android tokens', async t => {
  const server = await createViteServer()
  t.after(() => server.close())
  const { semanticTokens, semanticCssValues } = await server.ssrLoadModule('/src/lib/appearance/tokens.ts')
  const { defaultAccent, accentPalette } = await server.ssrLoadModule('/src/lib/accent.ts')
  const sheet = postcss.parse(readFileSync(new URL('../src/app.css', import.meta.url), 'utf8'))
  const values = new Map()
  sheet.walkDecls(/^--/, decl => {
    if (['.app', ':root'].includes(decl.parent.selector)) values.set(decl.prop, decl.value)
  })
  for (const control of semanticTokens) {
    for (const [key, value] of Object.entries(semanticCssValues(control.id, control.defaultValue))) {
      const css = values.get(key).replace(/^var\(--appearance-[\w-]+, (.+)\)$/, '$1')
      assert.equal(css, value, key)
    }
  }
  const accent = accentPalette(defaultAccent)
  assert.ok(values.get('--accent').includes(accent.light))
  assert.ok(values.get('--accent').includes(accent.dark))
  assert.ok(values.get('--accent-solid').includes(accent.fill))
  assert.ok(values.get('--fs-control').includes(semanticTokens.find(t => t.id === 'ui-font-size').defaultValue + 'px'))
})

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { instrument } from '../appearance.mjs'

test('appearance keeps CSS fallbacks and gives repeated icons independent controls', () => {
  const { controls, code } = instrument(`
    <script>import { X } from '@lucide/svelte'</script>
    <button aria-label="Close"><X size={14}/><X size={16}/></button>
    <style>button { font-size: var(--fs-12); padding: 4px 8px; width: calc(100% - 2px) }</style>
  `, 'lib/components/Example.svelte', new Map([['--fs-12', '12px']]))
  assert.match(code, /var\(--appearance-example-button-font-size, var\(--fs-12\)\)/)
  assert.match(code, /width: calc\(100% - 2px\)/)
  assert.deepEqual(controls.filter(c => c.label.includes('Icon size')).map(c => c.defaultValue), [14, 16])
  assert.equal(new Set(controls.map(c => c.id)).size, controls.length)
})

test('desktop catalog, agent navigation, validation and reset use the same controls', async t => {
  const root = fileURLToPath(new URL('..', import.meta.url))
  const server = await createServer({
    root, cacheDir: root + '/node_modules/.vite-appearance', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  t.after(() => server.close())
  const { appearance, iconSize } = await server.ssrLoadModule('/src/lib/appearance/index.svelte.ts')
  const { handleAppearance } = await server.ssrLoadModule('/src/lib/appearance/tools.ts')
  const { connectAppearance } = await server.ssrLoadModule('/src/lib/studioView.ts')
  const visits = []
  t.after(connectAppearance({ open: async id => visits.push(id) }))
  const { controls } = appearance
  assert.ok(controls.length > 4000)
  for (const c of controls) {
    assert.match(c.id, /^[a-z0-9-]{1,160}$/)
    assert.ok(c.defaultValue >= c.min && c.defaultValue <= c.max, c.id)
  }
  const page = await handleAppearance({ action: 'get', query: 'masthead appearance icon' })
  const id = page.controls[0].id
  assert.deepEqual(visits, [id])
  assert.equal(iconSize(id, 16), 16)
  const values = { [id]: 21, 'files-width': 281 }
  await handleAppearance({ action: 'update', values, background: true })
  assert.deepEqual(visits, [id])
  assert.equal(iconSize(id, 16), 21)
  const cards = await handleAppearance({ action: 'get', query: 'project card color' })
  assert.deepEqual(cards.controls.map(c => c.id), ['activeProjectColor', 'inactiveProjectColor'])
  assert.equal(visits.at(-1), 'activeProjectColor')
  for (const invalid of [{ activeProjectColor: 'blue' }, { inactiveProjectColor: '#1234' }, { 'chat-width': 0 }, { theme: 'missing' }, { unknown: 4 }, { fontSize: '22' }]) {
    await assert.rejects(handleAppearance({ action: 'update', values: { 'files-width': 320, ...invalid } }))
    assert.equal(appearance.value('files-width'), 281)
  }
  await handleAppearance({ action: 'reset', keys: [id] })
  assert.equal(iconSize(id, 16), 16)
  assert.equal(appearance.modified('files-width'), true)
  await handleAppearance({ action: 'reset', all: true })
  assert.equal(appearance.modified('files-width'), false)
})

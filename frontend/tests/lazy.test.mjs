// Headless checks that dialogs and full views load on demand, once.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, lazy, warm
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-lazy', import.meta.url)),
    root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  ;({ lazy, warm } = await server.ssrLoadModule('/src/lib/lazy.svelte.ts'))
})
after(async () => { await server?.close() })

test('a lazy component loads once and is kept', async () => {
  let calls = 0
  const component = () => 'view'
  const surface = lazy(async () => { calls++; return { default: component } })
  assert.equal(surface.component, undefined)
  assert.equal(calls, 0, 'nothing loads until it is asked for')
  const [first, second] = await Promise.all([surface.load(), surface.load()])
  assert.equal(first, component)
  assert.equal(second, component)
  assert.equal(surface.component, component)
  await surface.load()
  assert.equal(calls, 1)
})

test('a failed load can be retried', async () => {
  let calls = 0
  const surface = lazy(async () => {
    if (++calls === 1) throw new Error('offline')
    return { default: 'view' }
  })
  await assert.rejects(surface.load(), /offline/)
  assert.equal(surface.component, undefined)
  assert.equal(await surface.load(), 'view')
  assert.equal(calls, 2)
})

test('warming loads later and can be cancelled', async () => {
  let calls = 0
  const surface = lazy(async () => { calls++; return { default: 'view' } })
  warm([surface], 5)()
  await new Promise(resolve => setTimeout(resolve, 20))
  assert.equal(calls, 0)
  warm([surface], 5)
  assert.equal(calls, 0)
  await new Promise(resolve => setTimeout(resolve, 20))
  assert.equal(calls, 1)
})

test('the shell imports no dialog or full view statically', () => {
  const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
  const lazyViews = ['components/SettingsView', 'modals/Templates', 'modals/Setup', 'modals/Conflict', 'components/PluginsView', 'htmlDesign/HTMLDesign']
  const app = read('../src/App.svelte')
  for (const view of lazyViews) {
    assert.ok(!new RegExp(`^\\s*import [^(\\n]*${view}\\.svelte'`, 'm').test(app), view + ' is not a static import')
    assert.ok(app.includes(`import('./lib/${view}.svelte')`), view + ' loads on demand')
  }
  assert.match(app, /import Modal from '\.\/lib\/components\/Modal\.svelte'/, 'the dialog frame stays in the shell')
  // The Home pages are gone: the shell opens a mode's item or its blank canvas, which loads no dialog.
  assert.doesNotMatch(app, /StartScreen|PresentationStart|SpreadsheetHome|modals\/Style/)
  assert.ok(!/^\s*import Templates from/m.test(read('../src/lib/components/EmptyCanvas.svelte')))
  // No eagerly loaded module pulls a lazy view back into the first chunk.
  for (const path of ['../src/lib/components/Masthead.svelte', '../src/lib/components/Status.svelte', '../src/lib/ai/BottomChat.svelte', '../src/lib/editor/ThaanaEditor.svelte']) {
    for (const view of lazyViews) assert.ok(!read(path).includes(view + '.svelte'), path + ' imports ' + view)
  }
})

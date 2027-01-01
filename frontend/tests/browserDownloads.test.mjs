import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { createFastViteServer } from './viteTestHelper.mjs'

let server, Events, onBrowserDownload, onBrowserAssetSaved, render, ExportToast, studio, filterAssets

before(async () => {
  server = await createFastViteServer()
  const load = path => server.ssrLoadModule(path)
  ;({ Events } = await load('/src/lib/core/runtime.ts'))
  ;({ onBrowserDownload, onBrowserAssetSaved } = await load('/src/lib/browser/downloads.ts'))
  ;({ filterAssets } = await load('/src/lib/components/folderViewMode.ts'))
  ;({ render } = await load('svelte/server'))
  ;({ default: ExportToast } = await load('/src/lib/components/ExportToast.svelte'))
  ;({ studio } = await load('/src/lib/stores/workspace.svelte.ts'))
})

after(() => server?.close())

function browserEvents(t) {
  const listeners = new Set()
  t.mock.method(Events, 'On', (name, fn) => {
    assert.equal(name, 'browser:changed')
    listeners.add(fn)
    return () => listeners.delete(fn)
  })
  const notices = []
  const stop = onBrowserDownload(item => notices.push(item))
  t.after(stop)
  return { notices, emit: data => listeners.forEach(fn => fn({ data })) }
}

function toast(file, platform = 'darwin') {
  return render(ExportToast, { props: { file, platform, onclose() {} } }).body
}

const filename = 'MIB_Statement_2026.csv'
const vaultPath = '.edzet-assets/' + filename
const fullPath = '/Reports/' + vaultPath
const completed = { operation: 'download_completed', tabId: 'tab', filename, vaultPath, fullPath, sizeBytes: 1536 }

test('completed downloads show the relative Assets path, size and platform actions only for the original folder', t => {
  const { notices, emit } = browserEvents(t)
  emit(completed)
  assert.deepEqual(notices, [{ kind: 'downloaded', filename, path: vaultPath, size: '1.5 KB', fullPath }])
  studio.folder = { path: '/Reports' }
  const html = toast(notices[0])
  assert.match(html, /Downloaded /)
  assert.ok(html.includes(vaultPath) && !html.includes(fullPath))
  assert.match(html, /1\.5 KB/)
  assert.match(html, /Show in Finder/)
  assert.match(toast(notices[0], 'windows'), /Show in File Explorer/)
  assert.match(toast(notices[0], 'linux'), /Show in Files/)
  studio.folder = { path: '/Elsewhere' }
  assert.doesNotMatch(toast(notices[0]), /class="actions/)
})

test('missing fields, Windows separators and mixed-script filenames keep a readable confirmation', t => {
  const { notices, emit } = browserEvents(t)
  emit({ operation: 'download_completed', vaultPath: '.edzet-assets\\ދިވެހި-2026.csv', sizeBytes: 0 })
  emit({ operation: 'download_completed', filename: 'report.csv', sizeBytes: -1 })
  assert.equal(notices[0].filename, 'ދިވެހި-2026.csv')
  assert.equal(notices[0].path, '.edzet-assets/ދިވެހި-2026.csv')
  assert.equal(notices[1].path, '.edzet-assets/report.csv')
  for (const notice of notices) {
    assert.equal(notice.size, '')
    assert.doesNotMatch(toast(notice), /Show in |0 B/)
  }
})

test('failed and blocked downloads report the reason, escape filenames and never offer file actions', t => {
  const { notices, emit } = browserEvents(t)
  emit({ operation: 'download_failed', filename: '<report>.csv', error: 'Disk full' })
  emit({ operation: 'download_failed', state: 'blocked', filename: 'demo.exe', error: 'Unsafe file type' })
  emit({ operation: 'download_failed', error: 'Blocked by policy' })
  emit({ operation: 'download_failed' })
  assert.match(toast(notices[0]), /Download failed[\s\S]*&lt;report(?:&gt;|>)\.csv[\s\S]*Disk full/)
  assert.match(toast(notices[1]), /Download blocked[\s\S]*demo.exe[\s\S]*Unsafe file type/)
  assert.match(toast(notices[2]), /Download blocked/)
  assert.match(toast(notices[3]), /could not be saved to Assets/)
  for (const notice of notices) {
    assert.match(toast(notice), /role="alert"/)
    assert.doesNotMatch(toast(notice), /Show in |class="actions/)
  }
})

test('the first saved download invalidates an empty Assets list, ignoring failures and unrelated changes', t => {
  const { notices, emit } = browserEvents(t)
  let rows = []
  let refreshes = 0
  const stop = onBrowserAssetSaved(() => {
    refreshes++
    rows = filterAssets([{ name: filename, path: vaultPath }], '')
  })
  emit(null)
  emit({ operation: 'tab_updated' })
  emit({ operation: 'download_failed' })
  assert.equal(notices.length, 1)
  assert.equal(refreshes, 0)
  emit(completed)
  assert.equal(refreshes, 1)
  assert.equal(rows[0].path, vaultPath)
  stop()
  emit(completed)
  assert.equal(refreshes, 1)
})

test('regular exports retain their full path and actions', () => {
  const html = toast({ filename: 'export.pdf', path: '/Reports/export.pdf' })
  assert.match(html, /Saved /)
  assert.match(html, /\/Reports\/export.pdf/)
  assert.match(html, /Show in Finder/)
})

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { elapsed, projectBranches, projectFiles, projects, loadFocus, saveFocus } from '../src/lib/components/projectFocus.ts'

const now = 1700000000000, day = 86400000
const focus = {
  old: { pinned: false, files: [] },
  pin: { pinned: true, files: ['deck'] },
  new: { pinned: false, files: [] },
  secondPin: { pinned: true, files: [] },
}

test('all projects stay in the work area in insertion order after the active project and pins', () => {
  const paths = ['old', 'pin', 'new', 'current', 'unknown', 'secondPin']
  const cards = paths.map(path => ({ path, active: path === 'current' }))
  const legacy = { ...focus, old: { ...focus.old, last: now - 30 * day }, new: { ...focus.new, last: 0 } }
  assert.deepEqual(projects(cards, legacy).map(c => c.path), ['current', 'pin', 'secondPin', 'old', 'new', 'unknown'])
  assert.deepEqual(cards.map(c => c.path), paths)
})

test('switching or closing the active project preserves the order of the other projects', () => {
  const paths = ['old', 'pin', 'new', 'secondPin']
  for (const selected of [...paths, undefined]) {
    const cards = paths.map(path => ({ path, active: path === selected }))
    const others = ['pin', 'secondPin', 'old', 'new'].filter(path => path !== selected)
    assert.deepEqual(projects(cards, focus).map(c => c.path), selected ? [selected, ...others] : others)
  }
})

test('pins persist without visit timestamps and corrupt state is ignored', () => {
  let data
  globalThis.localStorage = { getItem: () => data, setItem: (_, value) => { data = value } }
  try {
    data = JSON.stringify({ ...focus, pin: { ...focus.pin, last: 0 }, old: { ...focus.old, last: 'invalid' },
      broken: { pinned: true, files: 'text' } })
    assert.deepEqual(loadFocus(), focus)
    saveFocus(loadFocus())
    assert.deepEqual(JSON.parse(data), focus)
    data = '{'
    assert.deepEqual(loadFocus(), {})
  } finally { delete globalThis.localStorage }
})

test('the Projects sidebar has no settling drawer or settle and restore actions', () => {
  const tree = readFileSync(new URL('../src/lib/components/DocumentTree.svelte', import.meta.url), 'utf8')
  assert.doesNotMatch(tree, /settled|settle project|restore project/i)
})

test('display elapsed minutes, hours and days only for known times', () => {
  assert.deepEqual([0, 60000, 3600000, day, NaN].map(age => elapsed(now, now - age)), ['now', '1m', '1h', '1d', ''])
})

test('flat project cards keep folder metadata and workspace order without duplicating pinned work', () => {
  const files = [
    { id: 'draft', folderId: 'ideas' }, { id: 'budget', folderId: null },
    { id: 'launch', folderId: 'plans' }, { id: 'notes', folderId: 'ideas' },
    { id: 'web', folderId: 'research' },
  ]
  const groups = projectFiles(files, new Set(['launch']), new Map([['launch', {}], ['web', {}]]))
  assert.deepEqual(groups.pinned, [files[2]])
  assert.deepEqual(groups.working, [files[4]])
  assert.deepEqual(groups.remaining, [files[0], files[1], files[3]])
})

test('saved time uses the persisted timestamp, including seconds and unknown times', async () => {
  const { savedAge } = await import('../src/lib/components/projectFocus.ts')
  assert.deepEqual([0, 3000, 61000, day, -1000].map(ms => savedAge(now, new Date(now - ms).toISOString())),
    ['now', '3s', '1m', '1d', ''])
  assert.equal(savedAge(now, ''), '')
})

test('tab icons respect both bindings and discard unsafe or signed addresses', async () => {
  const { tabIcons } = await import('../src/lib/components/projectFocus.ts')
  const tab = { projectId: 'p', documentId: 'file', faviconUrl: 'https://example.org/icon.png' }
  const data = 'data:image/png;base64,AAAA'
  assert.deepEqual(tabIcons([
    { ...tab, projectId: 'other' }, { ...tab, documentId: 'other' },
    ...['file:///icon', 'javascript:void(0)', 'https://example.org/icon?private', 'data:image/svg+xml;base64,AAAA',
      'https://user@example.org/icon', data].map(faviconUrl => ({ ...tab, faviconUrl })), tab,
  ], 'p', 'file'), [data, tab.faviconUrl])
})

test('folder initials keep graphemes intact and colors follow the path across renames', async () => {
  const { projectBadge } = await import('../src/lib/components/projectFocus.ts')
  const badge = name => projectBadge('/notes', name)
  assert.equal(badge('Social studies').initials, 'SS')
  assert.equal(badge('ދިވެހި ލިޔުން').initials, 'ދިލި')
  assert.equal(badge('ދިވެހި + English').initials, 'ދިE')
  assert.equal(badge('🌴').initials, '🌴')
  assert.equal(badge('One').tone, badge('Renamed project').tone)
})

test('project activity distinguishes yesterday from missing and recent visits', async () => {
  const { projectAge } = await import('../src/lib/components/projectFocus.ts')
  const noon = +new Date(2026, 11, 16, 12)
  assert.deepEqual([undefined, 0, noon, noon - 26 * 60000, noon - day, noon - day * 3].map(last => projectAge(noon, last)),
    ['', '', 'Just now', '26m ago', 'Yesterday', '3d ago'])
})

test('project branches group each file once, preserving empty folders, disk-only directories and loose files', () => {
  const folders = [{ id: 'f', name: 'Research' }, { id: 'empty', name: 'Empty' }]
  const docs = [{ id: 'a', folderId: 'f' }, { id: 'b', folderId: null }, { id: 'c', folderId: 'missing' }]
  const plugin = { path: 'Research/sample.xyz', name: 'sample.xyz' }
  const source = { folder: 'Research', name: 'Paper.docx' }
  const external = { dir: 'Images', name: 'Map.png' }
  const tree = projectBranches(folders, docs, [plugin], [source], [external])
  assert.deepEqual(tree.root.documents, docs.slice(1))
  assert.deepEqual(tree.folders.map(row => row.name), ['Research', 'Empty', 'Images'])
  assert.deepEqual(tree.folders[0], {
    name: 'Research', folder: folders[0], documents: [docs[0]], plugins: [plugin], imports: [source], external: [],
  })
  assert.deepEqual(tree.folders[2].external, [external])
  assert.equal(tree.folders[2].folder, undefined)
})

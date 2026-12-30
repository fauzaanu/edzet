import assert from 'node:assert/strict'
import { test } from 'node:test'
import { elapsed, projectBranches, projectFiles, projects, loadFocus, saveFocus } from '../src/lib/components/projectFocus.ts'

const now = 1700000000000, day = 86400000
const cards = ['old', 'pin', 'new', 'current', 'unknown'].map(path => ({ path, active: path === 'current' }))
const focus = {
  old: { last: now - 7 * day, pinned: false, files: [] },
  pin: { last: now - 10 * day, pinned: true, files: ['deck'] },
  new: { last: now - day, pinned: false, files: [] },
}
test('current and pinned projects stay visible while stale folders settle without changing the folder list', () => {
  const { active, settled } = projects(cards, focus, now)
  assert.deepEqual(active.map(c => c.path), ['current', 'pin', 'new'])
  assert.deepEqual(settled.map(c => c.path), ['old', 'unknown'])
  assert.equal(cards[0].path, 'old')
  assert.deepEqual(projects(cards, { ...focus, new: { last: 0 } }, now).settled.map(c => c.path), ['old', 'new', 'unknown'])
})
test('switching projects moves the active project above pins without reordering the others', () => {
  const paths = ['docs', 'design', 'pin', 'research', 'mail']
  const visits = Object.fromEntries(paths.map((path, index) => [path, { pinned: path === 'pin', last: now - index * 1000, files: [] }]))
  for (const selected of ['design', 'mail', 'pin', 'research']) {
    visits[selected].last = now
    const items = paths.map(path => ({ path, active: path === selected }))
    const { active } = projects(items, visits, now)
    const others = ['pin', 'docs', 'design', 'research', 'mail'].filter(path => path !== selected)
    assert.deepEqual(active.map(item => item.path), [selected, ...others])
    assert.equal(active.find(item => item.active).path, selected)
  }
})
test('pins persist by project and corrupt state is ignored', () => {
  let data
  globalThis.localStorage = { getItem: () => data, setItem: (_, value) => { data = value } }
  try {
    saveFocus({ ...focus, broken: { files: 'text' } })
    assert.deepEqual(loadFocus(), focus)
    data = '{'
    assert.deepEqual(loadFocus(), {})
  } finally { delete globalThis.localStorage }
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

import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  FOLDER_VIEW_MODES_KEY,
  assetExtBadge,
  externalFolderEntries,
  filterAssets,
  formatAssetSize,
  getFolderViewMode,
  loadFolderViewModes,
  nextFolderViewMode,
  saveFolderViewModes,
  setFolderViewMode,
} from '../src/lib/components/folderViewMode.ts'

test('per-folder view modes persist cleanly and ignore corrupt storage', () => {
  const backing = new Map()
  const storage = {
    getItem: key => backing.get(key) ?? null,
    setItem: (key, value) => { backing.set(key, value) },
  }

  let modes = loadFolderViewModes(storage)
  assert.deepEqual(modes, {})
  assert.equal(getFolderViewMode(modes, '/vault/a'), 'edzet')

  modes = setFolderViewMode(modes, '/vault/a', 'assets')
  modes = setFolderViewMode(modes, '/vault/b', 'all')
  saveFolderViewModes(modes, storage)

  const reloaded = loadFolderViewModes(storage)
  assert.equal(getFolderViewMode(reloaded, '/vault/a'), 'assets')
  assert.equal(getFolderViewMode(reloaded, '/vault/b'), 'all')
  assert.equal(getFolderViewMode(reloaded, '/vault/c'), 'edzet')

  // Corrupt JSON and invalid mode values are safely discarded.
  backing.set(FOLDER_VIEW_MODES_KEY, '{"/vault/a":"assets","/vault/bad":"nope","":"all"}')
  assert.deepEqual(loadFolderViewModes(storage), { '/vault/a': 'assets' })

  backing.set(FOLDER_VIEW_MODES_KEY, '{broken-json')
  assert.deepEqual(loadFolderViewModes(storage), {})
})

test('keyboard cycling wraps smoothly across Edzet -> Assets -> All', () => {
  assert.equal(nextFolderViewMode('edzet', 1), 'assets')
  assert.equal(nextFolderViewMode('assets', 1), 'all')
  assert.equal(nextFolderViewMode('all', 1), 'edzet')
  assert.equal(nextFolderViewMode('edzet', -1), 'all')
  assert.equal(nextFolderViewMode('all', -1), 'assets')
  assert.equal(nextFolderViewMode('assets', -1), 'edzet')
})

test('formatAssetSize formats bytes, KB, MB, and GB compactly', () => {
  assert.equal(formatAssetSize(0), '0 B')
  assert.equal(formatAssetSize(842), '842 B')
  assert.equal(formatAssetSize(1024), '1 KB')
  assert.equal(formatAssetSize(1536), '1.5 KB')
  assert.equal(formatAssetSize(2.4 * 1024 * 1024), '2.4 MB')
  assert.equal(formatAssetSize(128 * 1024 * 1024), '128 MB')
  assert.equal(formatAssetSize(1.25 * 1024 * 1024 * 1024), '1.3 GB')
  assert.equal(formatAssetSize(-5), '0 B')
})

test('assetExtBadge normalizes extensions and falls back cleanly', () => {
  assert.equal(assetExtBadge('.pdf'), 'PDF')
  assert.equal(assetExtBadge('.jpeg'), 'JPG')
  assert.equal(assetExtBadge('', 'archive.zip'), 'ZIP')
  assert.equal(assetExtBadge('', 'README'), 'FILE')
  assert.equal(assetExtBadge('.parquet'), 'PARQU')
})

test('filterAssets matches by name, path, or extension case-insensitively', () => {
  const assets = [
    { name: 'Q4-Report.pdf', path: '.edzet-assets/Q4-Report.pdf', ext: '.pdf' },
    { name: 'hero-banner.png', path: 'assets/hero-banner.png', ext: '.png' },
    { name: 'ދިވެހި-ޗާޓް.csv', path: '.edzet-assets/ދިވެހި-ޗާޓް.csv', ext: '.csv' },
  ]
  assert.equal(filterAssets(assets, '').length, 3)
  assert.deepEqual(filterAssets(assets, 'pdf').map(a => a.name), ['Q4-Report.pdf'])
  assert.deepEqual(filterAssets(assets, 'HERO').map(a => a.name), ['hero-banner.png'])
  assert.deepEqual(filterAssets(assets, 'ޗާޓް').map(a => a.name), ['ދިވެހި-ޗާޓް.csv'])
})

test('externalFolderEntries excludes openable files and known plugin/import paths without duplicates', () => {
  const entries = [
    { path: 'Notes.edzet', name: 'Notes.edzet', dir: '', openable: true },
    { path: 'README.md', name: 'README.md', dir: '', openable: true },
    { path: 'budget.xlsx', name: 'budget.xlsx', dir: '', openable: false },
    { path: 'archive.zip', name: 'archive.zip', dir: '', openable: false },
    { path: 'scripts/analyze.py', name: 'analyze.py', dir: 'scripts', openable: false },
  ]
  const known = new Set(['budget.xlsx'])
  assert.deepEqual(
    externalFolderEntries(entries, known).map(e => e.path),
    ['archive.zip', 'scripts/analyze.py'],
  )
  assert.deepEqual(
    externalFolderEntries(entries, known, 'py').map(e => e.path),
    ['scripts/analyze.py'],
  )
})

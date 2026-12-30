import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, profiles, model
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)), configFile: false, logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, watch: null }, appType: 'custom',
  })
  profiles = await server.ssrLoadModule('/src/lib/editor/styleProfiles.ts')
  model = await server.ssrLoadModule('/src/lib/docmodel/index.ts')
})
after(async () => { await server?.close() })

test('profile chooser follows automatic language and respects explicit profiles', () => {
  assert.equal(profiles.documentProfile(null, 'auto', 'ދިވެހި').id, 'dhivehi')
  assert.equal(profiles.documentProfile(undefined, 'ltr', 'ދިވެހި').id, 'english')
  assert.equal(profiles.documentProfile('english', 'rtl', 'ދިވެހި').id, 'english')
})

test('saving a reusable profile preserves independent language styles and document overrides', () => {
  const original = model.builtinProfile('dhivehi')
  const defaults = { font: { english: 'Georgia' }, dhivehiSize: '16pt', dhivehiLineHeight: 2 }
  const styles = { Heading1: { font: { english: 'Helvetica' }, size: '22pt', spaceAfter: '9pt' }, Byline: { basedOn: 'Caption' } }
  const snapshot = profiles.captureProfile('sample', '  Primary  ', original, defaults, styles)
  assert.equal(snapshot.name, 'Primary')
  assert.equal(snapshot.defaults.enFont, 'Georgia')
  assert.equal(snapshot.defaults.dvFont, 'Faruma')
  assert.equal(snapshot.defaults.dvSize, '16pt')
  assert.equal(snapshot.defaults.dvLineHeight, 2)
  assert.deepEqual(snapshot.styles.Heading1, { dvFont: 'MV Waheed', enFont: 'Helvetica', size: '22pt', spaceAfter: '9pt' })
  assert.equal(snapshot.styles.Byline.basedOn, 'Caption')
  assert.deepEqual(model.parseLayout({ profile: snapshot }).warnings, [])
  assert.equal(original.defaults.enFont, 'Source Serif 4')
  assert.equal(profiles.documentProfile(snapshot, 'auto', 'English').id, 'sample')

  const updated = profiles.captureProfile('sample', 'Primary', { ...snapshot, styles: { Normal: { size: '13pt' } } }, { size: '15pt' }, {})
  const before = model.parseLayout({ profile: snapshot, defaults: { size: '15pt' } }).layout
  assert.equal(model.parseLayout({ profile: updated }).layout.defaults.size, before.defaults.size)
})

test('the local library reloads detached snapshots, tolerates malformed storage, and reports failed writes', () => {
  const storage = new Map()
  globalThis.localStorage = { getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value) }
  try {
    const snapshot = profiles.captureProfile('travel', 'Travel', model.builtinProfile('english'), {}, {})
    profiles.storeProfiles([snapshot])
    snapshot.name = 'Changed'
    assert.equal(profiles.readProfiles()[0].name, 'Travel')
    profiles.storeProfiles([{}, { name: 'Invalid', id: '??' }])
    assert.deepEqual(profiles.readProfiles(), [])
    globalThis.localStorage = { getItem() { return '{' }, setItem() { throw Error('disabled') } }
    assert.deepEqual(profiles.readProfiles(), [])
    assert.throws(() => profiles.storeProfiles([]), /disabled/)
  } finally { delete globalThis.localStorage }
})

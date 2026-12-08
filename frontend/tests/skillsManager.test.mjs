// Headless checks for the per-chat skills selection helpers. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
let server
let m

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-skillsManager', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  m = await server.ssrLoadModule('/src/lib/ai/skillsManager.ts')
})
after(async () => { await server?.close() })

const available = [{ name: 'a' }, { name: 'b' }, { name: 'c' }]

test('allSkills and noSkills', () => {
  assert.equal(m.allSkills(), null)
  assert.deepEqual(m.noSkills(), [])
})

test('loadedSkills', () => {
  assert.deepEqual(m.loadedSkills(available, null), ['a', 'b', 'c'])
  assert.deepEqual(m.loadedSkills(available, undefined), ['a', 'b', 'c'])
  assert.deepEqual(m.loadedSkills(available, []), [])
  assert.deepEqual(m.loadedSkills(available, ['c', 'a', 'gone']), ['a', 'c'])
})

test('toggleSkill', () => {
  assert.deepEqual(m.toggleSkill(null, 'b', available), ['a', 'c'])
  assert.deepEqual(m.toggleSkill(['a', 'c'], 'a', available), ['c'])
  assert.deepEqual(m.toggleSkill(['c'], 'c', available), [])
  assert.deepEqual(m.toggleSkill([], 'b', available), ['b'])
  assert.equal(m.toggleSkill(['a', 'b'], 'c', available), null)
  assert.deepEqual(m.toggleSkill(['a'], 'unknown', available), ['a'])
})

test('pruneSelection when a plugin is turned off', () => {
  const after = [{ name: 'a' }, { name: 'c' }]
  assert.deepEqual(m.pruneSelection(['a', 'b'], after), ['a'])
  assert.deepEqual(m.pruneSelection(['b'], after), [])
  assert.equal(m.pruneSelection(null, after), null)
  assert.deepEqual(m.pruneSelection([], after), [])
})

test('skillsRequestField', () => {
  assert.equal(m.skillsRequestField(null, available), null)
  assert.equal(m.skillsRequestField(undefined, available), null)
  assert.deepEqual(m.skillsRequestField([], available), [])
  assert.deepEqual(m.skillsRequestField(['b', 'gone'], available), ['b'])
})

test('default mode is manual with no skills', () => {
  assert.equal(m.DEFAULT_SKILL_MODE, 'manual')
  assert.deepEqual(m.defaultManualSkills(), [])
  assert.deepEqual(m.loadedSkills(available, m.defaultManualSkills()), [])
})

test('normalizeSkillMode', () => {
  assert.equal(m.normalizeSkillMode('auto'), 'auto')
  for (const v of ['manual', undefined, null, 'AUTO', 1, {}]) assert.equal(m.normalizeSkillMode(v), 'manual')
})

test('skillsRequest manual', () => {
  assert.deepEqual(m.skillsRequest('manual', undefined, available), { skillMode: 'manual', skillNames: [] })
  assert.deepEqual(m.skillsRequest('manual', [], available), { skillMode: 'manual', skillNames: [] })
  assert.deepEqual(m.skillsRequest('manual', ['b', 'gone'], available), { skillMode: 'manual', skillNames: ['b'] })
  assert.deepEqual(m.skillsRequest('manual', ['c', 'a', 'b'], available), { skillMode: 'manual', skillNames: ['a', 'b', 'c'] })
  assert.deepEqual(m.skillsRequest('manual', null, available), { skillMode: 'manual', skillNames: ['a', 'b', 'c'] })
  assert.deepEqual(m.skillsRequest('manual', null, []), { skillMode: 'manual', skillNames: [] })
})

test('skillsRequest auto', () => {
  for (const sel of [undefined, null, [], ['a']]) {
    assert.deepEqual(m.skillsRequest('auto', sel, available), { skillMode: 'auto', skillNames: null })
  }
})

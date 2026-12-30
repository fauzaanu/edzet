import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { resolve } from 'node:path'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, writer, studio, manager, marketplace
before(async () => {
  server = await createServer({
    cacheDir: resolve('node_modules/.vite-skill-writer'), configFile: false, logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  marketplace = await server.ssrLoadModule('/src/lib/ai/skillMarketplace.ts')
  writer = await server.ssrLoadModule('/src/lib/ai/skillWriter.ts')
  manager = await server.ssrLoadModule('/src/lib/ai/skillsManager.ts')
  studio = await server.ssrLoadModule('/src/lib/studioView.ts')
})
after(async () => server?.close())

test('search and filter installed skills by source, owner, default and status', () => {
  const items = [
    { name: 'writer', owner: 'Studio', source: 'plugin', description: 'Write', enabled: false },
    { name: 'writer-copy', source: 'user', defaultFor: ['essay'], description: 'ދިވެހި', enabled: true },
  ]
  assert.deepEqual(writer.filterSkills(items, 'studio', 'plugin', 'disabled'), [items[0]])
  assert.deepEqual(writer.filterSkills(items, 'ESSAY', '', 'enabled'), [items[1]])
  assert.deepEqual(writer.filterSkills(items, 'ދިވެހި', 'plugin', ''), [])
  assert.equal(writer.forkName('writer', items), 'writer-copy-2')
  assert.equal(writer.slug('  Another skill!  '), 'another-skill')
  assert.ok(manager.validSkillName.test(writer.forkName('a'.repeat(64), items)))
})

test('switching between raw and structured keeps unknown YAML, comments, tools and instructions', () => {
  const raw = '---\nname: guide\ndescription: >-\n  Short\n  summary\nallowed-tools: [Read, Bash(git status)]\nextra: 123 # custom\nmetadata:\n  owner: team\n---\n\n# Instructions'
  const draft = writer.readDraft(raw)
  assert.equal(draft.description, 'Short summary')
  draft.body += '\nދިވެހި'
  draft.defaultFor = ['article', 'note']
  draft.license = 'MIT'
  const next = writer.writeDraft(draft, raw)
  assert.match(next, /extra: 123 # custom/)
  assert.match(next, /owner: team/)
  assert.match(next, /edzet-default-for: article, note/)
  assert.match(next, /Bash\(git status\)/)
  const fromRaw = writer.readDraft(next.replace('MIT', 'Apache-2.0'))
  assert.deepEqual(fromRaw, { ...draft, license: 'Apache-2.0' })
  assert.throws(() => writer.readDraft('---\nname: [\n---'))
  assert.throws(() => writer.readDraft('---\nname: missing-end'))
  const fresh = { ...writer.readDraft(''), name: 'guide', description: 'Example: test', defaultFor: ['canvas'] }
  assert.deepEqual(writer.readDraft(writer.writeDraft(fresh, '')), fresh)
})

test('Chat opens Discover and document saves target the named writer', async () => {
  const targets = []
  const disconnect = studio.connectSkills(async name => targets.push(name))
  await studio.openSkills()
  await studio.openSkills('new-skill')
  assert.deepEqual(targets, [undefined, 'new-skill'])
  disconnect()
  await assert.rejects(studio.openSkills())
})

test('Discover combines category and text filters and keeps semantic directory matches', () => {
  const writing = { name: 'language-fundamentals', title: 'Grammar', category: 'Writing & Language', kind: 'curated' }
  const research = { name: 'academic-literature-review', category: 'Docs & Reports', kind: 'curated' }
  const work = [writing, research]
  assert.deepEqual(marketplace.filterCatalog(work, '  grammar ', 'Writing & Language'), [writing])
  assert.deepEqual(marketplace.filterCatalog(work, 'academic', 'Writing & Language'), [])
  assert.deepEqual(marketplace.filterCatalog(work, '', 'All'), work)
  const hits = [{ name: 'prose', kind: 'directory' }]
  assert.deepEqual(marketplace.filterCatalog(hits, 'writing', 'All'), hits)
  assert.equal(marketplace.formatInstalls(12432), '12.4k installs')
  assert.equal(marketplace.formatInstalls(1), '1 install')
  assert.equal(marketplace.formatInstalls(), '0 installs')
})

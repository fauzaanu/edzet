import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

let server, mod

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  mod = await server.ssrLoadModule('/src/lib/ai/scheduledFollowup.ts')
})

after(() => server?.close())

test('formatFollowupSummary prefers explicit schedule title when distinct from thread title', () => {
  assert.equal(
    mod.formatFollowupSummary(
      { title: '  Check   PDF export  ', task: 'Very long verbose task body that should stay in tooltip' },
      'Quarterly report',
    ),
    'Check PDF export',
  )
})

test('formatFollowupSummary falls back to normalized task when title matches thread title or is absent', () => {
  assert.equal(
    mod.formatFollowupSummary(
      { title: 'Quarterly report', task: 'Review the updated numbers\n\nand finalize the summary.' },
      '  Quarterly   report ',
    ),
    'Review the updated numbers and finalize the summary.',
  )
  assert.equal(
    mod.formatFollowupSummary(
      { title: '', task: '  Check   the\tbuild output\nnext. ' },
      'Quarterly report',
    ),
    'Check the build output next.',
  )
})

test('formatFollowupSummary strips noisy UUID parentheticals while keeping meaningful notes', () => {
  const verbose = 'Check sub-agent (a418b128-77fb-4ef8-9b18-88aaa2d50085) and document (id=550e8400-e29b-41d4-a716-446655440000) [taskId: 123e4567-e89b-12d3-a456-426614174000], then polish draft (v2).'
  assert.equal(
    mod.formatFollowupSummary({ title: 'Chat', task: verbose }, 'Chat'),
    'Check sub-agent and document, then polish draft (v2).',
  )
  // Fallback if stripping leaves nothing.
  assert.equal(
    mod.formatFollowupSummary({ task: '(a418b128-77fb-4ef8-9b18-88aaa2d50085)' }, ''),
    '(a418b128-77fb-4ef8-9b18-88aaa2d50085)',
  )
})

test('formatFollowupSummary preserves RTL Dhivehi text', () => {
  const dhivehi = 'ލިޔުން ރަނގަޅަށް\nޗެކްކޮށް   ނިންމާލާ'
  assert.equal(
    mod.formatFollowupSummary({ task: dhivehi }, 'ދިވެހި ލިޔުން'),
    'ލިޔުން ރަނގަޅަށް ޗެކްކޮށް ނިންމާލާ',
  )
})

test('formatFollowupTime omits seconds and formatFollowupTimeTitle includes idle run note', () => {
  const iso = '2026-12-30T08:34:59Z'
  const shortTime = mod.formatFollowupTime(iso, 'en-GB')
  assert.ok(shortTime.length > 0)
  assert.doesNotMatch(shortTime, /:59\b/)

  const tooltip = mod.formatFollowupTimeTitle(iso, 'en-GB')
  assert.ok(tooltip.includes(mod.SCHEDULE_RUN_NOTE))
  assert.ok(tooltip.includes('59'))

  assert.equal(mod.formatFollowupTime('not-a-date', 'en-GB'), 'not-a-date')
  assert.equal(
    mod.formatFollowupTimeTitle('not-a-date', 'en-GB'),
    `not-a-date — ${mod.SCHEDULE_RUN_NOTE}`,
  )
})

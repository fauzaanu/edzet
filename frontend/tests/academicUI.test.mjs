// Unit and integration tests for Edzet Wave D2-B Academic UI:
// CitationSuggester helpers, ReferenceModal author parsing, layout citations rail,
// PageStyles grouped presets, and docs/UI.md invariants.
// Run with: node --test frontend/tests/academicUI.test.mjs
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

const memStore = new Map()
globalThis.localStorage ??= {
  getItem: key => memStore.get(key) ?? null,
  setItem: (key, value) => memStore.set(key, String(value)),
  removeItem: key => memStore.delete(key),
}

let server
let suggesterMod
let modalMod
let layoutMod
let apiMod

const sampleRefs = [
  {
    id: 'smith2024coral',
    type: 'article-journal',
    title: 'Coral Reef Resilience in Warming Oceans',
    author: [{ family: 'Smith', given: 'Jane' }, { family: 'Jones', given: 'Bob' }],
    issued: { 'date-parts': [[2024]] },
    'container-title': 'Marine Ecology Progress',
    DOI: '10.1000/coral.2024.01',
  },
  {
    id: 'hassan2023atolls',
    type: 'book',
    title: 'ދިވެހިރާއްޖޭގެ ފަރުތަކުގެ ތިމާވެށި',
    author: [{ literal: 'ޙަސަން ޢަލީ' }],
    issued: { 'date-parts': [[2023]] },
    publisher: 'މާލެ ޕްރެސް',
    language: 'dv',
  },
  {
    id: 'who2022report',
    type: 'report',
    title: 'Global Coastal Climate Assessment',
    author: [{ literal: 'World Ocean Panel' }],
    issued: { 'date-parts': [[2022]] },
  },
]

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-academic-ui', import.meta.url)),
    root,
    configFile: false,
    logLevel: 'silent',
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [svelte()],
  })
  suggesterMod = await server.ssrLoadModule('/src/lib/editor/CitationSuggester.svelte')
  modalMod = await server.ssrLoadModule('/src/lib/modals/ReferenceModal.svelte')
  layoutMod = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts')
  apiMod = await server.ssrLoadModule('/src/lib/api/citations.ts')
})

after(async () => {
  await server?.close()
})

test('detectCitationTrigger handles [@, [+@, [-@, multi-cite, and ignores footnotes/escaped brackets', () => {
  const { detectCitationTrigger, applyCitationCompletion } = suggesterMod

  const t1 = detectCitationTrigger('See [@smi', 9)
  assert.deepEqual(t1, { from: 4, prefix: '[', closeBracket: true, query: 'smi' })
  assert.deepEqual(applyCitationCompletion('See [@smi', t1, 9, 'smith2024coral'), {
    start: 4,
    end: 9,
    insertion: '[@smith2024coral]',
  })

  // Consumes already-typed closing bracket so it never produces ]]
  assert.deepEqual(applyCitationCompletion('See [@smi]', t1, 9, 'smith2024coral'), {
    start: 4,
    end: 10,
    insertion: '[@smith2024coral]',
  })

  const tNarrative = detectCitationTrigger('As shown by [+@has', 18)
  assert.deepEqual(tNarrative, { from: 12, prefix: '[+', closeBracket: true, query: 'has' })

  const tSuppress = detectCitationTrigger('Smith argued [-@smi', 19)
  assert.deepEqual(tSuppress, { from: 13, prefix: '[-', closeBracket: true, query: 'smi' })

  const tMulti = detectCitationTrigger('Data [@smith2024coral; @who', 27)
  assert.deepEqual(tMulti, { from: 23, prefix: '', closeBracket: false, query: 'who' })
  assert.deepEqual(applyCitationCompletion('Data [@smith2024coral; @who', tMulti, 27, 'who2022report'), {
    start: 23,
    end: 27,
    insertion: '@who2022report',
  })

  assert.equal(detectCitationTrigger('Footnote [^1', 12), null)
  assert.equal(detectCitationTrigger('Escaped \\[@smi', 14), null)
  assert.equal(detectCitationTrigger('Closed [@smith2024coral] text', 29), null)
})

test('filterCitationReferences matches citekey, author, title, year, and Thaana script', () => {
  const { filterCitationReferences, formatReferenceShortMeta } = suggesterMod

  assert.equal(filterCitationReferences(sampleRefs, '').length, 3)
  assert.deepEqual(
    filterCitationReferences(sampleRefs, 'smith 2024').map(r => r.id),
    ['smith2024coral'],
  )
  assert.deepEqual(
    filterCitationReferences(sampleRefs, 'ފަރުތަކުގެ').map(r => r.id),
    ['hassan2023atolls'],
  )
  assert.deepEqual(
    filterCitationReferences(sampleRefs, 'coastal').map(r => r.id),
    ['who2022report'],
  )
  assert.equal(formatReferenceShortMeta(sampleRefs[0]), 'Smith & Jones, 2024')
  assert.equal(formatReferenceShortMeta(sampleRefs[1]), 'ޙަސަން ޢަލީ, 2023')
})

test('ReferenceModal author parser & formatter round-trip Latin and Thaana authors', () => {
  const { parseAuthorsInput, formatAuthorsInput } = modalMod
  const parsed = parseAuthorsInput('Smith, Jane Anne\nJane Doe\nޙަސަން ޢަލީ')
  assert.deepEqual(parsed, [
    { family: 'Smith', given: 'Jane Anne' },
    { given: 'Jane', family: 'Doe' },
    { literal: 'ޙަސަން ޢަލީ' },
  ])
  assert.equal(formatAuthorsInput(parsed), 'Smith, Jane Anne\nDoe, Jane\nޙަސަން ޢަލީ')
})

test('layout store gates citations right-rail icon behind open document state', () => {
  const { layout } = layoutMod
  layout.setCitationsRail(false)
  layout.close('citations')
  assert.equal(layout.railPanels.some(p => p.id === 'citations'), false)

  layout.setCitationsRail(true)
  assert.equal(layout.railPanels.some(p => p.id === 'citations'), true)

  layout.selectRight('citations')
  assert.equal(layout.rightActive, 'citations')
  assert.equal(layout.visible('citations'), true)

  // Closing document disables citations rail and falls back to Chat cleanly.
  layout.setCitationsRail(false)
  assert.equal(layout.rightActive, 'chat')
  layout.close('citations')
})

test('Academic UI components uphold docs/UI.md invariants and PageStyles grouping', () => {
  const citationsPanel = read('../src/lib/components/CitationsPanel.svelte')
  const referenceModal = read('../src/lib/modals/ReferenceModal.svelte')
  const pageStyles = read('../src/lib/modals/PageStyles.svelte')
  const editor = read('../src/lib/editor/ThaanaEditor.svelte')
  const app = read('../src/App.svelte')

  // Honest overlap scope disclaimer is defined and rendered
  assert.match(apiMod.OVERLAP_SCOPE_DISCLAIMER, /not an external plagiarism database/i)
  assert.match(citationsPanel, /OVERLAP_SCOPE_DISCLAIMER/)
  assert.match(citationsPanel, /Uncited Verbatim/)
  assert.match(citationsPanel, /Unquoted Copy/)
  assert.match(citationsPanel, /Verified Quote/)

  // Zero colored status dots in Academic UI styles
  assert.doesNotMatch(citationsPanel, /border-radius:\s*50%/)
  assert.doesNotMatch(referenceModal, /border-radius:\s*50%/)

  // PageStyles groups presets into General and Academic with all 6 academic presets
  assert.match(pageStyles, /GENERAL_PRESETS/)
  assert.match(pageStyles, /ACADEMIC_PRESETS/)
  for (const label of ['APA 7th', 'MLA 9th', 'Chicago 17th', 'IEEE', 'Thesis', 'Dhivehi Academic']) {
    assert.ok(pageStyles.includes(label), `PageStyles missing academic preset label: ${label}`)
  }

  // ThaanaEditor wires CitationSuggester on [@
  assert.match(editor, /import CitationSuggester/)
  assert.match(editor, /refreshCiteSuggest/)
  assert.match(editor, /<CitationSuggester/)

  // App.svelte wires BookMarked icon & CitationsPanel right-rail dock
  assert.match(app, /BookMarked/)
  assert.match(app, /CitationsPanel\.svelte/)
  assert.match(app, /setCitationsRail/)
})

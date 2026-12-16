// Headless unit tests for Edzet Browser's pure TypeScript Trail & Annotations
// module (`frontend/src/lib/browser/trail.ts`), verifying byte-for-byte parity
// with `internal/browser/trail/trail.go`.
// Run with: npm test --prefix frontend
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  DEFAULT_APPEARANCE,
  DEFAULT_COLOR,
  DEFAULT_VIEWPORT,
  DEFAULT_ZOOM,
  VALID_ANNOTATION_COLORS,
  activateTrailNode,
  activeTrailNode,
  addAnnotation,
  addRootNode,
  annotationsForNode,
  appendBranchNode,
  buildTrailTree,
  convertAnnotationToPageNote,
  createEmptyBrowserDocument,
  deleteAnnotation,
  displayDomain,
  extractSingleNodeDocument,
  findTrailNode,
  flattenTrailTree,
  formatTrailTitleAndSite,
  trailPageRows,
  healAnnotationSelector,
  joinStoredBrowserDocument,
  navigateFromNode,
  parseBrowserDocument,
  parseBrowserMarkdown,
  removeTrailNode,
  serializeBrowserDocument,
  serializeBrowserMarkdown,
  setAnnotationStatuses,
  splitStoredBrowserDocument,
  updateAnnotation,
  updateTrailNodeMeta,
} from '../src/lib/browser/trail.ts'

const issue127Sample = `## Trail

- [n1] [Wikipedia: Energy Storage](https://en.wikipedia.org/wiki/Energy_storage)
  - [n2] [Page 1: Grid-Scale Batteries](https://en.wikipedia.org/wiki/Battery_storage_power_station)
    - [n3] [Page 1B: LFP Chemistry](https://en.wikipedia.org/wiki/Lithium_iron_phosphate_battery)
  - [n4] [Page 2: Pumped Hydro](https://en.wikipedia.org/wiki/Pumped-storage_hydroelectricity) *(active)*

## Annotations

### [n2] Page 1: Grid-Scale Batteries
> "Grid-scale battery installations doubled globally in 2025."
<!-- edzet-anchor: {"id":"c1","node":"n2","selector":"main p:nth-of-type(4)","exact":"Grid-scale battery installations doubled globally in 2025.","prefix":"According to IEA, ","suffix":" across utility grids","color":"amber"} -->
Use this stat in the intro paragraph of our report.
`

test('parse and serialize lossless Issue #127 Markdown format byte-for-byte', () => {
  const doc = parseBrowserMarkdown(issue127Sample)
  assert.equal(doc.meta.activeNode, 'n4')
  assert.equal(doc.meta.zoom, DEFAULT_ZOOM)
  assert.equal(doc.meta.appearance, DEFAULT_APPEARANCE)
  assert.equal(doc.meta.viewport, DEFAULT_VIEWPORT)
  assert.equal(doc.nodes.length, 4)

  const wantParents = { n1: '', n2: 'n1', n3: 'n2', n4: 'n1' }
  for (const node of doc.nodes) {
    assert.equal(node.parentId, wantParents[node.id])
    assert.equal(node.active, node.id === 'n4')
  }

  assert.equal(doc.annotations.length, 1)
  assert.deepEqual(doc.annotations[0], {
    id: 'c1',
    node: 'n2',
    selector: 'main p:nth-of-type(4)',
    exact: 'Grid-scale battery installations doubled globally in 2025.',
    prefix: 'According to IEA, ',
    suffix: ' across utility grids',
    color: 'amber',
    quote: 'Grid-scale battery installations doubled globally in 2025.',
    body: 'Use this stat in the intro paragraph of our report.',
  })

  assert.equal(serializeBrowserMarkdown(doc), issue127Sample)
})

test('stored header round-trip matches Go SerializeStored byte-for-byte', () => {
  const doc = parseBrowserMarkdown(issue127Sample)
  doc.meta.zoom = 1.25
  doc.meta.appearance = 'dark'
  doc.meta.viewport = 'desktop'

  const stored = serializeBrowserDocument(doc)
  const expectedHeader = '<!-- edzet:browser {"active_node":"n4","zoom":1.25,"appearance":"dark","viewport":"desktop"} -->\n\n'
  assert.equal(stored, expectedHeader + issue127Sample)

  const split = splitStoredBrowserDocument(stored)
  assert.equal(split.hasHeader, true)
  assert.deepEqual(split.meta, {
    activeNode: 'n4',
    zoom: 1.25,
    appearance: 'dark',
    viewport: 'desktop',
  })
  assert.equal(split.markdown, issue127Sample)

  const reparsed = parseBrowserDocument(stored)
  assert.deepEqual(reparsed, doc)

  // Empty activeNode is omitted from JSON header just like Go omitempty.
  const emptyStored = serializeBrowserDocument(createEmptyBrowserDocument())
  assert.equal(
    emptyStored,
    '<!-- edzet:browser {"zoom":1,"appearance":"system","viewport":"responsive"} -->\n\n## Trail\n',
  )
  assert.equal(
    joinStoredBrowserDocument({ activeNode: '', zoom: 0, appearance: 'system', viewport: '' }, ''),
    '<!-- edzet:browser {"zoom":1,"appearance":"system","viewport":"responsive"} -->\n',
  )
})

test('special characters in titles, URLs, HTML-like selectors, and multiline annotations round-trip', () => {
  let doc = createEmptyBrowserDocument()
  const r1 = addRootNode(doc, 'https://en.wikipedia.org/wiki/Mercury_(planet)', 'Mercury [Planet] \\ Overview')
  doc = r1.doc

  const a1 = addAnnotation(doc, {
    node: r1.node.id,
    elementLabel: 'Infobox Table [2025]',
    selector: 'main > table.infobox & tr',
    rect: { x: 0.25, y: 0.5 },
    color: 'blue',
    body: 'First paragraph.\n\n> Quoted inside body note.\n\nSecond paragraph.',
  })
  doc = a1.doc

  const a2 = addAnnotation(doc, {
    node: r1.node.id,
    pageLevel: true,
    color: 'violet',
    body: 'General page observation.',
  })
  doc = a2.doc

  const a3 = addAnnotation(doc, {
    node: r1.node.id,
    exact: 'Line one\nLine two',
    quote: 'Line one\nLine two',
    color: 'rose',
    unanchored: true,
    body: 'Needs re-anchoring.',
  })
  doc = a3.doc

  const md = serializeBrowserMarkdown(doc)
  assert.ok(md.includes('[Mercury \\[Planet\\] \\\\ Overview](<https://en.wikipedia.org/wiki/Mercury_(planet)>)'))
  assert.ok(md.includes('> [Element: Infobox Table [2025]]'))
  assert.ok(md.includes('> [Page note]'))
  // Go json.Marshal compatibility: <, >, & escaped inside anchor comment.
  assert.ok(md.includes('"selector":"main \\u003e table.infobox \\u0026 tr"'))

  const reparsed = parseBrowserMarkdown(md)
  assert.deepEqual(reparsed, doc)

  // Stored round-trip with CRLF line endings also parses cleanly.
  const storedCrlf = serializeBrowserDocument(doc).replace(/\n/g, '\r\n')
  assert.deepEqual(parseBrowserDocument(storedCrlf), doc)
})

test('empty and malformed inputs parse safely without throwing', () => {
  const empty = parseBrowserDocument('')
  assert.deepEqual(empty, {
    meta: { activeNode: '', zoom: 1, appearance: 'system', viewport: 'responsive' },
    nodes: [],
    annotations: [],
  })
  assert.equal(serializeBrowserMarkdown(empty), '## Trail\n')

  const garbage = parseBrowserDocument('<!-- edzet:browser {bad json} -->\n\n## Trail\n- [n1] broken-link\n## Annotations\n<!-- edzet-anchor: {bad} -->\n')
  assert.deepEqual(garbage.nodes, [])
  assert.deepEqual(garbage.annotations, [])
})

test('buildTrailTree and flattenTrailTree compute depths and annotation/unanchored counts', () => {
  let doc = parseBrowserMarkdown(issue127Sample)
  doc = addAnnotation(doc, { node: 'n2', exact: 'Drifted', unanchored: true, body: 'Lost' }).doc
  doc = addAnnotation(doc, { node: 'n4', pageLevel: true, color: 'green', body: 'Page note' }).doc
  doc = addRootNode(doc, 'https://edzet.com/docs', 'Edzet Docs').doc

  const tree = buildTrailTree(doc)
  assert.equal(tree.length, 2, 'two root branches')
  assert.equal(tree[0].node.id, 'n1')
  assert.equal(tree[0].depth, 0)
  assert.equal(tree[0].annotationCount, 0)
  assert.equal(tree[0].children.length, 2)

  const n2 = tree[0].children[0]
  assert.equal(n2.node.id, 'n2')
  assert.equal(n2.depth, 1)
  assert.equal(n2.annotationCount, 2)
  assert.equal(n2.unanchoredCount, 1)
  assert.equal(n2.children[0].node.id, 'n3')
  assert.equal(n2.children[0].depth, 2)

  const n4 = tree[0].children[1]
  assert.equal(n4.node.id, 'n4')
  assert.equal(n4.depth, 1)
  assert.equal(n4.annotationCount, 1)
  assert.equal(n4.unanchoredCount, 0)

  assert.equal(tree[1].node.id, 'n5')
  assert.equal(tree[1].depth, 0)

  const flat = flattenTrailTree(tree)
  assert.deepEqual(
    flat.map(item => [item.node.id, item.depth, item.annotationCount, item.unanchoredCount]),
    [
      ['n1', 0, 0, 0],
      ['n2', 1, 2, 1],
      ['n3', 2, 0, 0],
      ['n4', 1, 1, 0],
      ['n5', 0, 0, 0],
    ],
  )

  const collapsedN2 = flattenTrailTree(tree, new Set(['n2']))
  assert.deepEqual(
    collapsedN2.map(item => item.node.id),
    ['n1', 'n2', 'n4', 'n5'],
  )

  const collapsedN1 = flattenTrailTree(tree, new Set(['n1']))
  assert.deepEqual(
    collapsedN1.map(item => item.node.id),
    ['n1', 'n5'],
  )
})

test('trail operations are immutable and handle branching, dedup, meta updates, removal, and extraction', () => {
  const initial = createEmptyBrowserDocument()
  const { doc: d1, node: n1 } = addRootNode(initial, 'https://example.com/start', 'Start')
  assert.equal(initial.nodes.length, 0, 'original document is not mutated')
  assert.equal(n1.id, 'n1')
  assert.equal(d1.meta.activeNode, 'n1')

  const { doc: d2, node: n2 } = navigateFromNode(d1, n1.id, 'https://example.com/a', 'Page A')
  const { doc: d3, node: n3 } = navigateFromNode(d2, n2.id, 'https://example.com/a/deep', 'Page A Deep')

  // Reloading same URL on current node deduplicates in place and updates title.
  const { doc: dReload, node: reloaded } = navigateFromNode(d3, n3.id, 'https://example.com/a/deep', 'Page A Deep v2')
  assert.equal(reloaded.id, n3.id)
  assert.equal(reloaded.title, 'Page A Deep v2')
  assert.equal(dReload.nodes.length, 3)

  // Branch from earlier node n1 without erasing n2/n3.
  const { doc: d4, node: n4 } = navigateFromNode(dReload, n1.id, 'https://example.com/b', 'Page B')
  assert.equal(n4.id, 'n4')
  assert.equal(n4.parentId, n1.id)
  assert.equal(d4.nodes.length, 4)
  assert.deepEqual(d4.nodes.map(n => n.id), ['n1', 'n2', 'n3', 'n4'])

  // Navigating from n1 to existing direct child n2's URL activates n2 without duplicating.
  const { doc: dRevisit, node: revisited } = navigateFromNode(d4, n1.id, 'https://example.com/a', '')
  assert.equal(revisited.id, n2.id)
  assert.equal(dRevisit.meta.activeNode, n2.id)
  assert.equal(dRevisit.nodes.length, 4)

  // Empty parentId adds a new root branch.
  const { doc: d5, node: n5 } = navigateFromNode(dRevisit, '', 'https://other.org/', 'Other Root')
  assert.equal(n5.id, 'n5')
  assert.equal(n5.parentId, '')
  assert.equal(d5.meta.activeNode, 'n5')

  assert.throws(() => navigateFromNode(d5, n1.id, '   ', ''), /url is required/)
  assert.throws(() => navigateFromNode(d5, 'n999', 'https://example.com', ''), /not found/)

  // updateTrailNodeMeta & activateTrailNode
  let doc = updateTrailNodeMeta(d5, n2.id, { url: 'https://example.com/a-canonical', title: 'Page A Canonical' })
  assert.equal(findTrailNode(doc, n2.id)?.url, 'https://example.com/a-canonical')
  assert.equal(findTrailNode(doc, n2.id)?.title, 'Page A Canonical')

  doc = addAnnotation(doc, { node: n2.id, exact: 'Quote A', body: 'Note A' }).doc
  const c2 = addAnnotation(doc, { node: n3.id, exact: 'Quote Deep', body: 'Note Deep' })
  doc = c2.doc
  assert.equal(annotationsForNode(doc, n2.id).length, 1)

  // extractSingleNodeDocument remaps to n1 and copies meta + only that node's annotations.
  doc = { ...doc, meta: { ...doc.meta, zoom: 1.5, appearance: 'dark', viewport: 'tablet' } }
  const extracted = extractSingleNodeDocument(doc, n2.id)
  assert.deepEqual(extracted.meta, { activeNode: 'n1', zoom: 1.5, appearance: 'dark', viewport: 'tablet' })
  assert.deepEqual(extracted.nodes, [
    { id: 'n1', parentId: '', title: 'Page A Canonical', url: 'https://example.com/a-canonical', active: true },
  ])
  assert.equal(extracted.annotations.length, 1)
  assert.equal(extracted.annotations[0].node, 'n1')
  assert.equal(extracted.annotations[0].body, 'Note A')
  assert.throws(() => extractSingleNodeDocument(doc, 'missing'), /not found/)

  // removeTrailNode re-parents direct children and selects first re-parented child when active.
  doc = activateTrailNode(doc, n2.id)
  assert.equal(activeTrailNode(doc)?.id, n2.id)
  const afterRemove = removeTrailNode(doc, n2.id)
  assert.equal(findTrailNode(afterRemove, n2.id), null)
  assert.equal(findTrailNode(afterRemove, n3.id)?.parentId, n1.id)
  assert.equal(afterRemove.meta.activeNode, n3.id)
  assert.equal(activeTrailNode(afterRemove)?.id, n3.id)
  assert.equal(annotationsForNode(afterRemove, n2.id).length, 0)
  assert.deepEqual(annotationsForNode(afterRemove, n3.id).map(a => a.id), [c2.annotation.id])
})

test('appendBranchNode records background nodes without stealing activeNode', () => {
  // 1. Background append on an empty document creates a root node without setting activeNode.
  const empty = createEmptyBrowserDocument()
  const bgEmpty = appendBranchNode(empty, '', 'https://example.com', 'Example', { activate: false })
  assert.equal(empty.nodes.length, 0, 'original document not mutated')
  assert.equal(bgEmpty.node.id, 'n1')
  assert.equal(bgEmpty.node.parentId, '')
  assert.equal(bgEmpty.node.active, false)
  assert.equal(bgEmpty.doc.meta.activeNode, '')

  // 2. Foreground append activates the new node.
  const fg = appendBranchNode(bgEmpty.doc, '', 'https://edzet.com', 'Edzet', { activate: true })
  assert.equal(fg.node.id, 'n2')
  assert.equal(fg.node.active, true)
  assert.equal(fg.doc.meta.activeNode, 'n2')

  // 3. Background branch under n1 inserts under n1 and preserves n2 as activeNode.
  const bgChild = appendBranchNode(fg.doc, 'n1', 'https://example.org', 'Example Org', {
    activate: false,
    faviconUrl: 'https://example.org/favicon.ico',
  })
  assert.equal(bgChild.node.id, 'n3')
  assert.equal(bgChild.node.parentId, 'n1')
  assert.equal(bgChild.node.active, false)
  assert.equal(bgChild.node.faviconUrl, 'https://example.org/favicon.ico')
  assert.equal(bgChild.doc.meta.activeNode, 'n2')
  assert.equal(activeTrailNode(bgChild.doc)?.id, 'n2')
  assert.equal(findTrailNode(bgChild.doc, 'n2')?.active, true)
  assert.equal(findTrailNode(bgChild.doc, 'n3')?.active, false)
})

test('annotation CRUD, selector healing, page-note conversion, and batch status updates', () => {
  assert.deepEqual([...VALID_ANNOTATION_COLORS], ['amber', 'blue', 'green', 'rose', 'violet'])
  let { doc, node } = addRootNode(createEmptyBrowserDocument(), 'https://edzet.com', 'Edzet')

  const added = addAnnotation(doc, {
    node: node.id,
    selector: 'article p:nth-of-type(2)',
    exact: 'Hello world',
    color: 'unknown-color',
    body: 'Initial',
  })
  doc = added.doc
  assert.equal(added.annotation.id, 'c1')
  assert.equal(added.annotation.color, DEFAULT_COLOR)
  assert.equal(added.annotation.quote, 'Hello world')

  assert.throws(() => addAnnotation(doc, { id: 'c1', node: node.id, body: 'dup' }), /already exists/)
  assert.throws(() => addAnnotation(doc, { node: 'n99', body: 'missing' }), /not found/)

  const added2 = addAnnotation(doc, {
    node: node.id,
    selector: 'header h1',
    exact: 'Second',
    color: 'green',
    body: 'Second note',
  })
  doc = added2.doc
  assert.equal(added2.annotation.id, 'c2')

  // updateAnnotation
  doc = updateAnnotation(doc, 'c1', { body: 'Updated body', color: 'blue', rect: { x: 0.1, y: 0.2 } })
  assert.equal(doc.annotations[0].body, 'Updated body')
  assert.equal(doc.annotations[0].color, 'blue')
  assert.deepEqual(doc.annotations[0].rect, { x: 0.1, y: 0.2 })

  // setAnnotationStatuses
  doc = setAnnotationStatuses(doc, { c1: 'unanchored', c2: 'page_level' })
  assert.equal(doc.annotations[0].unanchored, true)
  assert.equal(doc.annotations[0].pageLevel, undefined)
  assert.equal(doc.annotations[1].pageLevel, true)
  assert.equal(doc.annotations[1].unanchored, undefined)

  // healAnnotationSelector updates selector + optional rect and clears unanchored.
  doc = healAnnotationSelector(doc, 'c1', 'main p:nth-of-type(3)', { x: 0.4, y: 0.6 })
  assert.equal(doc.annotations[0].selector, 'main p:nth-of-type(3)')
  assert.deepEqual(doc.annotations[0].rect, { x: 0.4, y: 0.6 })
  assert.equal(doc.annotations[0].unanchored, undefined)

  // convertAnnotationToPageNote clears anchor locators and sets pageLevel.
  doc = convertAnnotationToPageNote(doc, 'c1')
  assert.equal(doc.annotations[0].pageLevel, true)
  assert.equal(doc.annotations[0].unanchored, undefined)
  assert.equal(doc.annotations[0].selector, undefined)
  assert.equal(doc.annotations[0].exact, undefined)
  assert.equal(doc.annotations[0].rect, undefined)
  assert.equal(doc.annotations[0].body, 'Updated body')

  // setAnnotationStatuses can restore anchored status cleanly.
  doc = setAnnotationStatuses(doc, { c2: 'anchored' })
  assert.equal(doc.annotations[1].pageLevel, undefined)
  assert.equal(doc.annotations[1].unanchored, undefined)

  // deleteAnnotation
  doc = deleteAnnotation(doc, 'c1')
  assert.deepEqual(doc.annotations.map(a => a.id), ['c2'])
})

test('displayDomain extracts clean hostnames for toolbar and trail dropdown rows', () => {
  assert.equal(displayDomain('https://www.edzet.com/docs/browser'), 'edzet.com')
  assert.equal(displayDomain('https://en.wikipedia.org/wiki/Energy_storage'), 'en.wikipedia.org')
  assert.equal(displayDomain('http://localhost:5173/app'), 'localhost')
  assert.equal(displayDomain('about:blank'), 'about:blank')
  assert.equal(displayDomain('file:///Users/research/notes.html'), 'notes.html')
  assert.equal(displayDomain('example.org/path'), 'example.org')
  assert.equal(displayDomain('   '), '')
})

test('formatTrailTitleAndSite splits clean titles and site names for single-line trail rows', () => {
  assert.deepEqual(
    formatTrailTitleAndSite('Meditations - Wikipedia', 'https://en.wikipedia.org/wiki/Meditations'),
    { title: 'Meditations', site: 'Wikipedia' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('The best e-readers for 2026 - The Verge', 'https://www.theverge.com/2026/e-readers'),
    { title: 'The best e-readers for 2026', site: 'The Verge' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('Dentists in Brooklyn - Google Search', 'https://www.google.com/search?q=dentists'),
    { title: 'Dentists in Brooklyn', site: 'Google Search' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('reMarkable Paper Pro Move | reMarkable', 'https://remarkable.com/move'),
    { title: 'reMarkable Paper Pro Move', site: 'reMarkable' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('Parking Permits — NYC DOT', 'https://www.nyc.gov/html/dot'),
    { title: 'Parking Permits', site: 'NYC DOT' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('Intro to Climbing – Movement Gowanus', 'https://movementgyms.com/gowanus'),
    { title: 'Intro to Climbing', site: 'Movement Gowanus' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('Paper Pro - Accessories | reMarkable', 'https://remarkable.com/accessories'),
    { title: 'Paper Pro - Accessories', site: 'reMarkable' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('Sub Article', 'https://www.edzet.com/docs/article'),
    { title: 'Sub Article', site: 'edzet.com' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('edzet.com', 'https://www.edzet.com'),
    { title: 'edzet.com', site: '' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('reMarkable - reMarkable', 'https://remarkable.com'),
    { title: 'reMarkable', site: '' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('', 'https://edzet.com/docs'),
    { title: 'edzet.com', site: '' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('', ''),
    { title: 'New Page', site: '' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('New Tab', 'about:blank'),
    { title: 'New Tab', site: '' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite('ދިވެހި ޞަފްޙާ - ވިކިޕީޑިއާ', 'https://dv.wikipedia.org/wiki/test'),
    { title: 'ދިވެހި ޞަފްޙާ', site: 'ވިކިޕީޑިއާ' },
  )
  assert.deepEqual(
    formatTrailTitleAndSite(
      'Article title - this trailing clause is way too long to ever be treated as a site name',
      'https://example.org/post',
    ),
    {
      title: 'Article title - this trailing clause is way too long to ever be treated as a site name',
      site: 'example.org',
    },
  )
})

test('sidebar groups visits by root, counts collapsed children and searches all branches', () => {
  const doc = createEmptyBrowserDocument()
  doc.nodes = Array.from({ length: 20 }, (_, i) => ({
    id: String(i), parentId: i ? String(i - 1) : '', title: 'Visit ' + i,
    url: 'https://edzet.com/visit/' + i, active: i === 19,
  }))
  doc.nodes.push({ id: 'other', parentId: '1', title: 'Other', url: 'https://edzet.com/archive', active: false })
  doc.nodes.push({ id: 'next', parentId: '', title: 'Next', url: 'https://edzet.com/', active: false })
  const tree = buildTrailTree(doc)
  const all = flattenTrailTree(tree)
  const visible = flattenTrailTree(tree, new Set(['1']))
  assert.deepEqual(trailPageRows(visible, '').map(r => [r.rootId, r.childCount]), [
    ['0', 1], ['0', 2], ['next', 0],
  ])
  const rows = trailPageRows(all, '')
  assert.equal(rows[0].site, 'edzet.com')
  assert.equal(rows[19].rootId, '0')
  assert.equal(rows[20].rootId, '0')
  assert.equal(rows[20].parentTitle, 'Visit 1')
  assert.equal(rows[21].rootId, 'next')
  const results = trailPageRows(all, ' VISIT 19 ')
  assert.equal(results.length, 1)
  assert.equal(results[0].rootId, '19')
  assert.equal(trailPageRows(all, 'Visit 1')[0].childCount, 0)
  assert.equal(results[0].site, 'edzet.com')
  assert.equal(trailPageRows(all, 'ARCHIVE')[0].title, 'Other')
  assert.deepEqual(trailPageRows(all, 'missing'), [])
})

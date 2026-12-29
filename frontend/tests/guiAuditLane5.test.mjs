// Regression tests for GitHub issue #167 — Implementation Lane 5
// (Domain 5 #1–#16, Domain 6 #4, and Domain 6 #6 SendToCanvasModal toast overlay).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = (rel) => readFileSync(new URL(rel, import.meta.url), 'utf8')

let server, deckMod, keysMod, renderMod, DeckEditor, canvasRendererMod

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-lane5', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  deckMod = await server.ssrLoadModule('/src/lib/presentations/deck.ts')
  keysMod = await server.ssrLoadModule('/src/lib/presentations/keys.ts')
  renderMod = await server.ssrLoadModule('/src/lib/presentations/render.ts')
  DeckEditor = (await server.ssrLoadModule('/src/lib/presentations/editor.svelte.ts')).DeckEditor
  canvasRendererMod = await server.ssrLoadModule('/src/lib/design/canvasRenderer.ts')
})

after(async () => {
  await server?.close()
})

// ---------------------------------------------------------------------------
// Domain 5 #1: Declarative v2 slide editing & pinned insertion
// ---------------------------------------------------------------------------

test('D5#1: DeckEditor resolves, edits, moves, deletes, and inserts elements on v2 slides', () => {
  const saved = []
  const editor = new DeckEditor((body) => saved.push(body))

  const d = {
    settings: { ...deckMod.defaultSettings(), design: 2 },
    slides: [
      {
        id: 's-cover',
        layout: 'cover',
        notes: '',
        slots: { title: 'Original Title', subtitle: 'Sub' },
        elements: [],
      },
      {
        id: 's-cards',
        layout: 'cards',
        notes: '',
        slots: {
          title: 'Key Pillars',
          cards: [
            { title: 'Speed', body: 'Fast startup' },
            { title: 'Offline', body: 'Works locally' },
          ],
        },
        elements: [],
      },
      {
        id: 's-timeline',
        layout: 'timeline',
        notes: '',
        slots: {
          title: 'Roadmap',
          steps: [
            { date: 'Q1', title: 'Alpha', detail: 'Core engine' },
            { date: 'Q2', title: 'Beta', detail: 'Polish' },
          ],
        },
        elements: [],
      },
    ],
  }
  editor.load('v2-deck', deckMod.serialize(d))

  // 1. Selecting a synthesized v2 slot populates editor.element
  editor.selected = 'title'
  assert.equal(editor.element?.text, 'Original Title')

  // 2. Pure text edit updates slide.slots directly (stays declarative v2)
  editor.updateElement('title', { text: 'Updated Title' }, 'text')
  assert.equal(editor.slide.slots.title, 'Updated Title')
  assert.equal(editor.resolve(editor.slide).find((e) => e.id === 'title')?.text, 'Updated Title')

  // 3. Geometry edit on a direct slot materializes it as pinned and removes slot key (no duplicates)
  editor.updateElement('title', { x: 120, y: 180, w: 700, h: 140 }, 'geometry')
  const resolvedCover = editor.resolve(editor.slide)
  const titleMatches = resolvedCover.filter((e) => e.id === 'title')
  assert.equal(titleMatches.length, 1)
  assert.equal(titleMatches[0].x, 120)
  assert.equal(titleMatches[0].y, 180)
  assert.equal(titleMatches[0].pinned, true)
  // Sibling slot still intact
  assert.equal(resolvedCover.find((e) => e.id === 'subtitle')?.text, 'Sub')

  // 4. Inserting a new element on a v2 slide auto-sets pinned: true so it renders visibly
  editor.addElement({ id: 'note-box', type: 'text', text: 'Callout', x: 40, y: 40, w: 200, h: 80 })
  const inserted = editor.resolve(editor.slide).find((e) => e.id === 'note-box')
  assert.ok(inserted, 'inserted element must be visible in resolved v2 slide')
  assert.equal(inserted.pinned, true)
  // Survives serialize -> parse round-trip
  const roundTripped = deckMod.parse(editor.source)
  assert.ok(roundTripped.slides[0].elements.some((e) => e.id === 'note-box' && e.pinned))

  // 5. Removing a synthesized direct slot removes it from the slide
  editor.removeElement('subtitle')
  assert.equal(editor.resolve(editor.slide).find((e) => e.id === 'subtitle'), undefined)

  // 6. Editing card text updates slots.cards directly; geometry/reorder materializes cleanly
  editor.go(1)
  editor.selected = 'card-1-title'
  assert.equal(editor.element?.text, 'Speed')
  editor.updateElement('card-1-title', { text: 'Blazing Speed' }, 'text')
  assert.equal(editor.slide.slots.cards[0].title, 'Blazing Speed')
  assert.equal(editor.resolve(editor.slide).find((e) => e.id === 'card-1-title')?.text, 'Blazing Speed')

  editor.updateElement('card-1-title', { style: { fontSize: 36, bold: true } })
  assert.equal(editor.slide.layout, 'blank')
  assert.equal(editor.slide.slots, undefined)
  assert.equal(editor.resolve(editor.slide).filter((e) => e.id === 'card-1-title').length, 1)
  assert.equal(editor.resolve(editor.slide).find((e) => e.id === 'card-1-title')?.style?.fontSize, 36)

  // Undo restores declarative cards slide
  editor.undo()
  assert.equal(editor.slide.layout, 'cards')
  assert.equal(editor.slide.slots.cards[0].title, 'Blazing Speed')

  // 7. Editing timeline step text updates slots.steps directly
  editor.go(2)
  editor.selected = 'step-2-detail'
  assert.equal(editor.element?.text, 'Polish')
  editor.updateElement('step-2-detail', { text: 'Release prep' }, 'text')
  assert.equal(editor.slide.slots.steps[1].detail, 'Release prep')
})

// ---------------------------------------------------------------------------
// Domain 5 #2: Customize Theme modal persists colors/fonts/presets on v2 decks
// ---------------------------------------------------------------------------

test('D5#2: customizeTheme persists v2 color edits, font edits, and v1 presets across normalize()', () => {
  const editor = new DeckEditor(() => undefined)
  const coreTheme = deckMod.builtInCoreThemes()[0]
  const v2Theme = {
    ...JSON.parse(JSON.stringify(coreTheme)),
    roles: {
      surface: '#f8fafc',
      onSurface: '#0f172a',
      surfaceAlt: '#e2e8f0',
      primary: '#0f766e',
      secondary: '#b45309',
      emphasis: '#b45309',
      muted: '#64748b',
      chart: ['#0f766e', '#b45309', '#2563eb'],
    },
    type: {
      heading: { latin: 'Georgia', thaana: 'MV Waheed' },
      body: { latin: 'Helvetica', thaana: 'Faruma' },
    },
  }
  const d = { settings: { ...deckMod.defaultSettings(), design: 2, theme: v2Theme }, slides: [] }
  d.slides.push(deckMod.newSlide(d, 'title'))
  editor.load('theme-v2', deckMod.serialize(d))

  // Edit colors & fonts on the v2 theme
  editor.commit((deck) => {
    const edited = {
      ...JSON.parse(JSON.stringify(deck.settings.theme)),
      background: '#101820',
      text: '#f5f5f5',
      accent: '#22c55e',
      accent2: '#f97316',
      headingFont: 'Inter',
      bodyFont: '',
    }
    deck.settings.theme = deckMod.customizeTheme(deck.settings.theme, edited)
  })
  const afterEdit = deckMod.resolveTheme(editor.deck.settings.theme)
  assert.equal(editor.deck.settings.theme.background, '#101820')
  assert.equal(afterEdit.roles.surface, '#101820')
  assert.equal(afterEdit.roles.onSurface, '#f5f5f5')
  assert.equal(afterEdit.roles.primary, '#22c55e')
  assert.equal(afterEdit.roles.secondary, '#f97316')
  assert.equal(afterEdit.type.heading.latin, 'Inter')
  assert.equal(afterEdit.type.heading.thaana, 'MV Waheed')
  assert.equal(afterEdit.type.body.latin, undefined)

  // Apply a v1 preset (Night) over a v2 theme — stale roles/colors/variants must not overwrite it
  editor.commit((deck) => {
    const preset = { name: 'Night', background: '#111827', text: '#f9fafb', accent: '#38bdf8', accent2: '#f59e0b' }
    deck.settings.theme = deckMod.customizeTheme(deck.settings.theme, { ...deck.settings.theme, ...preset }, { preset: true })
  })
  const afterPreset = deckMod.resolveTheme(editor.deck.settings.theme)
  assert.equal(editor.deck.settings.theme.background, '#111827')
  assert.equal(afterPreset.roles.surface, '#111827')
  assert.equal(afterPreset.roles.onSurface, '#f9fafb')
  assert.equal(afterPreset.roles.primary, '#38bdf8')
  assert.equal(afterPreset.roles.secondary, '#f59e0b')
})

// ---------------------------------------------------------------------------
// Domain 5 #5: Print/PDF image collection and v2 handout outline text
// ---------------------------------------------------------------------------

test('D5#5: collectDeckImageSources includes backgrounds, v2 slot images, and master images; text handouts include v2 slots', () => {
  const settings = deckMod.defaultSettings()
  settings.theme.motif = { background: { type: 'image', src: 'assets/motif-bg.png' } }
  settings.masters.title.background = { type: 'image', src: 'assets/master-bg.jpg' }
  settings.masters.title.elements.push({ id: 'logo', type: 'image', src: 'assets/logo.png', x: 0, y: 0, w: 60, h: 60 })

  const d = {
    settings,
    slides: [
      {
        id: 's1',
        layout: 'image-start',
        notes: '',
        background: { type: 'image', src: 'assets/slide-bg.webp' },
        slots: {
          title: 'V2 Handout Title',
          body: 'V2 handout body text',
          image: { src: 'assets/slot-hero.png', alt: 'Hero' },
        },
        elements: [{ id: 'pin-img', type: 'image', src: 'assets/pinned.png', pinned: true, x: 10, y: 10, w: 50, h: 50 }],
      },
    ],
  }

  const sources = renderMod.collectDeckImageSources(d)
  for (const expected of [
    'assets/motif-bg.png',
    'assets/master-bg.jpg',
    'assets/logo.png',
    'assets/slide-bg.webp',
    'assets/slot-hero.png',
    'assets/pinned.png',
  ]) {
    assert.ok(sources.has(expected), `expected ${expected} in collected image sources`)
  }

  const handoutHtml = renderMod.printDocument(d, 'Deck', { mode: 'handouts', thumbnails: false })
  assert.match(handoutHtml, /V2 Handout Title/)
  assert.match(handoutHtml, /V2 handout body text/)
})

// ---------------------------------------------------------------------------
// Domain 5 #11: DesignCard async render tracking for Canvas snapshot export
// ---------------------------------------------------------------------------

test('D5#11: trackCanvasRender and waitForDesignCanvases await pending DesignCard renders', async () => {
  let resolveRender
  const deferred = new Promise((res) => { resolveRender = res })
  const fakeCanvas = { dataset: {} }
  const fakeRoot = {
    querySelectorAll(selector) {
      assert.equal(selector, 'canvas[data-design-card-canvas]')
      return [fakeCanvas]
    },
  }

  canvasRendererMod.trackCanvasRender(fakeCanvas, deferred)
  assert.equal(fakeCanvas.dataset.designRenderState, 'pending')

  let finished = false
  const waitPromise = canvasRendererMod.waitForDesignCanvases(fakeRoot, 1000).then(() => { finished = true })
  await Promise.resolve()
  assert.equal(finished, false)

  resolveRender()
  await waitPromise
  assert.equal(finished, true)
  assert.equal(fakeCanvas.dataset.designRenderState, 'ready')
})

// ---------------------------------------------------------------------------
// Domain 5 #12: ShowKeys unblank after W (white screen)
// ---------------------------------------------------------------------------

test('D5#12: ShowKeys returns unblank action instead of flipping white screen to black', () => {
  const show = new keysMod.ShowKeys()
  assert.deepEqual(show.handle({ key: 'w' }, false), { type: 'blank', color: 'white' })
  assert.deepEqual(show.handle({ key: ' ' }, true), { type: 'unblank' })
  assert.deepEqual(show.handle({ key: 'ArrowRight' }, true), { type: 'unblank' })
  assert.deepEqual(show.handle({ key: 'b' }, true), { type: 'blank', color: 'black' })
  assert.deepEqual(show.handle({ key: 'Escape' }, true), { type: 'exit' })
})

// ---------------------------------------------------------------------------
// Component wiring & overlay regressions (Domain 5 #3, #4, #6–#16 & Domain 6 #4, #6)
// ---------------------------------------------------------------------------

test('D5#3: CanvasWorkspace keeps inline file input mounted outside conditional inline editor', () => {
  const src = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const inputIdx = src.indexOf('bind:this={inlineUploadInputEl}')
  const editIfIdx = src.indexOf('{#if editingObject && inlineEditStyle}')
  assert.ok(inputIdx > 0 && editIfIdx > 0, 'both markers must exist')
  assert.ok(inputIdx < editIfIdx, 'inlineUploadInputEl must be mounted outside {#if editingObject && inlineEditStyle}')
})

test('D5#4 & D5#13: DesignPanel passes custom layoutDef, reloads bg images on open; Transition popover lists v2 layouts', () => {
  const panel = read('../src/lib/presentations/DesignPanel.svelte')
  const workspace = read('../src/lib/presentations/PresentationWorkspace.svelte')

  assert.match(panel, /onlayout:\s*\(layoutId:\s*string,\s*layoutDef\?:\s*LayoutDef\)\s*=>\s*void/)
  assert.match(panel, /onlayout\(opt\.id,\s*opt\.def\)/)
  assert.match(panel, /onopen=\{\(\)\s*=>\s*\{\s*if\s*\(bgMode === 'image'\)\s*void loadBgMedia\(\)\s*\}\}/)

  assert.match(workspace, /function setLayout\(layout:\s*string,\s*layoutDef\?:\s*LayoutDef\)/)
  assert.match(workspace, /d\.settings\.layouts\s*=\s*\{[\s\S]*?\[layout\]:\s*JSON\.parse\(JSON\.stringify\(layoutDef\)\)/)
  assert.match(workspace, /<optgroup label="Archetypes">[\s\S]*?builtInLayouts\(\)/)
  assert.match(workspace, /<optgroup label="Custom">/)
})

test('D5#6 / D6#4 & D6#6 & D5#15: PresentMode, SendToCanvasModal toast, CanvasToolbar, and CanvasCardOverlay push browser overlay', () => {
  const presentMode = read('../src/lib/presentations/PresentMode.svelte')
  const sendModal = read('../src/lib/canvas/SendToCanvasModal.svelte')
  const toolbar = read('../src/lib/canvas/CanvasToolbar.svelte')
  const cardOverlay = read('../src/lib/canvas/CanvasCardOverlay.svelte')

  assert.match(presentMode, /browserStore\.pushOverlay\(\)/)
  assert.match(presentMode, /case 'unblank':\s*blank = ''/)

  assert.match(sendModal, /if\s*\(!sendToCanvas\.toast \|\| !browserFeature\.enabled\)\s*return[\s\S]*?browserStore\.pushOverlay\(\)/)
  assert.match(toolbar, /if\s*\(\(!showAutoFlowPopover && !showImagePopover\) \|\| !browserFeature\.enabled\)\s*return[\s\S]*?browserStore\.pushOverlay\(\)/)
  assert.match(cardOverlay, /if\s*\(!openPopover \|\| !browserFeature\.enabled\)\s*return[\s\S]*?browserStore\.pushOverlay\(\)/)
})

test('D5#7: CanvasInspector and CanvasObjectList support design cards cleanly', () => {
  const inspector = read('../src/lib/canvas/CanvasInspector.svelte')
  const objList = read('../src/lib/canvas/CanvasObjectList.svelte')

  assert.match(inspector, /import DesignCard from '\.\.\/design\/DesignCard\.svelte'/)
  assert.match(inspector, /card\.cardKind === 'url' \|\| card\.cardKind === 'design'/)
  assert.match(inspector, /card\.cardKind === 'design' && preview\?\.design[\s\S]*?<DesignCard scene=\{preview\.design\} \{mediaVersion\} \/>/)
  assert.match(inspector, /card\.cardKind === 'design'[\s\S]*?<PenTool/)

  assert.match(objList, /if\s*\(obj\.cardKind === 'design'\)\s*return 'Design'/)
  assert.match(objList, /obj\.cardKind === 'design'[\s\S]*?<PenTool/)
})

test('D5#8: CanvasInsertModal validates Web URL before enabling confirm and shows inline error', () => {
  const modal = read('../src/lib/canvas/CanvasInsertModal.svelte')
  assert.match(modal, /const normalizedManualUrl = \$derived\(manualUrl\.trim\(\) \? normalizeManualUrl\(manualUrl\) : ''\)/)
  assert.match(modal, /if\s*\(browserSubMode === 'url'\)\s*return normalizedManualUrl\.length > 0/)
  assert.match(modal, /manualUrlInvalid[\s\S]*?role="alert"/)
})

test('D5#9: CanvasWorkspace and CanvasToolbar surface media import/list errors instead of swallowing them', () => {
  const workspace = read('../src/lib/canvas/CanvasWorkspace.svelte')
  const toolbar = read('../src/lib/canvas/CanvasToolbar.svelte')

  assert.match(workspace, /showWorkspaceError\(`Could not insert image: \$\{errorMessage\(cause\)\}`\)/)
  assert.match(workspace, /showWorkspaceError\(`Could not import \$\{failures\[0\]\}`\)/)
  assert.match(workspace, /\{#if workspaceError\}[\s\S]*?role="alert"/)

  assert.match(toolbar, /imageLoadError = errorMessage\(cause\)/)
  assert.match(toolbar, /\{:else if imageLoadError\}[\s\S]*?role="alert"/)
})

test('D5#10: PresentationWorkspace Insert Media popover keys media state by MediaKind with empty state', () => {
  const workspace = read('../src/lib/presentations/PresentationWorkspace.svelte')
  assert.match(workspace, /let mediaItems = \$state<Record<MediaKind,/)
  assert.match(workspace, /let mediaLoading = \$state<Record<MediaKind, boolean>>/)
  assert.match(workspace, /let mediaLoaded = \$state<Record<MediaKind, boolean>>/)
  assert.match(workspace, /mediaLoaded\[kind\] && mediaItems\[kind\]\.length === 0/)
})

test('D5#11, D5#14, D5#16: exportSnapshot awaits design canvases; DesignMaskPanel reacts to mediaRevision while keeping font loading; CanvasExportModal guards close', () => {
  const snapshot = read('../src/lib/canvas/exportSnapshot.ts')
  const designCard = read('../src/lib/design/DesignCard.svelte')
  const maskPanel = read('../src/lib/design/DesignMaskPanel.svelte')
  const exportModal = read('../src/lib/canvas/CanvasExportModal.svelte')

  assert.match(snapshot, /waitForDesignCanvases\(domLayerEl,\s*2500\)/)
  assert.match(designCard, /trackCanvasRender\(canvas,\s*task\)/)
  assert.match(designCard, /data-design-card-canvas/)

  // D5#14 + verify preserved working-tree font loading edits!
  assert.match(maskPanel, /void studio\.mediaRevision/)
  assert.match(maskPanel, /settings\.loadSystemFonts\(\)/)
  assert.match(maskPanel, /onopen=\{\(\)\s*=>\s*void settings\.loadSystemFonts\(\)\}/)

  // D5#16
  assert.match(exportModal, /<Modal title=\{modalTitle\} closable=\{!exporting\} onclose=\{onclose\}>/)
})

// Shared golden fixture tests for Presentations Design System v2.
// Verifies 1-to-1 parity with internal/presentations/testdata/*.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import type { Deck, Slide } from './deck'

const root = fileURLToPath(new URL('../../..', import.meta.url))
const testdataDir = fileURLToPath(new URL('../../../../internal/presentations/testdata/', import.meta.url))
const readFixture = (name: string) => readFileSync(`${testdataDir}${name}`, 'utf8')

let server: ViteDevServer
let deckMod: typeof import('./deck')
let layoutMod: typeof import('./layout')
let checkMod: typeof import('./check')
let renderMod: typeof import('./render')
let presenceMod: typeof import('../ai/presence')

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../../../node_modules/.vite-design-test', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })
  deckMod = (await server.ssrLoadModule('/src/lib/presentations/deck.ts')) as unknown as typeof import('./deck')
  layoutMod = (await server.ssrLoadModule('/src/lib/presentations/layout.ts')) as unknown as typeof import('./layout')
  checkMod = (await server.ssrLoadModule('/src/lib/presentations/check.ts')) as unknown as typeof import('./check')
  renderMod = (await server.ssrLoadModule('/src/lib/presentations/render.ts')) as unknown as typeof import('./render')
  presenceMod = (await server.ssrLoadModule('/src/lib/ai/presence.ts')) as unknown as typeof import('../ai/presence')
})
after(async () => { await server?.close() })

test('unknown_keys.md round-trips byte-identically and preserves Extra + notes -->', () => {
  const raw = readFixture('unknown_keys.md')
  const deck = deckMod.parse(raw)
  assert.equal(deckMod.serialize(deck), raw)
  assert.equal(deck.settings.extra?.aDeckKey, 'alpha')
  assert.equal(deck.settings.extra?.zDeckKey, 42)
  assert.equal(deck.settings.theme.extra?.xThemeFlag, true)
  assert.equal(deck.settings.masters['title']?.extra?.xMasterMeta, 'keep')
  assert.equal(deck.slides[0].extra?.xSlideNote, 'preserve')
  assert.deepEqual(deck.slides[0].elements[0].extra?.xElCustom, [1, 2, 3])
  assert.equal(deck.slides[0].elements[0].style?.extra?.xStyleCustom, 'ok')
  assert.equal(deck.slides[0].notes, 'Line one --> arrow\n-->\nLine three')
})

test('v1_untouched.md round-trips byte-identically', () => {
  const raw = readFixture('v1_untouched.md')
  const deck = deckMod.parse(raw)
  assert.equal(deckMod.serialize(deck), raw)
  assert.equal(deck.settings.design, undefined)
})

test('theme_v2.md round-trips byte-identically and resolves roles, variants, agenda and pinned elements', () => {
  const raw = readFixture('theme_v2.md')
  const deck = deckMod.parse(raw)
  assert.equal(deckMod.serialize(deck), raw)
  assert.equal(deck.settings.design, 2)
  assert.equal(deck.settings.sections?.length, 2)

  // Slide 1 has variant: "dark" and a pinned sparkles icon
  const s1Roles = deckMod.resolveSlideVariant(deck, deck.slides[0])
  assert.equal(s1Roles.surface, '#0f172a')
  const s1Els = layoutMod.resolveLayout(deck, deck.slides[0])
  assert.ok(s1Els.some(el => el.id === 'badge' && el.type === 'icon' && el.icon === 'sparkles' && el.pinned))

  // Slide 2 is agenda with omitted items -> auto-populated from deck.settings.sections
  const s2Els = layoutMod.resolveLayout(deck, deck.slides[1])
  const itemsEl = s2Els.find(el => el.id === 'items')
  assert.ok(itemsEl?.text?.includes('1. Overview'))
  assert.ok(itemsEl?.text?.includes('2. Results'))
})

test('layout_golden.json matches Go ResolveLayout coordinates 1-to-1', () => {
  const golden = JSON.parse(readFixture('layout_golden.json')) as {
    cases: Array<{
      name: string
      size: string
      slide: Slide
      expect: Record<string, number | boolean>
    }>
  }

  for (const tc of golden.cases) {
    const deck: Deck = { settings: deckMod.defaultSettings(tc.size), slides: [tc.slide] }
    const els = layoutMod.resolveLayout(deck, tc.slide)
    const byId = new Map(els.map(e => [e.id, e]))

    if (tc.expect.titleX !== undefined) {
      assert.equal(byId.get('title')?.x, tc.expect.titleX, `${tc.name}: titleX`)
    }
    if (tc.expect.titleW !== undefined) {
      assert.equal(byId.get('title')?.w, tc.expect.titleW, `${tc.name}: titleW`)
    }
    if (tc.expect.hasMotif) {
      assert.ok(byId.has('image-motif'), `${tc.name}: expected image-motif`)
      assert.ok(byId.has('image-icon'), `${tc.name}: expected image-icon`)
      assert.equal(byId.get('image-motif')?.x, tc.expect.motifX, `${tc.name}: motifX`)
    }
    if (tc.expect.imageX !== undefined) {
      assert.equal(byId.get('image')?.x, tc.expect.imageX, `${tc.name}: imageX`)
    }
    if (tc.expect.imageW !== undefined) {
      assert.equal(byId.get('image')?.w, tc.expect.imageW, `${tc.name}: imageW`)
    }
    if (tc.expect.axisX !== undefined) {
      assert.equal(byId.get('timeline-axis')?.x, tc.expect.axisX, `${tc.name}: axisX`)
    }
    if (tc.expect.axisW !== undefined) {
      assert.equal(byId.get('timeline-axis')?.w, tc.expect.axisW, `${tc.name}: axisW`)
    }
  }
})

test('check_golden.json matches Go CheckDeck findings and metrics 1-to-1', () => {
  const golden = JSON.parse(readFixture('check_golden.json')) as {
    deck: Deck
    expectCodes: string[]
    expectLongestSameLayoutRun: number
  }
  const report = checkMod.checkDeck(golden.deck)
  assert.equal(report.metrics.longestSameLayoutRun, golden.expectLongestSameLayoutRun)
  const codes = new Set(report.findings.map(f => f.code))
  for (const expected of golden.expectCodes) {
    assert.ok(codes.has(expected), `expected finding code "${expected}", got: ${[...codes].join(', ')}`)
  }
})

test('validateSlots catches missing required slots and unknown slots', () => {
  const cover = layoutMod.builtInLayouts().find(l => l.id === 'cover')!
  const errs = layoutMod.validateSlots(cover, { bogus: 'x' })
  assert.ok(errs.some(e => e.includes('unknown slot "bogus"')))
  assert.ok(errs.some(e => e.includes('required slot "title"')))
})

test('builtInCoreThemes and pickThemeForTitle are deterministic and non-default', () => {
  const themes = deckMod.builtInCoreThemes()
  assert.equal(themes.length, 4)
  const picked = deckMod.pickThemeForTitle('Q4 Strategy Review')
  assert.notEqual(picked.name, 'Edzet')
  assert.equal(deckMod.pickThemeForTitle('Q4 Strategy Review').name, picked.name)
})

test('renderSlide renders v2 gradients, scrims, icons, chart palette, and rejects unsafe CSS/URLs', () => {
  const raw = readFixture('theme_v2.md')
  const deck = deckMod.parse(raw)
  const html1 = renderMod.renderSlide(deck, deck.slides[0])
  assert.ok(html1.includes('linear-gradient(135deg,'))
  assert.ok(html1.includes('--ez-surface:'))
  assert.ok(html1.includes('--ez-primary:'))
  assert.ok(html1.includes('ez-icon'))
  assert.ok(html1.includes('<svg viewBox="0 0 24 24"'))

  // Image background + scrim
  const imgSlide: Slide = {
    id: 'bg-img', layout: 'blank', notes: '', elements: [],
    background: {
      type: 'image', src: 'assets/hero.svg', fit: 'cover', focus: 'top',
      scrim: { color: '#000000', opacity: 0.45 },
    },
  }
  const htmlImg = renderMod.renderSlide(deck, imgSlide, { mediaURL: src => `/media/${src}` })
  assert.ok(htmlImg.includes('ez-bg-image'))
  assert.ok(htmlImg.includes('/media/assets/hero.svg'))
  assert.ok(htmlImg.includes('ez-bg-scrim'))
  assert.ok(htmlImg.includes('opacity:0.45'))

  imgSlide.elements = [{ id: 'stretched', type: 'image', src: 'assets/photo.png', fit: 'fill', x: 10, y: 10, w: 300, h: 100 }]
  const stretched = renderMod.renderSlide(deck, imgSlide, { mediaURL: src => `/media/${src}` })
  assert.ok(stretched.includes('object-fit:fill;'))

  // Malicious URL rejected in background image
  const evilSlide: Slide = {
    id: 'evil', layout: 'blank', notes: '', elements: [],
    background: { type: 'image', src: 'https://evil.example/x.png' },
  }
  const htmlEvil = renderMod.renderSlide(deck, evilSlide, { mediaURL: src => src })
  assert.ok(!htmlEvil.includes('evil.example'))

  // SafePaint rejects raw CSS
  const roles = deckMod.resolveTheme(deck.settings.theme).roles
  assert.equal(renderMod.safePaint('url(javascript:alert(1))', deck.settings.theme, roles, '#fff'), '#fff')
  assert.equal(renderMod.safePaint('red; background: url(x)', deck.settings.theme, roles, '#fff'), '#fff')
  assert.equal(renderMod.safePaint('primary', deck.settings.theme, roles, '#fff'), roles.primary)
  assert.ok(deckMod.validateColor(deck.settings.theme, 'rgb(1,2,3)') !== null)
  assert.ok(deckMod.validateBackground(deck.settings.theme, { type: 'image', src: '../secret.png' }) !== null)
  assert.ok(deckMod.validateIconName('bad_icon!') !== null)

  // Chart uses full theme roles.chart palette
  const svg = renderMod.chartSVG(
    { type: 'bar', labels: ['A', 'B'], series: [
      { name: 'S1', values: [1, 2] },
      { name: 'S2', values: [2, 3] },
      { name: 'S3', values: [3, 4] },
    ] },
    400, 300, deck.settings.theme, roles,
  )
  assert.ok(svg.includes(roles.chart[2]))
})

test('presentation checks and renders identify the deck without taking a write lock', () => {
  for (const writeTool of ['edzet_update_presentation_theme', 'edzet_set_presentation_sections']) {
    assert.equal(presenceMod.callMode(writeTool), 'write')
    const target = presenceMod.callTarget(writeTool, JSON.stringify({ id: 'deck-1' }))
    assert.equal(target.mode, 'write')
    assert.equal(target.kind, 'presentation')
    assert.deepEqual(target.documents, [{ id: 'deck-1' }])
  }

  for (const readTool of [
    'edzet_list_deck_designs', 'edzet_check_presentation', 'edzet_render_slide', 'edzet_save_deck_design',
  ]) {
    assert.equal(presenceMod.callMode(readTool), 'read')
    const target = presenceMod.callTarget(readTool, JSON.stringify({ id: 'deck-1' }))
    assert.equal(target.mode, 'read')
    const hasDeck = readTool === 'edzet_check_presentation' || readTool === 'edzet_render_slide'
    assert.equal(target.kind, hasDeck ? 'presentation' : undefined)
    assert.deepEqual(target.documents, hasDeck ? [{ id: 'deck-1' }] : [])
  }
})

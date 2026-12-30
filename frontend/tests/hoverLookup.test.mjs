// Dictionary hover hotkey gating. Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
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
  mod = await server.ssrLoadModule('/src/lib/editor/hoverLookup.ts')
})
after(async () => { await server?.close() })

test('plain hover never enables dictionary lookup, while Option/Alt does', () => {
  assert.equal(mod.hasHoverLookupModifier({ altKey: false, metaKey: false, ctrlKey: false, shiftKey: false }), false)
  assert.equal(mod.hasHoverLookupModifier({ altKey: true, metaKey: false, ctrlKey: false, shiftKey: false }), true)
  // Combined modifier chords must not trigger hover lookup.
  assert.equal(mod.hasHoverLookupModifier({ altKey: true, metaKey: true, ctrlKey: false, shiftKey: false }), false)
  assert.equal(mod.hasHoverLookupModifier({ altKey: true, metaKey: false, ctrlKey: true, shiftKey: false }), false)
  assert.equal(mod.hasHoverLookupModifier({ altKey: true, metaKey: false, ctrlKey: false, shiftKey: true }), false)
})

test('Option/Alt keydown triggers lookup only on non-repeating standalone Alt outside IME', () => {
  const base = { key: 'Alt', code: 'AltLeft', altKey: true, metaKey: false, ctrlKey: false, shiftKey: false }
  assert.equal(mod.isHoverLookupHotkey(base), true)
  assert.equal(mod.isHoverLookupHotkey({ ...base, code: 'AltRight' }), true)
  assert.equal(mod.isHoverLookupHotkey({ ...base, repeat: true }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, isComposing: true }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, keyCode: 229 }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, metaKey: true }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, ctrlKey: true }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, shiftKey: true }), false)
  assert.equal(mod.isHoverLookupHotkey({ ...base, key: 'd', code: 'KeyD' }), false)
})

test('Option/Alt keydown does not dismiss an open hover card, while other keys do', () => {
  const alt = { key: 'Alt', code: 'AltLeft', altKey: true, metaKey: false, ctrlKey: false, shiftKey: false }
  assert.equal(mod.shouldDismissHoverOnKeydown(alt), false)
  assert.equal(mod.shouldDismissHoverOnKeydown({ ...alt, repeat: true }), false)
  assert.equal(mod.shouldDismissHoverOnKeydown({ key: 'Escape', altKey: false, metaKey: false, ctrlKey: false, shiftKey: false }), true)
  assert.equal(mod.shouldDismissHoverOnKeydown({ key: 'Backspace', altKey: true, metaKey: false, ctrlKey: false, shiftKey: false }), true)
  assert.equal(mod.shouldDismissHoverOnKeydown({ key: 'a', altKey: false, metaKey: false, ctrlKey: false, shiftKey: false }), true)
})

test('resolveDhivehiHoverMode suppresses dictionary on plain hover but keeps diagnostics and review hits', () => {
  // Plain hover over a normal Thaana word: no dictionary, no Dhivehi card.
  assert.deepEqual(
    mod.resolveDhivehiHoverMode({
      containsThaana: true,
      hoverLookupEnabled: true,
      hotkeyActive: false,
      hasDhivehiDecoration: false,
      hasReviewHit: false,
    }),
    { includeDictionary: false, shouldInspectDhivehi: false },
  )

  // Hotkey hover over a Thaana word with pref enabled: shows dictionary.
  assert.deepEqual(
    mod.resolveDhivehiHoverMode({
      containsThaana: true,
      hoverLookupEnabled: true,
      hotkeyActive: true,
      hasDhivehiDecoration: false,
      hasReviewHit: false,
    }),
    { includeDictionary: true, shouldInspectDhivehi: true },
  )

  // Hotkey hover when hoverLookup pref is disabled: suppressed.
  assert.deepEqual(
    mod.resolveDhivehiHoverMode({
      containsThaana: true,
      hoverLookupEnabled: false,
      hotkeyActive: true,
      hasDhivehiDecoration: false,
      hasReviewHit: false,
    }),
    { includeDictionary: false, shouldInspectDhivehi: false },
  )

  // Plain hover over a flagged orthography/lint underline: still inspects without dictionary mode.
  assert.deepEqual(
    mod.resolveDhivehiHoverMode({
      containsThaana: true,
      hoverLookupEnabled: true,
      hotkeyActive: false,
      hasDhivehiDecoration: true,
      hasReviewHit: false,
    }),
    { includeDictionary: false, shouldInspectDhivehi: true },
  )

  // Plain hover over an active AI review suggestion: still inspects without dictionary mode.
  assert.deepEqual(
    mod.resolveDhivehiHoverMode({
      containsThaana: true,
      hoverLookupEnabled: true,
      hotkeyActive: false,
      hasDhivehiDecoration: false,
      hasReviewHit: true,
    }),
    { includeDictionary: false, shouldInspectDhivehi: true },
  )
})

test('hoverLookupHotkeyLabel matches platform conventions', () => {
  assert.equal(mod.hoverLookupHotkeyLabel(true), '⌥ Option')
  assert.equal(mod.hoverLookupHotkeyLabel(false), 'Alt')
})

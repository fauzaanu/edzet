import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('FontPicker uses top-layer manual popover, viewport clamping, capture dismissal, and overlay ref-counting', () => {
  const src = read('../src/lib/components/FontPicker.svelte')
  assert.match(src, /class="sheet"[^>]*popover="manual"/)
  assert.match(src, /showPopoverSafe\(/)
  assert.match(src, /hidePopoverSafe\(/)
  assert.match(src, /browserStore\.pushOverlay\(\)/)
  assert.match(src, /position:\s*fixed/)
  assert.match(src, /panel\.style\.bottom\s*=/)
  assert.match(src, /panel\.style\.top\s*=/)
  assert.match(src, /panel\.style\.maxBlockSize\s*=/)
  assert.match(src, /new ResizeObserver\(position\)/)
  assert.match(src, /window\.addEventListener\('resize', position\)/)
  assert.match(src, /window\.addEventListener\('scroll', onScroll, true\)/)
  assert.match(src, /document\.addEventListener\('pointerdown', outside, true\)/)
  assert.match(src, /document\.addEventListener\('focusin', outside, true\)/)
  assert.match(src, /document\.addEventListener\('keydown', onDocumentKeydown, true\)/)
  assert.match(src, /event\.composedPath\(\)/)
  assert.doesNotMatch(src, /<svelte:window onpointerdown=/)
  // WKWebView rule: flex column scroll container with flex: none rows, not grid + max-block-size + overflow-y.
  assert.match(src, /\.options\s*\{[^}]*flex:\s*1 1 auto;[^}]*min-block-size:\s*0;[^}]*overflow-y:\s*auto;/)
  assert.match(src, /\.options li\s*\{[^}]*flex:\s*none;/)
  // Escape inside onDocumentKeydown calls both preventDefault and stopPropagation so focusing any control inside closes on Escape.
  assert.match(src, /if \(event\.key === 'Escape'\) \{[\s\S]*?event\.preventDefault\(\)[\s\S]*?event\.stopPropagation\(\)[\s\S]*?close\(\)/)
  // Always show all installed system fonts without gating behind a checkbox.
  assert.doesNotMatch(src, /Show all system fonts/)
  assert.doesNotMatch(src, /type="checkbox"/)
})

test('PageStyles and FormatPopover load system fonts when opened', () => {
  const appSrc = read('../src/App.svelte')
  const editorSrc = read('../src/lib/editor/ThaanaEditor.svelte')
  assert.match(appSrc, /if \(pageStylesOpen\) \{[\s\S]*?settings\.loadSystemFonts\(\)/)
  assert.match(appSrc, /<pageStyles\.component[\s\S]*?fontsLoading=\{settings\.fontsLoading\}/)
  assert.match(editorSrc, /void settings\.loadSystemFonts\(\)/)
  assert.match(editorSrc, /<FormatPopover[\s\S]*?fontsLoading=\{settings\.fontsLoading\}/)
})

test('FormatPopover uses capture outside-click, focusin, scroll, ResizeObserver, flip clamping, and Escape isolation', () => {
  const src = read('../src/lib/editor/FormatPopover.svelte')
  assert.match(src, /browserStore\.pushOverlay\(\)/)
  assert.match(src, /document\.addEventListener\('pointerdown', outside, true\)/)
  assert.match(src, /document\.addEventListener\('focusin', outside, true\)/)
  assert.match(src, /window\.addEventListener\('scroll', onScroll, true\)/)
  assert.match(src, /new ResizeObserver\(place\)/)
  assert.match(src, /event\.composedPath\(\)\.includes\(surface\)/)
  assert.match(src, /surface\.contains\(target\)/)
  assert.match(src, /const placeAbove = needed > below && above > below/)
  assert.match(src, /setStyle\(surface, 'maxBlockSize'/)
  assert.match(src, /setStyle\(surface, 'bottom'/)
  assert.match(src, /setStyle\(surface, 'top'/)
  assert.match(src, /panel\?\.querySelector\(':popover-open'\)/)
  assert.match(src, /event\.preventDefault\(\)\s*\n\s*event\.stopPropagation\(\)/)
  assert.doesNotMatch(src, /<svelte:window onpointerdown=/)
})

test('PluginsView uses capture-phase composedPath outside click for install popover', () => {
  const src = read('../src/lib/components/PluginsView.svelte')
  assert.match(src, /document\.addEventListener\('pointerdown', outside, true\)/)
  assert.match(src, /document\.removeEventListener\('pointerdown', outside, true\)/)
  assert.match(src, /event\.composedPath\(\)/)
  assert.doesNotMatch(src, /<svelte:window onpointerdown=/)
})

test('Modal blocks drag-out backdrop dismissal and double-Escape close-watcher bypass', () => {
  const src = read('../src/lib/components/Modal.svelte')
  assert.match(src, /onpointerdown=\{onBackdropPointerDown\}/)
  assert.match(src, /backdropDown = isOutsideDialog\(event\)/)
  assert.match(src, /if \(!canClose \|\| !startedOutside\) return/)
  assert.match(src, /if \(event\.key === 'Escape' && !canClose\) \{\s*\n\s*event\.preventDefault\(\)\s*\n\s*return\s*\n\s*\}/)
})

test('PluginSuggester and PluginHoverCard register overlay ref-count and PluginHoverCard clamps bottom edge', () => {
  const suggester = read('../src/lib/editor/PluginSuggester.svelte')
  const hover = read('../src/lib/editor/PluginHoverCard.svelte')
  assert.match(suggester, /browserStore\.pushOverlay\(\)/)
  assert.match(hover, /browserStore\.pushOverlay\(\)/)
  assert.match(hover, /Math\.min\(y \+ 12, Math\.max\(8, viewportHeight - height - 8\)\)/)
})

test('InlineSlip ignores Escape originating inside any popover', () => {
  const slip = read('../src/lib/editor/InlineSlip.svelte')
  assert.match(slip, /event\.defaultPrevented/)
  assert.match(slip, /event\.target\.closest\('dialog, \[popover\], \.context-menu'\)/)
})

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('ThaanaEditor clamps diagnostic popover in viewport coordinates, handles Escape, and matches narrow-desk margin-note', () => {
  const src = read('../src/lib/editor/ThaanaEditor.svelte')
  // Narrow-desk .margin-note rule matches .margin-mark in LTR and RTL.
  assert.match(src, /@container desk \(max-width: 520px\) \{\s*\.writing-body :global\(\.margin-note\) \{ inset-inline-end: -18px; inline-size: 18px; \}\s*\}/)
  // .diagnostic is a top-layer fixed popover with ResizeObserver + scroll repositioning.
  assert.match(src, /class="diagnostic"[^>]*popover="manual"[^>]*use:showInTopLayer[^>]*bind:this=\{diagnosticEl\}/)
  assert.match(src, /\.diagnostic \{[^}]*position:\s*fixed;[^}]*overflow-y:\s*auto;/)
  assert.match(src, /\.diagnostic:popover-open \{ display: block; \}/)
  assert.match(src, /\.diagnostic-list \{ display: grid; gap: 8px; align-content: start; grid-auto-rows: max-content; \}/)
  assert.doesNotMatch(src, /\.writing-body\[dir='rtl'\] \.diagnostic \{/)
  assert.match(src, /function positionDiagnostic\(\)/)
  assert.match(src, /const observer = new ResizeObserver\(positionDiagnostic\)/)
  assert.match(src, /window\.addEventListener\('resize', positionDiagnostic\)/)
  assert.match(src, /window\.addEventListener\('scroll', onScroll, true\)/)
  assert.match(src, /const preferredLeft = rtl \? rect\.left : rect\.right - width/)
  assert.match(src, /const left = Math\.max\(edge, Math\.min\(preferredLeft, vw - width - edge\)\)/)
  assert.match(src, /const placeAbove = needed > below && above > below/)
  // Escape inside .diagnostic or .margin-note invokes closeDiagnostic before stopPropagation.
  assert.match(src, /onkeydown=\{event => \{ if \(event\.key === 'Escape'\) closeDiagnostic\(event\); event\.stopPropagation\(\) \}\}/)
})

test('ThaanaEditor positionBubble does not double-subtract canvas scroll and pushes overlay for format-bubble and diagnostic', () => {
  const src = read('../src/lib/editor/ThaanaEditor.svelte')
  const bubbleFn = src.slice(src.indexOf('function positionBubble()'), src.indexOf('function readPageRange('))
  assert.doesNotMatch(bubbleFn, /scrollLeft|scrollTop/)
  assert.match(src, /const bubbleOpen = \$derived\(!!anchor && \(!toolsOpen \|\| plugins\.selectionActions\.length > 0\)\)/)
  assert.match(src, /if \(!bubbleOpen \|\| !browserFeature\.enabled\) return\s*\n\s*return untrack\(\(\) => browserStore\.pushOverlay\(\)\)/)
  assert.match(src, /if \(diagnostic === null \|\| !browserFeature\.enabled\) return\s*\n\s*return untrack\(\(\) => browserStore\.pushOverlay\(\)\)/)
  assert.match(src, /\{#if bubbleOpen && anchor\}/)
})

test('PagePreview guards unset page width against NaN or Infinity preview scale', () => {
  const src = read('../src/lib/editor/PagePreview.svelte')
  assert.match(src, /const pageWidth = parseFloat\(page\.style\.width\) \|\| width;/)
  assert.match(src, /if \(pageWidth > 0\) page\.style\.setProperty\('--preview-scale', Math\.min\(1, Math\.max\(1, width - 40\) \/ pageWidth\)\);/)
})

test('the Edit CSS rail control targets the drawer only while it is mounted', () => {
  const view = read('../src/lib/htmlDesign/HTMLDesign.svelte')
  const rail = read('../src/lib/components/Masthead.svelte')
  assert.match(view, /get expanded\(\) \{ return drawer \}/)
  assert.match(view, /\{#if drawer\}\s*<div [^>]*id="design-css"/)
  assert.match(rail, /aria-expanded=\{designTools.expanded\}\s*aria-controls=\{designTools.expanded \? 'design-css' : undefined\}/)
})

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

test('Grid uses capture-phase composedPath dismissal and resets filterMenu on sheet switch, lock, or removed filter', () => {
  const src = read('../src/lib/spreadsheets/Grid.svelte')
  assert.match(src, /document\.addEventListener\('pointerdown', dismissFilter, true\)/)
  assert.match(src, /document\.addEventListener\('focusin', dismissFilter, true\)/)
  assert.match(src, /document\.removeEventListener\('pointerdown', dismissFilter, true\)/)
  assert.match(src, /document\.removeEventListener\('focusin', dismissFilter, true\)/)
  assert.match(src, /event\.composedPath\(\)/)
  assert.doesNotMatch(src, /<svelte:window[^>]*onpointerdown=/)
  assert.match(src, /filterMenu\.sheet !== currentSheet/)
  assert.match(src, /locked \|\| !activeFilter \|\| filterMenu\.sheet !== currentSheet/)
  assert.match(src, /if \(!filter \|\| ctl\.locked\) return/)
})

test('Grid provides WKWebView field-sizing fallback, pointerId checks, blur/lostpointercapture cleanup, and narrow list-pick clamp', () => {
  const src = read('../src/lib/spreadsheets/Grid.svelte')
  assert.match(src, /@supports not \(field-sizing: content\)\s*\{\s*\.editor-anchor :global\(\.cell-input\)\s*\{\s*overflow:\s*auto;\s*\}\s*\}/)
  assert.match(src, /CSS\.supports\('field-sizing', 'content'\)/)
  assert.match(src, /function sizeInput\(\)/)
  assert.match(src, /activePointerId/)
  assert.match(src, /event\.pointerId !== activePointerId/)
  assert.match(src, /onlostpointercapture=\{lostpointercapture\}/)
  assert.match(src, /<svelte:window onblur=\{clearPointerState\} \/>/)
  assert.match(src, /Math\.min\(22, box\.width\)/)
  assert.match(src, /box\.inline \+ Math\.max\(0, box\.width - pickWidth\)/)
  assert.match(src, /<Select class="list-pick"\s+style="[^"]*inline-size: \{pickWidth\}px;/)
})

test('SheetTabs cancels invalid rename on blur, routes errors via ctl.notice, and guards IME on Enter/Escape', () => {
  const src = read('../src/lib/spreadsheets/SheetTabs.svelte')
  assert.match(src, /if \(event\.isComposing \|\| event\.keyCode === 229\) return/)
  assert.match(src, /event\.key === 'Escape'[\s\S]*?event\.preventDefault\(\)[\s\S]*?event\.stopPropagation\(\)/)
  assert.match(src, /ctl\.notice = error/)
  assert.match(src, /if \(fromBlur\) \{\s*renaming = null\s*problem = ''\s*\}/)
  assert.match(src, /onblur=\{\(\) => finishRename\(true, true\)\}/)
  assert.doesNotMatch(src, /class="problem"/)
})

test('SpreadsheetView keeps .stats button unshrunk and ChartDialog collapses to one column on narrow widths', () => {
  const view = read('../src/lib/spreadsheets/SpreadsheetView.svelte')
  const chart = read('../src/lib/spreadsheets/ChartDialog.svelte')
  assert.match(view, /\.stats button\s*\{[^}]*flex:\s*none;/)
  assert.match(chart, /@media \(max-width: (?:660|720)px\)\s*\{\s*\.chart-dialog\s*\{\s*grid-template-columns:\s*minmax\(0, 1fr\);\s*\}\s*\}/)
})

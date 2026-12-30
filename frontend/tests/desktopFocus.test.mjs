import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import test from 'node:test'
import postcss from 'postcss'

const src = new URL('../src/', import.meta.url)

test('desktop keyboard focus never draws an outline or ring shadow', () => {
  for (const file of readdirSync(src, { recursive: true })) {
    if (!/\.(css|svelte)$/.test(file)) continue
    const source = readFileSync(new URL(file, src), 'utf8')
    const css = file.endsWith('.css') ? source : source.match(/^<style(?:\s[^>]*)?>([\s\S]*?)<\/style>/m)?.[1]
    if (!css) continue
    postcss.parse(css, { from: file }).walkRules(rule => {
      if (!rule.selector.replace(/:not\([^)]*\)/g, '').includes(':focus')) return
      const inForcedColors = rule.parent?.type === 'atrule' && rule.parent.name === 'media' && rule.parent.params.includes('forced-colors')
      rule.walkDecls(decl => {
        const location = file + ' ' + rule.selector
        if (decl.prop === 'outline' && !inForcedColors) assert.match(decl.value, /^(none|0)\b/, location)
        if (decl.prop === 'box-shadow') {
          assert.doesNotMatch(decl.value, /\b0\s+0\s+0\s+[1-9]|var\(--(?:focus-)?ring\)/, location)
        }
      })
    })
  }
})

test('desktop text selection is opt-in for content and disabled on nested controls', () => {
  const sheet = postcss.parse(readFileSync(new URL('app.css', src), 'utf8'))
  const rules = []
  sheet.walkDecls('user-select', decl => {
    if (decl.parent.selector !== 'body' && !decl.parent.selector.startsWith('.app ')) return
    assert.equal(decl.parent.nodes.find(node => node.prop === '-webkit-user-select')?.value, decl.value)
    rules.push([decl.parent.selector, decl.value])
  })
  assert.ok(rules.some(([selector, value]) => selector === 'body' && value === 'none'))
  for (const selector of ['input', 'textarea', '[contenteditable]', '.writing-preview', '.markdown-content', '.user-text', '.reply',
    '.workspace-error', '.ft-error', '.plugin-view-error', '.composer .error', '.thread > .error', '.inspector .error',
    '.empty-canvas .error', '.settings-view .error', '.sidebar-usage .status[role="alert"]', '.publish-url', '[data-selectable]']) {
    assert.ok(rules.some(([targets, value]) => value === 'text' && targets.includes(selector)), selector)
  }
  assert.ok(rules.some(([targets, value]) => value === 'none' && targets.includes('button') && targets.includes('code')))
})

test('global focus rule stays lower specificity and preserves active control styles', () => {
  const css = readFileSync(new URL('app.css', src), 'utf8')
  const match = css.match(/\.app :where\(button[^}]*:focus-visible:where\(:not\(([^)]+)\)\)/)
  assert.ok(match, 'global focus rule uses :where()')
  for (const excluded of ['.switch', '.send.ready', '.send.stop', '.direction-option[aria-pressed="true"]']) {
    assert.ok(match[1].includes(excluded), `excludes ${excluded}`)
  }
  assert.match(css, /input\[type="checkbox"\], input\[type="radio"\].*:focus-visible/)
  assert.match(css, /input\[type="range"\].*:focus-visible/)
  assert.match(css, /input\[type="color"\].*:focus-visible/)
  assert.match(css, /\.timeline, \.scroller.*\[tabindex="0"\]:focus-visible/)
})

test('overlay chat stays inside viewport and escape guards respect open popovers', () => {
  const app = readFileSync(new URL('App.svelte', src), 'utf8')
  const exportToast = readFileSync(new URL('lib/components/ExportToast.svelte', src), 'utf8')
  const followToast = readFileSync(new URL('lib/ai/FollowToast.svelte', src), 'utf8')
  const status = readFileSync(new URL('lib/components/Status.svelte', src), 'utf8')
  assert.match(app, /\.chat-sidebar\.overlay \{[^}]*max-inline-size: calc\(100% - var\(--rail-width, 0px\)\);/)
  assert.match(app, /@media \(max-width: 900px\) \{\s*\.chat-sidebar \{[^}]*max-inline-size: calc\(100% - var\(--rail-width, 0px\)\);/)
  assert.match(app, /event\.key === 'Escape' && voice\.active && !document\.querySelector\('dialog:modal, :popover-open'\)/)
  assert.match(exportToast, /dialog:modal, :popover-open/)
  assert.match(followToast, /dialog:modal, :popover-open/)
  assert.match(status, /\.studio-status :global\(\.document-view\) \{[^}]*padding-inline: 8px 26px;/)
})

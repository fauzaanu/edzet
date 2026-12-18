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
      rule.walkDecls(decl => {
        const location = file + ' ' + rule.selector
        if (decl.prop === 'outline') assert.match(decl.value, /^(none|0)\b/, location)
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
  for (const selector of ['input', 'textarea', '[contenteditable]', '.writing-preview', '.markdown-content', '.user-text', '.reply', '[data-selectable]']) {
    assert.ok(rules.some(([targets, value]) => value === 'text' && targets.includes(selector)), selector)
  }
  assert.ok(rules.some(([targets, value]) => value === 'none' && targets.includes('button') && targets.includes('code')))
})

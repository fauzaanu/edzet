import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import postcss from 'postcss'
import { colorToHex, syncNativeTheme, syncWinChrome, titleBarHeight, watchWinChrome } from '../src/lib/core/winChrome.ts'
import { overlayBounds } from '../src/lib/ui/overlayBounds.ts'
import { placeDock } from '../src/lib/components/floatable.ts'

test('Windows and the explicit preview reserve exactly one native caption row', () => {
  assert.equal(titleBarHeight('win32'), 32)
  assert.equal(titleBarHeight(undefined, '?detachedPanel=chat&edzetWinChrome=1'), 32)
  assert.equal(titleBarHeight('darwin', '?edzetWinChrome=1'), 32)
  for (const platform of ['darwin', 'linux', undefined]) {
    assert.equal(titleBarHeight(platform), 0)
    assert.equal(titleBarHeight(platform, '?edzetWinChrome=0'), 0)
  }
  const css = postcss.parse(readFileSync(new URL('../src/app.css', import.meta.url), 'utf8'))
  const heights = {}
  css.walkDecls('--win-titlebar-h', decl => { heights[decl.parent.selector] = decl.value })
  assert.deepEqual(heights, { ':root': '0px', '.app:has(> .win-titlebar)': titleBarHeight('win32') + 'px' })
})

test('resolved CSS colors become opaque, padded sRGB hex for the native overlay', () => {
  assert.equal(colorToHex('rgb(1, 5, 13)'), '#01050d')
  assert.equal(colorToHex('rgba(25, 27, 31, 1)'), '#191b1f')
  assert.equal(colorToHex('rgb(0 50% 100% / 1)'), '#0080ff')
  assert.equal(colorToHex(' #AbC123 '), '#abc123')
  assert.equal(colorToHex('color(srgb 0.1 0.5 1 / 0.7)'), '#1a80ff')
  assert.equal(colorToHex('color(srgb -0.01 .25 1.03)'), '#0040ff')
  assert.equal(colorToHex('color(srgb 1e-5 50% 0)'), '#008000')
  assert.equal(colorToHex('color(display-p3 1 0 0)'), undefined)
  assert.equal(colorToHex('var(--chrome)'), undefined)
  assert.equal(colorToHex('rgb(0, 0)'), undefined)
})

test('native theme follows the preference on every desktop platform and tolerates browser preview', () => {
  for (const platform of ['darwin', 'win32', 'linux']) {
    const calls = []
    const host = { platform, setThemeSource: async source => calls.push(source) }
    for (const theme of ['light', 'dark', 'system']) syncNativeTheme(theme, host)
    assert.deepEqual(calls, ['light', 'dark', 'system'], platform)
  }
  syncNativeTheme('dark')
  syncNativeTheme('light', { platform: 'darwin' })
})

test('only Windows receives transparent captions with resolved symbols, regardless of background', () => {
  const calls = []
  const bridge = {
    platform: 'win32',
    setWindowTitleBarOverlay: async payload => calls.push(payload),
    setThemeSource: async source => calls.push(source),
  }
  const light = { backgroundColor: 'rgb(247, 248, 250)', color: 'rgb(27, 29, 33)' }
  const dark = { backgroundColor: 'oklch(20% 0 0)', color: 'rgb(239, 241, 245)' }
  syncWinChrome(light, bridge)
  syncWinChrome(dark, bridge)
  syncWinChrome({ color: 'var(--ink)' }, bridge)
  for (const platform of ['darwin', 'linux']) syncWinChrome(dark, { ...bridge, platform })
  syncWinChrome(light, { platform: 'win32' })
  const lightOverlay = { color: '#00000000', symbolColor: '#1b1d21', height: 32 }
  const darkOverlay = { color: '#00000000', symbolColor: '#eff1f5', height: 32 }
  assert.deepEqual(calls, [lightOverlay, darkOverlay])
})

test('caption symbols follow boot, plugin overrides, scheme changes and teardown', () => {
  const calls = []
  const host = { platform: 'win32', setWindowTitleBarOverlay: async payload => calls.push(payload) }
  const head = new EventTarget()
  const scheme = new EventTarget()
  const app = {}
  const observed = new Map()
  let color = 'rgb(27, 29, 33)'
  let refresh, frame
  const view = {
    getComputedStyle: () => ({ color }),
    matchMedia: () => scheme,
    MutationObserver: class {
      constructor(callback) { refresh = callback }
      observe(target, options) { observed.set(target, options) }
      disconnect() { observed.clear() }
    },
    requestAnimationFrame(callback) {
      assert.equal(frame, undefined, 'only one pending frame')
      frame = () => { frame = undefined; callback() }
      return 1
    },
    cancelAnimationFrame() { frame = undefined },
  }
  const doc = { head, documentElement: {}, defaultView: view }
  const stop = watchWinChrome({ ownerDocument: doc, closest: () => app }, host)
  assert.equal(calls[0].symbolColor, '#1b1d21', 'sync before settings load')
  for (const target of [app, doc.documentElement]) {
    assert.deepEqual(observed.get(target).attributeFilter, ['data-theme', 'style'])
  }
  const styles = observed.get(head)
  assert.ok(styles.childList && styles.subtree && styles.characterData)
  assert.ok(styles.attributeFilter.includes('media'))

  color = 'rgb(239, 241, 245)'
  frame()
  assert.equal(calls.at(-1).symbolColor, '#eff1f5', 'scheme settled after mount')
  color = 'color(srgb 0.2 0.4 0.6)'
  refresh()
  assert.deepEqual(calls.at(-1), { color: '#00000000', symbolColor: '#336699', height: 32 })
  refresh()
  frame()
  assert.equal(calls.length, 3, 'unchanged computed colors skip duplicate IPC')
  color = '#abcdef'
  head.dispatchEvent(new Event('load'))
  assert.equal(calls.at(-1).symbolColor, '#abcdef', 'plugin stylesheet loaded')
  color = '#eff1f5'
  refresh()
  assert.equal(calls.at(-1).symbolColor, '#eff1f5', 'plugin removed')
  color = '#1b1d21'
  scheme.dispatchEvent(new Event('change'))
  assert.equal(calls.at(-1).symbolColor, '#1b1d21')
  stop()
  color = '#ffffff'
  head.dispatchEvent(new Event('load'))
  scheme.dispatchEvent(new Event('change'))
  assert.equal(observed.size, 0)
  assert.equal(frame, undefined)
  assert.equal(calls.length, 6)
})

test('drag, snap and native-view avoidance respect the caption inset', () => {
  const view = { width: 800, height: 600, top: titleBarHeight('win32') }
  const dock = { width: 160, height: 40 }
  assert.equal(placeDock(view, dock, [], { x: 320, y: 0 }).y, 32)
  assert.equal(placeDock(view, dock, [], { x: 320, y: 8 }, true).y, 44)
  const native = { left: 0, top: 72, right: 800, bottom: 600 }
  assert.equal(placeDock(view, dock, [native]).y, 32)
})

test('popover space excludes the caption without moving viewport-relative anchors', () => {
  const rect = { top: 360, bottom: 392 }
  assert.deepEqual(overlayBounds(rect, 480, 8, 6, 32), {
    above: 314, below: 74, aboveBottom: 126, belowTop: 398,
  })
  assert.deepEqual(overlayBounds(rect, 480, 8, 6, 0), {
    above: 346, below: 74, aboveBottom: 126, belowTop: 398,
  })
})

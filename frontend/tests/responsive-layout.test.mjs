// Headless checks for the chat sidebar layout rules: when chat overlays the
// workspace and how wide it may be on compact laptops.
// Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  BROWSER_COMFORT_MIN, CANVAS_COMFORT_MIN, CHAT_MIN_WIDTH, CHAT_OVERLAY_BREAKPOINT, CHAT_OVERLAY_MAX,
  clampChatWidth, maxChatWidth, shouldOverlayChat,
} from '../src/lib/ai/chatLayout.ts'

const FILES = 244
const FILES_OUTLINE = 468
const viewports = [900, 1024, 1080, 1204, 1280, 1408]
const dockSets = [0, FILES, FILES_OUTLINE]

test('constants match the layout contract', () => {
  assert.deepEqual([CHAT_MIN_WIDTH, CHAT_OVERLAY_BREAKPOINT, CANVAS_COMFORT_MIN, CHAT_OVERLAY_MAX], [300, 900, 460, 520])
})

test('chat overlays at or below the breakpoint whatever is docked', () => {
  for (const docks of dockSets) {
    assert.equal(shouldOverlayChat(900, docks), true)
    assert.equal(shouldOverlayChat(720, docks), true)
  }
  assert.equal(shouldOverlayChat(901, 0), false)
})

test('chat sits beside the workspace with no docks above the breakpoint', () => {
  for (const viewport of [1024, 1080, 1204, 1280, 1408]) assert.equal(shouldOverlayChat(viewport, 0), false)
})

test('chat overlays when docks leave the canvas less than a comfortable width', () => {
  const expected = {
    // viewport: [Files, Files + Outline]
    1024: [false, true],   // 1024 - 244 - 300 = 480; 1024 - 468 - 300 = 256
    1080: [false, true],   // Wails default: 536; 312
    1204: [false, true],   // MacBook Neo: 660; 436
    1280: [false, false],  // 736; 512
    1408: [false, false],  // 864; 640
  }
  for (const [viewport, [files, both]] of Object.entries(expected)) {
    assert.equal(shouldOverlayChat(Number(viewport), FILES), files, `${viewport} with Files`)
    assert.equal(shouldOverlayChat(Number(viewport), FILES_OUTLINE), both, `${viewport} with Files and Outline`)
  }
  // The edge: exactly a comfortable canvas stays docked, one pixel less overlays.
  assert.equal(shouldOverlayChat(FILES + CHAT_MIN_WIDTH + CANVAS_COMFORT_MIN, FILES), false)
  assert.equal(shouldOverlayChat(FILES + CHAT_MIN_WIDTH + CANVAS_COMFORT_MIN - 1, FILES), true)
})

test('docked chat leaves the docks and a comfortable canvas', () => {
  assert.equal(maxChatWidth(1204, 0, false), 744)
  assert.equal(maxChatWidth(1204, FILES, false), 500)
  assert.equal(maxChatWidth(1080, FILES, false), 376)
  assert.equal(maxChatWidth(1024, FILES, false), 320)
  assert.equal(maxChatWidth(1280, FILES_OUTLINE, false), 352)
  assert.equal(maxChatWidth(1408, FILES_OUTLINE, false), 480)
  // Never below the minimum chat width.
  assert.equal(maxChatWidth(1024, FILES_OUTLINE, false), CHAT_MIN_WIDTH)
})

test('overlay chat is capped and never wider than the window', () => {
  for (const viewport of viewports) assert.equal(maxChatWidth(viewport, 0, true), CHAT_OVERLAY_MAX)
  assert.equal(maxChatWidth(500, 0, true), 476)
  assert.equal(maxChatWidth(324, 0, true), 300)
  assert.equal(maxChatWidth(310, 0, true), 300)
  assert.equal(maxChatWidth(280, 0, true), 280)
})

test('persisted wide chat widths are clamped so the canvas keeps its room', () => {
  for (const viewport of viewports) {
    for (const docks of dockSets) {
      const overlay = shouldOverlayChat(viewport, docks)
      const reserved = overlay ? 0 : docks
      for (const requested of [600, 800]) {
        const width = clampChatWidth(requested, viewport, reserved, overlay)
        const label = `${requested}px chat at ${viewport} with ${docks}px docks`
        assert.ok(width >= CHAT_MIN_WIDTH, label)
        assert.ok(width <= requested, label)
        assert.ok(width <= viewport, label)
        if (overlay) assert.ok(width <= CHAT_OVERLAY_MAX, label)
        else assert.ok(viewport - docks - width >= CANVAS_COMFORT_MIN, `${label} keeps a comfortable canvas`)
      }
    }
  }
})

test('clampChatWidth on the named laptops', () => {
  // MacBook Neo with Files: a persisted 600px or 800px chat shrinks to 500px.
  assert.equal(clampChatWidth(600, 1204, FILES, false), 500)
  assert.equal(clampChatWidth(800, 1204, FILES, false), 500)
  // MacBook Neo with Files and Outline: chat overlays at its cap.
  assert.equal(clampChatWidth(800, 1204, 0, true), 520)
  // Wails default window with no docks.
  assert.equal(clampChatWidth(600, 1080, 0, false), 600)
  assert.equal(clampChatWidth(800, 1080, 0, false), 620)
  // A fitting width is kept, a too-small one is raised to the minimum.
  assert.equal(clampChatWidth(400, 1408, FILES_OUTLINE, false), 400)
  assert.equal(clampChatWidth(120, 1280, FILES, false), CHAT_MIN_WIDTH)
  // A window narrower than the minimum chat width gets the whole window.
  assert.equal(clampChatWidth(400, 280, 0, true), 280)
})

test('browser leaves room for the page without shrinking chat below its minimum', () => {
  const chat = (width, docks) => clampChatWidth(400, width, docks, false, BROWSER_COMFORT_MIN)
  assert.equal(chat(1080, 40), 360)
  assert.equal(chat(920, 40), CHAT_MIN_WIDTH)
  assert.equal(chat(1510, FILES + 40), 400)
})

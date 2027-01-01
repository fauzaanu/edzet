// Headless Playwright interactive E2E test for Edzet Canvas manual editing:
// Text/Note in-place creation & typing (English + Dhivehi), double-click re-editing,
// Backspace/Escape/Cmd+Enter handling, inline formatting bar, multi-line auto-grow,
// shape/frame/connector editing, pen drawing, drag-move, resize, pan/zoom, delete,
// Undo/Redo, toolbar focus hygiene, and context menu creation.
//
// Run from frontend with playwright-core on NODE_PATH:
//   NODE_PATH=... node --test tests/canvasEditing.mjs
// Optional: EDZET_CANVAS_SCREENSHOTS=../agentdocs/_verify_canvas_fix
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const { chromium } = createRequire(import.meta.url)('playwright-core')

async function startEditing(t) {
  const server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'node_modules/.vite-canvas-editing'),
    logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve(root, 'src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve(root, '..')] } },
    plugins: [
      svelte(),
      {
        name: 'canvas-editing-fixture',
        enforce: 'pre',
        resolveId(id) {
          if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return '\0canvas-edit-cap'
          if (id === '/tests/CanvasEditingHarness.svelte') return '\0canvas-edit-harness.svelte'
          if (id === '/tests/canvas-wave-main.js') return '\0canvas-wave-main'
          if (id === '/tests/canvas-editing-main.js') return '\0canvas-edit-main'
        },
        load(id) {
          if (id === '\0canvas-edit-cap') {
            return `
              export class RuntimeError extends Error { constructor(m) { super(m); this.name = 'RuntimeError' } }
              export const coreReady = Promise.resolve()
              export const hasCoreSession = () => true
              export const callGo = (service, method, args) => window.__canvasTestCall(service, method, args)
              export const connectEvents = async ({ onMessage }) => {
                window.__emitWorkspace = data => onMessage(JSON.stringify({ type: 'event', name: 'workspace:changed', data }))
                return { send() {}, close() {} }
              }
            `
          }
          if (id === '\0canvas-edit-harness.svelte') {
            return `
              <script>
                import { Tooltip } from 'bits-ui'
                import SendToCanvasModal from '/src/lib/canvas/SendToCanvasModal.svelte'
                import CanvasWorkspace from '/src/lib/canvas/CanvasWorkspace.svelte'
                const props = $props()
              </script>
              <Tooltip.Provider>
                <CanvasWorkspace bind:this={window.__ws} {...props} />
                <SendToCanvasModal onopencanvas={() => {}} />
              </Tooltip.Provider>
            `
          }
          if (id === '\0canvas-wave-main') {
            return `
              import { mount } from 'svelte'
              import '/src/app.css'
              import '/src/lib/ui/controls.css'
              import Harness from '/tests/CanvasExportHarness.svelte'
              document.body.innerHTML = ''
              mount(Harness, { target: document.body })
            `
          }
          if (id === '\0canvas-edit-main') {
            return `
              import { mount } from 'svelte'
              import '/src/app.css'
              import '/src/lib/ui/controls.css'
              import Harness from '/tests/CanvasEditingHarness.svelte'
              import Masthead from '/src/lib/components/Masthead.svelte'
              import ContextMenu from '/src/lib/components/ContextMenu.svelte'
              import { layout } from '/src/lib/stores/layout.svelte.ts'
              import { browserStore } from '/src/lib/stores/browser.svelte.ts'
              import { sendToCanvas } from '/src/lib/canvas/sendToCanvas.svelte.ts'
              import { studio } from '/src/lib/stores/workspace.svelte.ts'
              import { canvasRail } from '/src/lib/canvas/canvasRail.svelte.ts'

              let savedVersion = 1
              let storedScene = {
                version: 1,
                meta: { background: 'dots', gridSize: 24 },
                objects: [
                  {
                    id: 'frame-1',
                    type: 'frame',
                    title: 'Planning',
                    x: 820,
                    y: 120,
                    width: 280,
                    height: 220,
                    dir: 'auto',
                  },
                  {
                    id: 'note-1',
                    type: 'note',
                    x: 80,
                    y: 120,
                    width: 220,
                    height: 168,
                    text: 'Existing note',
                    dir: 'auto',
                    style: { noteColor: 'yellow', fontSize: 15 },
                  },
                ],
              }

              if (window.__boardObjects) {
                storedScene.objects = window.__boardObjects
                window.__rail = canvasRail
                window.__send = sendToCanvas
                studio.documents = [{ kind: 'canvas', id: 'target', title: 'Research notes' }]
                browserStore.tabs = [{ id: 'tab', title: 'Diving log', url: 'https://example.org/lagoon' }]
                browserStore.saveTabScreenshotToVault = () => new Promise(resolve => {
                  window.__finishSnapshot = () => resolve({ assetPath: 'assets/lagoon.png' })
                })
              }
              window.__saveCount = 0
              window.__getScene = () => structuredClone(storedScene)
              window.__canvasTestCall = async (_service, method, args) => {
                if (method === 'FlushCanvas') {
                  window.__flushCount = (window.__flushCount ?? 0) + 1
                  if (window.__noFlush) throw new ReferenceError('Unknown method')
                  if (window.__diskError) throw new Error(window.__diskError)
                  return
                }
                if (method === 'ImportJSONCanvas') {
                  window.__importRaw = args.at(-1)
                  throw new Error('Test import stopped')
                }
                if (method === 'ApplyCanvasOps') window.__applied = true
                if (method === 'GetCanvas') {
                  if (args[0] === 'target') await new Promise(resolve => { window.__resumeTarget = resolve })
                  return {
                    id: args[0],
                    projectId: 'proj-1',
                    folderId: null,
                    title: 'Manual Canvas Test',
                    version: savedVersion,
                    updatedAt: '2026-12-30T00:00:00Z',
                    scene: structuredClone(storedScene),
                    rawBody: '',
                    readOnly: false,
                    readOnlyReason: '',
                    corrupt: false,
                    errorMessage: '',
                    flushError: window.__diskError,
                  }
                }
                if (method === 'ResolveCardPreview') return window.__previews?.[args[1].id] ?? { status: 'ok', cardKind: 'url' }
                if (method === 'SaveCanvas') {
                  if (window.__delayConflict) {
                    window.__delayConflict = false
                    await new Promise(resolve => { window.__rejectSave = resolve })
                    throw new Error('Conflict', { cause: { code: 'conflict' } })
                  }
                  savedVersion++
                  window.__saveCount++
                  storedScene = structuredClone(args[2])
                  return { id: args[0], version: savedVersion, flushError: window.__diskError, updatedAt: '2026-12-30T00:00:01Z' }
                }
                return []
              }

              layout.show('files', true)

              const app = document.createElement('div')
              app.className = 'app'
              app.setAttribute('data-theme', 'light')
              app.style.colorScheme = 'light'
              app.style.width = '100vw'
              app.style.height = '100vh'
              app.style.display = 'flex'
              app.style.flexDirection = 'row'
              document.body.innerHTML = ''
              document.body.appendChild(app)

              const railHost = document.createElement('div')
              railHost.style.display = 'flex'
              railHost.style.flex = 'none'
              railHost.style.height = '100%'
              app.appendChild(railHost)

              const canvasHost = document.createElement('div')
              canvasHost.style.flex = '1 1 auto'
              canvasHost.style.minWidth = '0'
              canvasHost.style.height = '100%'
              canvasHost.style.display = 'flex'
              app.appendChild(canvasHost)

              mount(Masthead, {
                target: railHost,
                props: {
                  toolWidth: 40,
                  active: false,
                  canvas: true,
                  studioView: null,
                  studioViewTitle: '',
                  onopen: () => {},
                  onreview: () => {},
                  onexported: () => {},
                },
              })

              mount(Harness, {
                target: canvasHost,
                props: {
                  documentId: 'canvas-edit-1',
                  title: 'Manual Canvas Test',
                  vaultPath: '/test-vault',
                },
              })
              mount(ContextMenu, { target: app })
            `
          }
        },
        transformIndexHtml: (html, ctx) => html.replace('/src/main.ts', ctx.originalUrl?.includes('wave=') ? '/tests/canvas-wave-main.js' : '/tests/canvas-editing-main.js'),
      },
    ],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port

  const browser = await chromium.launch({
    headless: true,
    executablePath: process.env.EDZET_TEST_CHROMIUM,
  })
  t.after(() => browser.close())

  return { browser, origin }
}

test('Canvas manual editing: in-place text, notes, shapes, frames, drawing, move/resize, undo/redo', async (t) => {
  const { browser, origin } = await startEditing(t)
  const shotDir = process.env.EDZET_CANVAS_SCREENSHOTS ? resolve(process.env.EDZET_CANVAS_SCREENSHOTS) : ''
  if (shotDir) mkdirSync(shotDir, { recursive: true })
  const saveShot = async (page, name) => {
    if (!shotDir) return
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(80)
    await page.screenshot({ path: resolve(shotDir, name), animations: 'disabled' })
  }

  const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce' })
  page.setDefaultTimeout(8000)
  const pageErrors = []
  page.on('pageerror', (err) => pageErrors.push(err.message))
  await page.route('**/*', (route) => (route.request().url().startsWith(origin + '/') ? route.continue() : route.abort()))

  await page.goto(origin, { timeout: 30000 })
  await page.waitForSelector('.canvas-surface')
  await page.waitForTimeout(200)

  const stage = page.locator('[aria-label="Infinite canvas viewport"]')
  const stageBox = await stage.boundingBox()
  assert.ok(stageBox && stageBox.width > 600 && stageBox.height > 400)
  // Verify zero floating pill toolbar inside canvas surface; Canvas tools live in the left contextual rail.
  assert.equal(await page.locator('.canvas-workspace .toolbar-stack, .canvas-workspace .tool-pill').count(), 0)
  assert.equal(await page.locator('header.masthead[data-rail-context="canvas"]').count(), 1)

  // 1. Click Text tool (T), click stage, verify inline editor receives and KEEPS focus immediately
  const textBtn = page.getByRole('button', { name: 'Text tool' })
  await textBtn.click()
  assert.equal(await textBtn.getAttribute('aria-pressed'), 'true')

  await page.mouse.click(stageBox.x + 380, stageBox.y + 180)
  const inlineEditor = page.locator('.inline-editor')
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(80)

  const focusInfo = await page.evaluate(() => {
    const ed = document.querySelector('.inline-editor')
    const cs = ed ? getComputedStyle(ed) : null
    return {
      isActive: document.activeElement === ed,
      tag: ed?.tagName,
      userSelect: cs?.userSelect,
      zIndex: cs?.zIndex,
    }
  })
  assert.equal(focusInfo.isActive, true, 'Text tool click must keep focus on inline textarea')
  assert.equal(focusInfo.tag, 'TEXTAREA')
  assert.equal(focusInfo.userSelect, 'text')

  // Type English + Dhivehi directly without extra clicks
  await page.keyboard.type('Hello Canvas ދިވެހި')
  await page.waitForTimeout(60)
  const typedState = await page.evaluate(() => {
    const ed = document.querySelector('.inline-editor')
    const node = document.querySelector('[data-object-type="text"]')
    return {
      value: ed?.value,
      lang: ed?.getAttribute('lang'),
      isActive: document.activeElement === ed,
      nodeHeight: node ? Math.round(node.getBoundingClientRect().height) : 0,
    }
  })
  assert.equal(typedState.value, 'Hello Canvas ދިވެހި')
  assert.equal(typedState.lang, 'dv')
  assert.equal(typedState.isActive, true)
  assert.ok(typedState.nodeHeight <= 64, `Single-line text height must not runaway-grow (got ${typedState.nodeHeight})`)

  await saveShot(page, '01-inline-text-editing.png')

  // Commit with Cmd/Ctrl+Enter
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })

  const textNode = page.locator('[data-object-type="text"]').first()
  assert.equal((await textNode.textContent())?.trim(), 'Hello Canvas ދިވެހި')

  // 2. Double-click the text object to re-enter edit mode; press Backspace + type
  //    Verify Backspace edits characters rather than deleting the canvas object!
  const textBox = await textNode.boundingBox()
  await page.mouse.dblclick(textBox.x + textBox.width / 2, textBox.y + textBox.height / 2)
  await inlineEditor.waitFor({ state: 'visible' })
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('.inline-editor')), true)

  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Backspace')
  await page.keyboard.press('Backspace')
  await page.keyboard.type('ބަސް!')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })

  assert.equal(await page.locator('[data-object-type="text"]').count(), 1, 'Backspace while editing must NOT delete the text object')
  assert.equal((await textNode.textContent())?.trim(), 'Hello Canvas ދިވެބަސް!')

  // Verify Escape cancels an edit without mutating the object
  await page.mouse.dblclick(textBox.x + textBox.width / 2, textBox.y + textBox.height / 2)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.keyboard.type('DISCARDED')
  await page.keyboard.press('Escape')
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal((await textNode.textContent())?.trim(), 'Hello Canvas ދިވެބަސް!')

  // 3. Create a Sticky Note via 'n' shortcut, type in-place, use Bold formatting button
  await page.keyboard.press('n')
  await page.mouse.click(stageBox.x + 560, stageBox.y + 420)
  await inlineEditor.waitFor({ state: 'visible' })
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('.inline-editor')), true, 'Note tool click must focus inline editor immediately')
  await page.keyboard.type('Key milestone')
  await page.keyboard.press('Meta+a')
  await page.getByRole('button', { name: 'Bold' }).click()
  assert.equal(await page.evaluate(() => document.querySelector('.inline-editor')?.value), '**Key milestone**')
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('.inline-editor')), true, 'Format bar button must preserve textarea focus')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(await page.locator('.canvas-rich-node.kind-note strong', { hasText: 'Key milestone' }).count(), 1)

  // 4. Edit existing Frame title via single-line editor & check min-block-size/height sizing
  await page.mouse.dblclick(stageBox.x + 860, stageBox.y + 106)
  await inlineEditor.waitFor({ state: 'visible' })
  const singleStyle = await page.evaluate(() => {
    const ed = document.querySelector('.inline-editor')
    const cs = ed ? getComputedStyle(ed) : null
    return {
      tag: ed?.tagName,
      isActive: document.activeElement === ed,
      minBlockSize: cs?.minBlockSize,
      height: Math.round(ed?.getBoundingClientRect().height ?? 0),
    }
  })
  assert.equal(singleStyle.tag, 'INPUT')
  assert.equal(singleStyle.isActive, true)
  assert.equal(singleStyle.minBlockSize, '0px')
  assert.ok(singleStyle.height <= 26, `Frame singleline editor height should match style (got ${singleStyle.height})`)
  await page.keyboard.type('Roadmap')
  await page.keyboard.press('Enter')
  await inlineEditor.waitFor({ state: 'detached' })

  // 5. Draw a Shape, then double-click to edit its label in-place
  await page.getByRole('button', { name: 'Shape tool' }).click()
  await page.mouse.move(stageBox.x + 120, stageBox.y + 380)
  await page.mouse.down()
  await page.mouse.move(stageBox.x + 300, stageBox.y + 460, { steps: 5 })
  await page.mouse.up()
  await page.waitForTimeout(80)
  await page.mouse.dblclick(stageBox.x + 210, stageBox.y + 420)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.keyboard.type('Review Step')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })

  // 6. Draw a freehand Pen stroke
  const countBeforePen = await page.locator('.count-label').textContent()
  await page.getByRole('button', { name: 'Pen tool' }).click()
  await page.mouse.move(stageBox.x + 120, stageBox.y + 540)
  await page.mouse.down()
  await page.mouse.move(stageBox.x + 220, stageBox.y + 580, { steps: 5 })
  await page.mouse.move(stageBox.x + 320, stageBox.y + 530, { steps: 5 })
  await page.mouse.up()
  await page.waitForTimeout(80)
  const countAfterPen = await page.locator('.count-label').textContent()
  assert.notEqual(countAfterPen?.trim(), countBeforePen?.trim(), 'Pen stroke should add a stroke object')

  // 7. Drag-move the existing note, then resize it via handle
  await page.getByRole('button', { name: 'Select tool' }).click()
  const note1 = page.locator('[data-object-id="note-1"]')
  const noteBefore = await note1.boundingBox()
  await page.mouse.move(noteBefore.x + 60, noteBefore.y + 50)
  await page.mouse.down()
  await page.mouse.move(noteBefore.x + 140, noteBefore.y + 90, { steps: 5 })
  await page.mouse.up()
  await page.waitForTimeout(80)
  const noteAfterMove = await note1.boundingBox()
  assert.ok(Math.abs(noteAfterMove.x - (noteBefore.x + 80)) <= 4, 'Note should move by dragged delta X')
  assert.ok(Math.abs(noteAfterMove.y - (noteBefore.y + 40)) <= 4, 'Note should move by dragged delta Y')

  // Resize east handle
  const eHandle = await page.evaluate((rightX) => {
    const els = [...document.querySelectorAll('.resize-handle')]
    for (const el of els) {
      const r = el.getBoundingClientRect()
      if (el.style.cursor === 'ew-resize' && r.x > rightX - 20) {
        return { x: r.x + r.width / 2, y: r.y + r.height / 2 }
      }
    }
    return null
  }, noteAfterMove.x + noteAfterMove.width)
  assert.ok(eHandle, 'East resize handle should be visible for selected note')
  await page.mouse.move(eHandle.x, eHandle.y)
  await page.mouse.down()
  await page.mouse.move(eHandle.x + 60, eHandle.y, { steps: 4 })
  await page.mouse.up()
  await page.waitForTimeout(80)
  const noteAfterResize = await note1.boundingBox()
  assert.ok(noteAfterResize.width >= noteAfterMove.width + 50, 'Note width should increase after resize')

  // 8. Select & Delete object when NOT editing, then Undo / Redo
  await note1.click()
  await page.keyboard.press('Backspace')
  await page.waitForTimeout(80)
  assert.equal(await page.locator('[data-object-id="note-1"]').count(), 0, 'Backspace when NOT editing should delete selected object')

  await page.keyboard.press('Meta+z')
  await page.waitForTimeout(80)
  assert.equal(await page.locator('[data-object-id="note-1"]').count(), 1, 'Cmd+Z should restore deleted object')

  await page.keyboard.press('Meta+Shift+z')
  await page.waitForTimeout(80)
  assert.equal(await page.locator('[data-object-id="note-1"]').count(), 0, 'Cmd+Shift+Z should redo deletion')

  await page.keyboard.press('Meta+z')
  await page.waitForTimeout(80)
  assert.equal(await page.locator('[data-object-id="note-1"]').count(), 1, 'Second Cmd+Z should restore note-1')

  // 9. Context menu Add text
  await page.mouse.click(stageBox.x + 860, stageBox.y + 440, { button: 'right' })
  await page.getByRole('menuitem', { name: 'Add text' }).click()
  await inlineEditor.waitFor({ state: 'visible' })
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('.inline-editor')), true)
  await page.keyboard.type('Context note')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })

  // 9b. Delayed human-pause tests (>1000ms past 550ms autosave timer)
  // (a) Keyboard 't' -> click canvas -> wait 1100ms -> still mounted & focused -> type -> commit
  await page.mouse.click(stageBox.x + 60, stageBox.y + 620)
  await page.waitForTimeout(80)
  await page.keyboard.press('t')
  assert.equal(await textBtn.getAttribute('aria-pressed'), 'true')
  const savesBeforeDelayedKeyT = await page.evaluate(() => window.__saveCount)
  await page.mouse.click(stageBox.x + 420, stageBox.y + 610)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(1100)
  const delayedKeyTState = await page.evaluate(() => {
    const ed = document.querySelector('textarea.inline-editor')
    return {
      mounted: Boolean(ed),
      visible: Boolean(ed && ed.getBoundingClientRect().height > 0),
      isActive: document.activeElement === ed,
      saveCount: window.__saveCount,
    }
  })
  assert.equal(delayedKeyTState.mounted, true, 'Keyboard T inline editor must remain mounted past 550ms autosave window')
  assert.equal(delayedKeyTState.visible, true, 'Keyboard T inline editor must remain visible past 550ms autosave window')
  assert.equal(delayedKeyTState.isActive, true, 'Keyboard T inline editor must stay focused past 550ms autosave window')
  assert.equal(delayedKeyTState.saveCount, savesBeforeDelayedKeyT, 'Autosave must defer while inline text editor is active')
  await page.keyboard.type('Delayed text after autosave window')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(
    await page.locator('[data-object-type="text"]', { hasText: 'Delayed text after autosave window' }).count(),
    1,
    'Delayed keyboard T text must commit cleanly',
  )

  // (b) Toolbar T button -> click canvas -> wait 1100ms -> still mounted & focused -> type -> click outside to commit
  await textBtn.click()
  assert.equal(await textBtn.getAttribute('aria-pressed'), 'true')
  await page.mouse.click(stageBox.x + 420, stageBox.y + 670)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(1100)
  const delayedToolbarTState = await page.evaluate(() => {
    const ed = document.querySelector('textarea.inline-editor')
    return {
      mounted: Boolean(ed),
      isActive: document.activeElement === ed,
    }
  })
  assert.equal(delayedToolbarTState.mounted, true, 'Toolbar T inline editor must remain mounted past 550ms autosave window')
  assert.equal(delayedToolbarTState.isActive, true, 'Toolbar T inline editor must remain focused past 550ms autosave window')
  await page.keyboard.type('Toolbar T text')
  await saveShot(page, '01b-delayed-inline-text.png')
  // Click empty canvas outside the inline editor to commit
  await page.mouse.click(stageBox.x + 60, stageBox.y + 680)
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(
    await page.locator('[data-object-type="text"]', { hasText: 'Toolbar T text' }).count(),
    1,
    'Delayed toolbar T text must commit on outside click',
  )

  // (c) Toolbar N (Sticky note) button -> click canvas -> wait 1100ms -> type -> pause 800ms mid-sentence -> continue typing -> commit
  const noteBtn = page.getByRole('button', { name: 'Sticky note tool' })
  await noteBtn.click()
  assert.equal(await noteBtn.getAttribute('aria-pressed'), 'true')
  await page.mouse.click(stageBox.x + 960, stageBox.y + 600)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(1100)
  assert.equal(
    await page.evaluate(() => document.activeElement === document.querySelector('textarea.inline-editor')),
    true,
    'Sticky note inline editor must remain focused past 550ms autosave window',
  )
  await page.keyboard.type('Delayed note')
  await page.waitForTimeout(800)
  assert.equal(
    await page.evaluate(() => document.activeElement === document.querySelector('textarea.inline-editor')),
    true,
    'Sticky note inline editor must never kick user out during an 800ms mid-sentence pause',
  )
  await page.keyboard.type(' continued')
  await page.keyboard.press('Meta+Enter')
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(
    await page.locator('.canvas-rich-node.kind-note', { hasText: 'Delayed note continued' }).count(),
    1,
    'Sticky note text typed across pauses must persist intact',
  )

  // (d) Empty new text box: clicking outside still cancels/removes it, and Escape still cancels/removes it
  const textCountBeforeEmptyCancel = await page.locator('[data-object-type="text"]').count()
  await textBtn.click()
  await page.mouse.click(stageBox.x + 700, stageBox.y + 670)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(700)
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('textarea.inline-editor')), true)
  await page.mouse.click(stageBox.x + 60, stageBox.y + 680)
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(
    await page.locator('[data-object-type="text"]').count(),
    textCountBeforeEmptyCancel,
    'Clicking outside an empty new text box must still cancel/remove it',
  )

  await page.keyboard.press('t')
  await page.mouse.click(stageBox.x + 700, stageBox.y + 670)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(700)
  await page.keyboard.press('Escape')
  await inlineEditor.waitFor({ state: 'detached' })
  assert.equal(
    await page.locator('[data-object-type="text"]').count(),
    textCountBeforeEmptyCancel,
    'Pressing Escape on an empty new text box must still cancel/remove it',
  )

  // (e) Empty new sticky note committed without typing still triggers deferred autosave
  await page.waitForTimeout(750)
  const savesBeforeEmptyNote = await page.evaluate(() => window.__saveCount)
  await noteBtn.click()
  await page.mouse.click(stageBox.x + 1120, stageBox.y + 620)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.waitForTimeout(700)
  await page.mouse.click(stageBox.x + 60, stageBox.y + 680)
  await inlineEditor.waitFor({ state: 'detached' })
  await page.waitForFunction(
    (prev) => window.__saveCount > prev,
    savesBeforeEmptyNote,
    { timeout: 3000 },
  )

  // (f) Explicit flush() while actively inline-editing commits & saves immediately
  await page.keyboard.press('t')
  await page.mouse.click(stageBox.x + 700, stageBox.y + 680)
  await inlineEditor.waitFor({ state: 'visible' })
  await page.keyboard.type('Flushed inline text')
  const flushOk = await page.evaluate(() => window.__ws.flush())
  assert.equal(flushOk, true, 'Explicit flush() must succeed')
  await inlineEditor.waitFor({ state: 'detached' })
  const afterFlush = await page.evaluate(() => window.__getScene())
  assert.ok(
    afterFlush.objects.some((o) => o.type === 'text' && o.text === 'Flushed inline text'),
    'Explicit flush() must commit and save active inline edits',
  )

  // 10. Wait for autosave flush and verify persisted scene contains our edits
  await page.waitForFunction(() => window.__saveCount > 0, null, { timeout: 4000 })
  await page.waitForTimeout(700)
  const saved = await page.evaluate(() => window.__getScene())
  assert.ok(saved.objects.some((o) => o.type === 'text' && o.text === 'Hello Canvas ދިވެބަސް!'), 'Edited English+Dhivehi text must persist')
  assert.ok(saved.objects.some((o) => o.type === 'text' && o.text === 'Context note'), 'Context menu text must persist')
  assert.ok(saved.objects.some((o) => o.type === 'text' && o.text === 'Delayed text after autosave window'), 'Delayed keyboard T text must persist')
  assert.ok(saved.objects.some((o) => o.type === 'text' && o.text === 'Toolbar T text'), 'Delayed toolbar T text must persist')
  assert.ok(saved.objects.some((o) => o.type === 'text' && o.text === 'Flushed inline text'), 'Explicitly flushed text must persist')
  assert.ok(saved.objects.some((o) => o.type === 'note' && o.text === '**Key milestone**'), 'Formatted sticky note must persist')
  assert.ok(saved.objects.some((o) => o.type === 'note' && o.text === 'Delayed note continued'), 'Delayed sticky note must persist')
  assert.ok(saved.objects.some((o) => o.type === 'shape' && o.label === 'Review Step'), 'Shape label must persist')
  assert.ok(saved.objects.some((o) => o.type === 'frame' && o.title === 'Roadmap'), 'Frame title must persist')
  assert.ok(saved.objects.some(o => o.type === 'stroke' && o.style?.strokeColor === 'auto'), 'Default ink stays semantic on disk')

  // 11. Panning (Space-pan) & Zooming (Cmd+wheel)
  await page.mouse.click(stageBox.x + 40, stageBox.y + 500)
  await page.keyboard.down('Space')
  assert.match(await stage.getAttribute('class') ?? '', /cursor-grab/)
  await page.keyboard.up('Space')

  const zoomBefore = (await page.locator('.strip-zoom-btn').textContent())?.trim()
  await page.mouse.move(stageBox.x + 600, stageBox.y + 400)
  await page.evaluate(() => {
    const el = document.querySelector('[aria-label="Infinite canvas viewport"]')
    el?.dispatchEvent(new WheelEvent('wheel', { deltaY: -120, ctrlKey: true, clientX: 600, clientY: 400, bubbles: true, cancelable: true }))
  })
  await page.waitForTimeout(80)
  const zoomAfter = (await page.locator('.strip-zoom-btn').textContent())?.trim()
  assert.notEqual(zoomAfter, zoomBefore, 'Zooming should update zoom percentage')
  await page.locator('.strip-zoom-btn').click() // reset to 100%
  await page.waitForTimeout(80)
  assert.equal((await page.locator('.strip-zoom-btn').textContent())?.trim(), '100%')

  await saveShot(page, '02-canvas-committed-light.png')

  // Dark theme visual verification
  await page.evaluate(() => {
    const app = document.querySelector('.app')
    app?.setAttribute('data-theme', 'dark')
    if (app instanceof HTMLElement) app.style.colorScheme = 'dark'
  })
  await saveShot(page, '03-canvas-dark.png')

  assert.deepEqual(pageErrors, [], 'No uncaught page errors during Canvas manual editing')
  await page.close()
})

test('Canvas rapid gestures with delayed SaveCanvas and listedVersion echoes', async (t) => {
  const server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'node_modules/.vite-canvas-rapid-drag'),
    logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve(root, 'src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false, fs: { allow: [resolve(root, '..')] } },
    plugins: [
      svelte(),
      {
        name: 'canvas-rapid-drag-fixture',
        enforce: 'pre',
        resolveId(id) {
          if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return '\0canvas-drag-cap'
          if (id === '/tests/canvas-drag-main.js') return '\0canvas-drag-main'
          if (id === '/tests/CanvasDragHarness.svelte') return '\0canvas-drag-harness.svelte'
        },
        load(id) {
          if (id === '\0canvas-drag-cap') {
            return `
              export class RuntimeError extends Error { constructor(m) { super(m); this.name = 'RuntimeError' } }
              export const coreReady = Promise.resolve()
              export const hasCoreSession = () => true
              export const callGo = (service, method, args) => window.__canvasTestCall(service, method, args)
              export const connectEvents = async () => ({ send() {}, close() {} })
            `
          }
          if (id === '\0canvas-drag-harness.svelte') {
            return `
              <script lang="ts">
                import CanvasWorkspace from '/src/lib/canvas/CanvasWorkspace.svelte'
                let listedVersion = $state<number>(1)
                let wsRef = $state<any>(null)
                ;(window as any).__setListedVersion = (v: number) => { listedVersion = v }
                ;(window as any).__getListedVersion = () => listedVersion
                ;(window as any).__flushWs = () => wsRef?.flush?.()
              </script>
              <CanvasWorkspace
                bind:this={wsRef}
                documentId="canvas-rapid-1"
                title="Rapid Drag Stress"
                {listedVersion}
                vaultPath="/test-vault"
              />
            `
          }
          if (id === '\0canvas-drag-main') {
            return `
              import { mount } from 'svelte'
              import '/src/app.css'
              import '/src/lib/ui/controls.css'
              import Harness from '/tests/CanvasDragHarness.svelte'

              let savedVersion = 1
              let storedScene = {
                version: 1,
                meta: { background: 'dots', gridSize: 24 },
                objects: [
                  {
                    id: 'note-1',
                    type: 'note',
                    x: 80,
                    y: 120,
                    width: 220,
                    height: 140,
                    text: 'Rapid drag note',
                    dir: 'auto',
                    style: { noteColor: 'yellow', fontSize: 15 },
                  },
                ],
              }

              if (location.search === '?pen') {
                storedScene.objects = [
                  { id: 'image', type: 'card', cardKind: 'media', asset: 'capture.svg', x: 120, y: 128, width: 410, height: 290 },
                  { id: 'note-1', type: 'note', text: 'Review complete', x: 621, y: 128, width: 240, height: 220 },
                ]
              }
              if (location.search === '?recording') {
                storedScene.objects = [
                  { id: 'image', type: 'card', cardKind: 'media', asset: 'capture.svg', x: 102, y: 195, width: 865, height: 542 },
                  { id: 'note-1', type: 'note', text: '', x: 563, y: 44, width: 165, height: 126 },
                  { id: 'text', type: 'text', text: 'asdasd', x: 670, y: 74, width: 150, height: 40 },
                  { id: 'shape', type: 'shape', shape: 'rect', x: 990, y: 92, width: 110, height: 72 },
                ]
              }

              window.__saveCount = 0
              window.__getCanvasCount = 0
              window.__saveDelayMs = 220
              window.__getCanvasDelayMs = 40
              window.__getScene = () => structuredClone(storedScene)
              window.__getServerVersion = () => savedVersion
              window.__injectExternalEdit = (extraText) => {
                savedVersion++
                storedScene = {
                  ...storedScene,
                  objects: [
                    ...storedScene.objects,
                    {
                      id: 'ai-external-' + savedVersion,
                      type: 'note',
                      x: 520,
                      y: 120,
                      width: 200,
                      height: 120,
                      text: extraText,
                      dir: 'auto',
                      style: { noteColor: 'blue', fontSize: 15 },
                    },
                  ],
                }
                window.__setListedVersion(savedVersion)
              }

              const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
              window.__canvasTestCall = async (_service, method, args) => {
                if (method === 'ResolveCardPreview') {
                  return { status: 'ok', cardKind: 'media', media: { mediaKind: 'image', mediaUrl: '/edzet-media/capture.svg' } }
                }
                if (method === 'GetCanvas') {
                  window.__getCanvasCount++
                  const snapVer = savedVersion
                  const snapScene = structuredClone(storedScene)
                  if (window.__getCanvasDelayMs > 0) await sleep(window.__getCanvasDelayMs)
                  return {
                    id: args[0],
                    projectId: 'proj-1',
                    folderId: null,
                    title: 'Rapid Drag Stress',
                    version: snapVer,
                    updatedAt: '2026-12-30T00:00:00Z',
                    scene: snapScene,
                    rawBody: '',
                    readOnly: false,
                    readOnlyReason: '',
                    corrupt: false,
                    errorMessage: '',
                  }
                }
                if (method === 'SaveCanvas') {
                  const expectedVer = args[1]
                  const incomingScene = structuredClone(args[2])
                  if (expectedVer !== savedVersion) {
                    const err = new Error('conflict')
                    err.code = 'conflict'
                    throw err
                  }
                  const nextVer = savedVersion + 1
                  // Simulate workspace:changed arriving over WebSocket BEFORE HTTP SaveCanvas resolves!
                  setTimeout(() => {
                    window.__setListedVersion(nextVer)
                  }, Math.floor(window.__saveDelayMs / 2))
                  setTimeout(() => window.__setListedVersion(nextVer), 450)
                  await sleep(window.__saveDelayMs)
                  savedVersion = nextVer
                  window.__saveCount++
                  storedScene = incomingScene
                  return { id: args[0], version: savedVersion, updatedAt: '2026-12-30T00:00:01Z' }
                }
                return []
              }

              const app = document.createElement('div')
              app.className = 'app'
              app.setAttribute('data-theme', 'light')
              app.style.colorScheme = 'light'
              app.style.width = '100vw'
              app.style.height = '100vh'
              app.style.display = 'flex'
              document.body.innerHTML = ''
              document.body.appendChild(app)

              mount(Harness, { target: app })
            `
          }
        },
        transformIndexHtml: (html) => html.replace('/src/main.ts', '/tests/canvas-drag-main.js'),
      },
    ],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port

  const browser = await chromium.launch({
    headless: true,
    executablePath: process.env.EDZET_TEST_CHROMIUM,
  })
  t.after(() => browser.close())

  const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce' })
  page.setDefaultTimeout(8000)
  const pageErrors = []
  page.on('pageerror', (err) => pageErrors.push(err.message))
  await page.route('**/*', (route) => (route.request().url().startsWith(origin + '/') ? route.continue() : route.abort()))

  await page.goto(origin, { timeout: 30000 })
  await page.waitForSelector('[data-object-id="note-1"]')
  await page.waitForTimeout(150)

  const note = page.locator('[data-object-id="note-1"]')
  const startBox = await note.boundingBox()
  assert.ok(startBox, 'Initial note-1 must be visible')

  const dragNote = async (dx, dy, midDragEchoVersion) => {
    const box = await note.boundingBox()
    assert.ok(box)
    const cx = box.x + box.width / 2
    const cy = box.y + box.height / 2
    await page.mouse.move(cx, cy)
    await page.mouse.down()
    await page.mouse.move(cx + dx / 2, cy + dy / 2, { steps: 3 })
    if (midDragEchoVersion !== undefined) {
      // Inject a delayed/spurious listedVersion watcher echo RIGHT IN THE MIDDLE of the drag!
      await page.evaluate((v) => window.__setListedVersion(v), midDragEchoVersion)
      await page.waitForTimeout(30)
    }
    await page.mouse.move(cx + dx, cy + dy, { steps: 3 })
    await page.mouse.up()
  }

  // Move 1: (+90, +40), then wait 250ms (right into the delayed SaveCanvas window)
  await dragNote(90, 40)
  await page.waitForTimeout(250)
  const afterMove1 = await note.boundingBox()
  assert.ok(
    Math.abs(afterMove1.x - (startBox.x + 90)) <= 4 && Math.abs(afterMove1.y - (startBox.y + 40)) <= 4,
    `Move 1 snapped back! got (${afterMove1.x}, ${afterMove1.y}), want (${startBox.x + 90}, ${startBox.y + 40})`,
  )

  // Move 2: (+110, +50) with a mid-drag listedVersion echo, then wait 400ms
  await dragNote(110, 50, 2)
  await page.waitForTimeout(400)
  const afterMove2 = await note.boundingBox()
  assert.ok(
    Math.abs(afterMove2.x - (startBox.x + 200)) <= 6 && Math.abs(afterMove2.y - (startBox.y + 90)) <= 6,
    `Move 2 snapped back! got (${afterMove2.x}, ${afterMove2.y}), want (${startBox.x + 200}, ${startBox.y + 90})`,
  )

  // Move 3: (+80, -30) with another mid-drag echo while SaveCanvas from Move 2 may still be settling
  await dragNote(80, -30, 3)

  // Wait for all debounced + delayed saves to settle completely
  await page.waitForTimeout(900)

  const afterMove3 = await note.boundingBox()
  const expectedX = startBox.x + 280
  const expectedY = startBox.y + 60
  assert.ok(
    Math.abs(afterMove3.x - expectedX) <= 6 && Math.abs(afterMove3.y - expectedY) <= 6,
    `Move 3 snapped back! got (${afterMove3.x}, ${afterMove3.y}), want (${expectedX}, ${expectedY})`,
  )

  // Verify backend received the exact Move 3 coordinates and zero conflict banner appeared
  const persisted = await page.evaluate(() => ({
    scene: window.__getScene(),
    saveCount: window.__saveCount,
    getCanvasCount: window.__getCanvasCount,
    conflictBanner: document.querySelectorAll('.workspace-banner.warning[role="alert"]').length,
  }))
  const persistedNote = persisted.scene.objects.find((o) => o.id === 'note-1')
  assert.ok(persistedNote, 'note-1 must exist in persisted scene')
  assert.ok(
    Math.abs(persistedNote.x - (80 + 280)) <= 6 && Math.abs(persistedNote.y - (120 + 60)) <= 6,
    `Persisted scene mismatch: got (${persistedNote.x}, ${persistedNote.y}), want (360, 180)`,
  )
  assert.equal(persisted.getCanvasCount, 1, 'Delayed own SaveCanvas + mid-drag echoes must trigger ZERO spurious GetCanvas reloads')
  assert.equal(persisted.conflictBanner, 0, 'Own delayed saves must never trigger conflict state')

  // Verify a genuine external edit while idle DOES reload cleanly
  await page.evaluate(() => window.__injectExternalEdit('Live AI note'))
  await page.locator('.canvas-rich-node.kind-note', { hasText: 'Live AI note' }).waitFor({ state: 'visible' })
  const noteAfterExternal = await note.boundingBox()
  assert.ok(
    Math.abs(noteAfterExternal.x - expectedX) <= 6 && Math.abs(noteAfterExternal.y - expectedY) <= 6,
    'Genuine external reload must preserve our persisted Move 3 coordinates',
  )

  await page.route('**/edzet-media/capture.svg', route => route.fulfill({
    contentType: 'image/svg+xml',
    body: '<svg xmlns="http://www.w3.org/2000/svg" width="865" height="542"><rect width="100%" height="100%" fill="#212529"/><text x="150" y="80" fill="white">Conservation Brief</text></svg>',
  }))
  // Keep real mouse capture and release, but withhold the last move sample
  // from the app to exercise hosts that only deliver that point on pointerup.
  await page.addInitScript(() => {
    window.addEventListener('pointerdown', e => { window.__pointer = e.pointerId }, true)
    window.addEventListener('pointerup', e => {
      if (window.__skipUp) {
        window.__skipUp = false
        e.stopImmediatePropagation()
      }
    }, true)
    window.addEventListener('pointermove', e => {
      if (window.__skipMove) {
        window.__skipMove = false
        e.stopImmediatePropagation()
      }
    }, true)
  })
  const shot = async name => {
    if (!process.env.EDZET_CANVAS_SCREENSHOTS) return
    const dir = resolve(process.env.EDZET_CANVAS_SCREENSHOTS)
    mkdirSync(dir, { recursive: true })
    await page.screenshot({ path: resolve(dir, name + '.png') })
  }

  await t.test('Pen keeps strokes through capture loss, outside release and rapid autosaves', async () => {
    await page.goto(origin + '?pen')
    await page.setViewportSize({ width: 980, height: 580 })
    const stage = page.locator('.canvas-stage')
    await page.locator('[data-object-id="image"] img').waitFor()
    await note.waitFor()
    const box = await stage.boundingBox()
    await page.locator('.canvas-workspace').focus()
    await page.keyboard.press('p')
    await page.evaluate(async () => {
      const { canvasRail } = await import('/src/lib/canvas/canvasRail.svelte.ts')
      canvasRail.setPenColor('#3788ec')
    })
    const move = (x, y) => page.mouse.move(box.x + x, box.y + y)
    const start = async (x, y) => {
      await move(x, y)
      await page.mouse.down()
      assert.ok(await stage.evaluate(el => el.hasPointerCapture(window.__pointer)), 'Pen must capture even over overlays')
    }
    const release = () => stage.evaluate(el => el.releasePointerCapture(window.__pointer))
    const strokes = () => page.evaluate(() => window.__getScene().objects.filter(o => o.type === 'stroke'))
    const ends = stroke => [stroke.points[0], stroke.points.at(-1)].map(([x, y]) => [stroke.x + x, stroke.y + y])

    // Release real capture mid-stroke on the image, then just before up on the note.
    await start(225, 305)
    await move(275, 354)
    await release()
    await move(285, 353)
    await move(355, 258)
    await page.mouse.up()
    await start(666, 264)
    await move(710, 310)
    await move(720, 309)
    await move(794, 214)
    await release()
    await page.mouse.up()
    // Only the up event has the endpoint of this quick flick.
    await start(639, 165)
    await page.evaluate(() => { window.__skipMove = true })
    await move(757, 165)
    await page.mouse.up()
    assert.match(await page.locator('.count-label').textContent(), /5 objects/)
    await page.waitForFunction(() => window.__getScene().objects.length === 5)
    const saved = await strokes()
    assert.deepEqual(saved.map(ends), [
      [[225, 305], [355, 258]], [[666, 264], [794, 214]], [[639, 165], [757, 165]],
    ])
    assert.equal(saved[0].points.length, 4)
    await shot('canvas-pen-light')
    await page.evaluate(() => {
      const app = document.querySelector('.app')
      app.dataset.theme = 'dark'
      app.style.colorScheme = 'dark'
    })
    await page.waitForTimeout(150)
    await shot('canvas-pen-dark')
    await page.setViewportSize({ width: 1280, height: 800 })

    // Once capture is gone the footer receives both move and up outside the stage.
    const outside = Math.ceil((await stage.boundingBox()).height) + 6
    await page.locator('.status-strip').evaluate(el => {
      window.__outsideUps = 0
      el.addEventListener('pointerup', e => { e.stopPropagation(); window.__outsideUps++ })
    })
    for (const x of [380, 940]) {
      await start(x, 335)
      await move(x, 430)
      await release()
      await move(x + 30, outside)
      await page.mouse.up()
    }
    assert.equal(await page.evaluate(() => window.__outsideUps), 2)
    await page.waitForFunction(() => window.__getScene().objects.length === 7)
    const persisted = await strokes()
    assert.deepEqual(persisted.slice(0, 3), saved)
    assert.deepEqual(persisted.slice(3).map(ends), [
      [[380, 335], [410, outside]], [[940, 335], [970, outside]],
    ])

    // Withhold up from the workspace. A hover must commit the last pressed position.
    const missUp = async () => {
      await release()
      await page.evaluate(() => { window.__skipUp = true })
      await page.mouse.up()
    }
    await start(160, 482)
    await move(262, 520)
    await missUp()
    await move(1150, 80)
    assert.match(await page.locator('.count-label').textContent(), /8 objects/)
    await start(300, 510)
    await move(370, 570)
    await missUp()
    // The same pointer presses again without a hover between strokes.
    await page.mouse.down()
    await move(460, 520)
    await page.evaluate(() => window.dispatchEvent(new Event('blur')))
    assert.match(await page.locator('.count-label').textContent(), /10 objects/)
    await page.mouse.up()
    await start(480, 482)
    await page.evaluate(() => window.dispatchEvent(new PointerEvent('pointercancel', { pointerId: window.__pointer + 1 })))
    await move(540, 510)
    await page.evaluate(() => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: true })
      document.dispatchEvent(new Event('visibilitychange'))
      delete document.hidden
      document.dispatchEvent(new Event('visibilitychange'))
    })
    assert.match(await page.locator('.count-label').textContent(), /11 objects/)
    await page.mouse.up()
    for (const reason of ['Escape', 'pointercancel']) {
      await start(500, 520)
      await move(590, 600)
      if (reason === 'Escape') await page.keyboard.press(reason)
      else await page.evaluate(() => window.dispatchEvent(new PointerEvent('pointercancel', { pointerId: window.__pointer })))
      await page.mouse.up()
    }
    assert.equal(await page.evaluate(() => window.__flushWs()), true)
    assert.deepEqual((await strokes()).slice(5).map(ends), [
      [[160, 482], [262, 520]], [[300, 510], [370, 570]], [[370, 570], [460, 520]], [[480, 482], [540, 510]],
    ])
  })

  await t.test('Drawing tools pass through overlays and middle-button pan survives capture loss', async () => {
    await page.goto(origin + '?pen')
    const stage = page.locator('.canvas-stage')
    await page.locator('[data-object-id="image"] img').waitFor()
    await note.waitFor()
    await page.locator('.canvas-workspace').focus()
    const drag = async (x, y, dx, dy, button = 'left') => {
      await page.mouse.move(x, y)
      await page.mouse.down({ button })
      await page.mouse.move(x + dx / 2, y + dy / 2)
      await stage.evaluate(el => el.releasePointerCapture(window.__pointer))
      await page.mouse.move(x + dx, y + dy)
      await page.mouse.up({ button })
    }
    for (const key of ['p', 'e', 's', 'f', 'a']) {
      await page.keyboard.press(key)
      for (const [x, y] of [[240, 245], [688, 238]]) {
        const hitsSurface = await stage.evaluate((el, [x, y]) =>
          document.elementFromPoint(x, y) === el.querySelector('.canvas-surface'), [x, y])
        assert.ok(hitsSurface, key + ' must reach the stage through image and note overlays')
      }
      await drag(240, 245, 120, 80)
    }
    assert.equal(await page.evaluate(() => window.__flushWs()), true)
    const objects = await page.evaluate(() => window.__getScene().objects)
    assert.deepEqual(objects.map(o => o.type).sort(), ['card', 'connector', 'frame', 'note', 'shape'])
    const drawn = objects.filter(o => o.type === 'shape' || o.type === 'frame')
    assert.deepEqual(drawn.map(o => [o.width, o.height]), [[120, 80], [120, 80]])

    // Marquee the note, then resize using its lower-right grip.
    await page.keyboard.press('v')
    await drag(600, 105, 300, 280)
    assert.match(await page.locator('.count-label').textContent(), /1 selected/)
    const original = await note.boundingBox()
    await drag(original.x + original.width, original.y + original.height, 40, 30)
    const before = await note.boundingBox()
    assert.deepEqual([before.width - original.width, before.height - original.height], [40, 30])
    await drag(1000, 430, 75, 35, 'middle')
    const after = await note.boundingBox()
    assert.deepEqual([after.x - before.x, after.y - before.y], [75, 35])
    await drag(1075, 465, -75, -35, 'middle')
  })

  await t.test('Recorded note and screenshot flicks survive capture loss and a coalesced final pointer move', async () => {
    await page.goto(origin + '?recording')
    await note.waitFor()
    const card = page.locator('[data-object-id="image"]')
    await card.locator('img').waitFor()
    const stage = await page.locator('.canvas-stage').boundingBox()
    const checkPosition = async (node, x, y) => {
      const box = await node.boundingBox()
      assert.deepEqual([box.x, box.y], [stage.x + x, stage.y + y])
      const handle = await page.locator('.resize-handle').first().boundingBox()
      assert.deepEqual([handle.x + handle.width / 2, handle.y + handle.height / 2], [box.x, box.y])
    }
    const flick = async (node, x, y, loseCapture = false) => {
      const box = await node.boundingBox()
      const gripX = Math.floor(box.width / 2)
      const gripY = Math.min(115, Math.floor(box.height / 2))
      await page.mouse.move(box.x + gripX, box.y + gripY)
      await page.mouse.down()
      assert.ok(await node.evaluate(el => el.hasPointerCapture(window.__pointer)), 'Capture must start before movement')
      const endX = stage.x + x + gripX
      const endY = stage.y + y + gripY
      await page.mouse.move(endX - 12, endY + 4, { steps: 4 })
      if (loseCapture) {
        await checkPosition(node, x - 12, y + 4)
        if (node === note || node === card) await shot(node === note ? '04-note-dragging' : '05-card-dragging')
        await node.evaluate(el => el.releasePointerCapture(window.__pointer))
      } else {
        await page.evaluate(() => { window.__skipMove = true })
      }
      await page.mouse.move(endX, endY)
      await page.mouse.up()
      await checkPosition(node, x, y)
    }

    // The note is dragged left, then repeatedly right and left in the strip above the image.
    await flick(note, 278, 24, true)
    await shot('04-note-released')
    await page.waitForFunction(() => window.__saveCount || document.querySelector('.save-indicator').textContent.includes('Saving'))
    await flick(note, 228, 37)
    await flick(note, 464, 34, true)
    await flick(note, 520, 26)
    await flick(note, 272, 46)
    await flick(note, 12, 36)
    await flick(note, 478, 28)
    await flick(note, 165, 27, true)
    // Move the large image diagonally, re-grabbing at its new position on each release.
    await flick(card, -32, 278, true)
    await flick(card, 268, 160)
    await flick(card, 54, 252)
    await flick(card, 348, 52, true)
    await flick(card, 28, 260)
    await flick(card, -114, 399)
    await shot('05-card-released')
    await page.keyboard.press('Meta+z')
    await checkPosition(card, 28, 260)
    await page.keyboard.press('Meta+Shift+z')
    await checkPosition(card, -114, 399)
    await page.evaluate(() => window.__flushWs())
    await page.waitForTimeout(500)
    await checkPosition(card, -114, 399)
    assert.deepEqual(await page.evaluate(() => window.__getScene().objects.map(o => [o.id, o.x, o.y])), [
      ['image', -114, 399], ['note-1', 165, 27], ['text', 670, 74], ['shape', 990, 92],
    ])
    assert.equal(await page.evaluate(() => window.__getCanvasCount), 1)
    const status = page.locator('.save-indicator')
    assert.equal((await status.textContent()).trim(), 'Saved')

    // Explicit cancellation must still restore the preview after capture loss.
    await page.mouse.move(240, 80)
    await page.mouse.down()
    await page.mouse.move(430, 120, { steps: 3 })
    await note.evaluate(el => {
      el.releasePointerCapture(window.__pointer)
      el.dispatchEvent(new PointerEvent('pointercancel', { bubbles: true, pointerId: window.__pointer }))
    })
    await page.mouse.up()
    await checkPosition(note, 165, 27)
    assert.equal((await status.textContent()).trim(), 'Saved')

    // Hit the Canvas2D shape twice, then return to the second drag's origin.
    // Its no-op must neither swallow the first save nor add an undo step.
    await page.mouse.move(1040, 122)
    await page.mouse.down()
    await page.mouse.move(1110, 244)
    await page.mouse.up()
    await page.mouse.down()
    await page.mouse.move(900, 320)
    await page.locator('.canvas-stage').evaluate(el => el.releasePointerCapture(window.__pointer))
    await page.waitForTimeout(200)
    await shot('06-shape-dragging')
    await page.mouse.move(1110, 244)
    await page.mouse.up()
    await page.waitForFunction(() => window.__getScene().objects.find(o => o.id === 'shape').x === 1060)
    await page.keyboard.press('Meta+z')
    assert.equal(await page.evaluate(() => window.__flushWs()), true)
    assert.equal(await page.evaluate(() => window.__getScene().objects.find(o => o.id === 'shape').x), 990)
    await shot('07-shape-restored')

    // The same overlay path handles text on a narrow, dark board.
    await page.evaluate(() => {
      document.querySelector('.app').dataset.theme = 'dark'
      document.querySelector('.app').style.colorScheme = 'dark'
    })
    const text = page.locator('[data-object-id="text"]')
    await flick(text, 105, 210)
    await page.setViewportSize({ width: 500, height: 630 })
    await flick(text, 270, 250, true)
    await shot('08-text-narrow-dark')
    assert.equal(await page.evaluate(() => window.__flushWs()), true)
    assert.equal(await page.evaluate(() => window.__getScene().objects.find(o => o.id === 'text').x), 270)
  })

  assert.deepEqual(pageErrors, [], 'No uncaught page errors during rapid drag stress test')
  await page.close()
})

test('Canvas export and clipboard, lifecycle protection and docked save ownership', async t => {
  const { browser, origin } = await startEditing(t)
  const page = await browser.newPage({ viewport: { width: 1000, height: 670 }, reducedMotion: 'reduce' })
  const errors = []
  page.on('pageerror', error => { errors.push(error.message); console.error(error.message) })
  page.setDefaultTimeout(6000)
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  const main = page.locator('main .canvas-workspace')
  const dock = page.locator('.docked-file-panel .canvas-workspace')
  const button = (name, host = page) => host.getByRole('button', { name, exact: true })
  async function load(name, state = 'ready') {
    await page.goto(origin + '/?wave=' + name, { timeout: 30000 })
    await page.waitForSelector('main [data-lifecycle="' + state + '"]')
  }
  const paste = async (kind = 'objects') => page.evaluate(kind => {
    const data = new DataTransfer()
    if (kind === 'image') data.items.add(new File(['image'], 'pasted.png', { type: 'image/png' }))
    else data.setData('text/plain', window.wave.text)
    document.activeElement.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: data }))
  }, kind)

  await t.test('Selection stays closed, capture locks controls and all formats expose both file actions', async () => {
    await load('export')
    await main.focus()
    await page.keyboard.press('Control+a')
    await page.getByRole('radio', { name: 'Selection (4)' }).click()
    await main.focus()
    await page.keyboard.press('Escape')
    await page.getByText('Select objects or choose Whole canvas to export.').waitFor()
    assert.ok(await button('Export PDF').isDisabled())
    await page.getByRole('radio', { name: 'Whole canvas' }).click()
    await page.locator('.format-card', { hasText: 'PNG' }).click()
    await button('Export PNG').click()
    assert.ok(await page.locator('.format-card input').first().isDisabled())
    await page.locator('.toast').waitFor()
    const path = '/Users/demo/Downloads/Research plan.png'
    for (const host of [page.locator('.banner.success'), page.locator('.toast')]) {
      await host.getByText(path, { exact: true }).waitFor()
      await button('Open', host).click()
      await button('Show in Finder', host).click()
    }
    assert.deepEqual(await page.evaluate(() => window.wave.launches), [
      ['OpenExportedFile', path], ['RevealExportedFile', path],
      ['OpenExportedFile', path], ['RevealExportedFile', path],
    ])
    if (process.env.EDZET_CANVAS_SHOWCASE) {
      const shots = []
      for (const dark of [false, true]) {
        if (dark) await page.evaluate(() => window.wave.dark())
        await page.waitForFunction(() => document.querySelector('.preview-img:not(.is-refreshing)')?.naturalWidth > 0)
        await page.evaluate(() => document.fonts.ready)
        shots.push((await page.screenshot({ animations: 'disabled' })).toString('base64'))
      }
      const showcase = await browser.newPage({ viewport: { width: 1000, height: 1340 } })
      await showcase.setContent('<body style="margin:0">' + shots.map(data => '<img style="display:block" src="data:image/png;base64,' + data + '">').join(''))
      await showcase.screenshot({ path: process.env.EDZET_CANVAS_SHOWCASE })
      await showcase.close()
    }
    for (const ext of ['pdf', 'canvas']) {
      await button('Done').click()
      await button('Export', main).click()
      if (ext === 'canvas') {
        await button('Need JSON Canvas (.canvas)?').click()
        await button('Export .canvas').click()
      } else await button('Export PDF').click()
      await page.locator('.toast').getByText(path.replace(/png$/, ext)).waitFor()
      await button('Show in Finder', page.locator('.banner.success')).waitFor()
    }
    assert.deepEqual(await page.evaluate(() => window.wave.exports), [['png', 'iVBORw0K'], ['pdf', '/9j/4AAQ'], ['canvas', true]])
  })

  await t.test('PNG shortcut, menu, native bridge and web clipboard fallback', async () => {
    await load('export')
    await button('Copy as PNG', page.locator('aside')).click()
    await page.getByText('Copied board as PNG', { exact: true }).waitFor()
    await main.focus()
    await page.keyboard.press('Control+a')
    await page.keyboard.press('Control+Shift+c')
    await page.getByText('Copied 4 objects as PNG').waitFor()
    assert.ok(await page.evaluate(() => window.wave.images.length === 2 && window.wave.images.every(url => url.startsWith('data:image/png;base64,'))))
    await page.evaluate(() => {
      delete window.__edzetElectron.writeClipboardImage
      Object.defineProperty(navigator, 'clipboard', { value: { write: async ([item]) => { window.wave.blob = await item.getType('image/png') } } })
    })
    await main.click({ button: 'right', position: { x: 46, y: 40 } })
    await page.locator('.context-menu').getByText('Copy as PNG').click()
    await page.waitForFunction(() => window.wave.blob?.type === 'image/png' && window.wave.blob.size > 0)
  })

  await t.test('Inactive JSON Canvas export asks before accepting loss', async () => {
    await load('tree')
    for (const action of ['Cancel', 'Export .canvas']) {
      await page.getByText('Other canvas').click({ button: 'right' })
      await page.locator('.context-menu').getByText('Export', { exact: true }).hover()
      await page.getByText('Export JSON Canvas (.canvas)').click()
      await page.locator('dialog').getByText('Notes will be converted to text.').waitFor()
      assert.deepEqual(await page.evaluate(() => window.wave.exports), [])
      await button(action, page.locator('dialog')).click()
      await page.locator('dialog').waitFor({ state: 'detached' })
    }
    await page.locator('.toast').getByText('/Users/demo/Downloads/Research plan.canvas').waitFor()
    assert.deepEqual(await page.evaluate(() => window.wave.exports), [['canvas', true]])
  })

  await t.test('Detached export asks the live board to flush and refuses a failed save', async () => {
    await load('detached')
    await button('Export PDF').waitFor()
    await main.focus()
    await page.keyboard.press('Control+a')
    await page.evaluate(() => { window.wave.failSave = true })
    await page.keyboard.press('ArrowRight')
    await button('Export PDF').click()
    await page.getByText('Save the board before exporting.').waitFor()
    assert.deepEqual(await page.evaluate(() => window.wave.exports), [])
    await page.evaluate(() => { window.wave.failSave = false })
    await button('Export PDF').click()
    await page.locator('.toast').waitFor()
    assert.equal(await page.evaluate(() => window.wave.docs.main.scene.objects[0].x), 56)
  })

  await t.test('Standalone export waits for its save and presents inline open and reveal', async () => {
    await load('standalone')
    await main.focus()
    await page.keyboard.press('Control+a')
    await page.evaluate(() => { window.wave.failSave = true })
    await page.keyboard.press('ArrowRight')
    await button('Export', main).click()
    await main.getByText('Write failed').waitFor()
    assert.equal(await page.locator('dialog').count(), 0)
    await page.evaluate(() => { window.wave.failSave = false })
    await button('Export', main).click()
    await button('Export PDF').click()
    await button('Show in Finder', page.locator('dialog')).waitFor()
    await button('Open', page.locator('dialog')).waitFor()
    await button('Done').click()
    await page.locator('.toast').getByText('/Users/demo/Downloads/Research plan.pdf').waitFor()
  })

  await t.test('A 200k board preview paints the far DOM note and both Canvas2D corners', async () => {
    await load('huge')
    const sample = await page.evaluate(async () => {
      const { captureCanvasSnapshot } = await import('/src/lib/canvas/exportSnapshot.ts')
      const square = (id, x, y) => ({ type: 'shape', shape: 'rectangle', id, x, y, width: 10000, height: 10000, style: { fillColor: '#ff0000' } })
      const scene = {
        version: 1, meta: { background: 'dots' },
        objects: [square('left', 0, 0), square('right', 190000, 190000),
          { type: 'note', id: 'far', x: 160000, y: 140000, width: 20000, height: 20000, text: 'Test', style: { noteColor: 'yellow' } }],
      }
      const snap = await captureCanvasSnapshot({ scene, canvasId: 'main', scope: 'all', maxDimensionPx: 720, theme: 'light', format: 'png' })
      const img = new Image()
      img.src = snap.dataUrl
      await img.decode()
      const ctx = new OffscreenCanvas(720, 720).getContext('2d')
      ctx.drawImage(img, 0, 0)
      return [[18,18], [702,702], [610,540]].map(([x,y]) => [...ctx.getImageData(x,y,1,1).data])
    })
    assert.deepEqual(sample[0], [255, 0, 0, 255])
    assert.deepEqual(sample[1], sample[0])
    assert.ok(sample[2][0] > sample[2][2] + 20, 'DOM note is present at the same scale')
  })

  await t.test('Object and image paste belong only to the focused board, cut awaits clipboard success', async () => {
    await load('docked')
    await dock.waitFor()
    await main.focus()
    await page.keyboard.press('Control+a')
    await page.keyboard.press('Control+c')
    await page.waitForFunction(() => !!window.wave.text)
    assert.equal(await page.evaluate(() => JSON.parse(window.wave.text).type), 'edzet-canvas/v1')
    await dock.focus()
    await paste()
    await page.keyboard.press('Control+s')
    await page.waitForFunction(() => window.wave.docs.dock.scene.objects.length === 8)
    const copies = await page.evaluate(() => window.wave.docs.dock.scene.objects.slice(4))
    assert.equal(copies[1].frameId, copies[0].id)
    assert.equal(copies[3].from.objectId, copies[1].id)
    assert.equal(copies[3].to.objectId, copies[2].id)
    await page.evaluate(() => { window.wave.refuseCopy = true })
    await page.keyboard.press('Control+x')
    await dock.getByText('Could not copy the selected objects.').waitFor()
    assert.match(await dock.locator('.count-label').textContent(), /8 objects/)
    await page.evaluate(() => { window.wave.refuseCopy = false })
    await page.keyboard.press('Control+x')
    await page.waitForFunction(() => window.wave.docs.dock.scene.objects.length === 4)
    await paste('image')
    await page.waitForFunction(() => window.wave.docs.dock.scene.objects.length === 5)
    await page.evaluate(() => document.activeElement.blur())
    await paste('image')
    await paste()
    assert.equal(await page.evaluate(() => window.wave.imports), 1)
    assert.ok(await page.evaluate(() => window.wave.saves.every(id => id === 'dock')))
  })

  await t.test('Docked close and move await active edits and block on failed saves', async () => {
    for (const action of ['close', 'left']) {
      await load('docked')
      await dock.waitFor()
      await dock.focus()
      await page.keyboard.press('Control+a')
      await page.keyboard.press('Delete')
      if (action === 'close') {
        await page.evaluate(() => { window.wave.failSave = true })
        await button('Close Research plan').click()
        await dock.getByText('Save failed').waitFor()
        assert.deepEqual(await page.evaluate(() => window.wave.moves), [])
        await page.evaluate(() => { window.wave.failSave = false })
        await button('Close Research plan').click()
      } else {
        await button('File panel layout').click()
        await page.getByRole('menuitem', { name: 'Move Left' }).click()
      }
      await dock.waitFor({ state: 'detached' })
      assert.deepEqual(await page.evaluate(() => window.wave.moves), [[action, 0]])
    }
  })

  await t.test('Loading and corrupt boards reject mutation, save and export, raw recovery and reload work', async () => {
    for (const name of ['loading', 'invalid']) {
      await load(name, name === 'loading' ? 'loading' : 'failed')
      await main.focus()
      await page.keyboard.press('n')
      await page.mouse.click(80, 180)
      assert.equal(await page.evaluate(() => window.wave.flush()), false)
      assert.ok(await button('Export', main).isDisabled())
      if (name === 'invalid') {
        await main.getByText(/Editing is paused to protect the file on disk/).waitFor()
        await button('Raw').click()
        assert.equal(await page.locator('dialog textarea').inputValue(), 'Original board contents')
        await page.keyboard.press('Escape')
        await page.evaluate(() => { window.wave.invalid = false })
        await button('Reload').click()
      } else await page.evaluate(() => window.wave.release())
      await page.waitForSelector('main [data-lifecycle="ready"]')
      assert.deepEqual(await page.evaluate(() => window.wave.saves), [])
      await main.getByText('4 objects').waitFor()
    }
  })

  await t.test('Flush settles an active gesture and conflict failures retain the edited board', async () => {
    await load('conflict')
    await main.focus()
    await page.keyboard.press('p')
    await page.mouse.move(70, 410)
    await page.mouse.down()
    await page.mouse.move(220, 485, { steps: 3 })
    assert.equal(await page.evaluate(() => window.wave.flush()), true)
    await page.mouse.up()
    assert.equal(await page.evaluate(() => window.wave.docs.main.scene.objects.length), 5)
    await page.evaluate(() => { window.wave.conflict = true })
    await page.keyboard.press('Control+a')
    await page.keyboard.press('Delete')
    assert.equal(await page.evaluate(() => window.wave.flush()), false)
    await page.evaluate(() => { window.wave.failGet = true })
    await button('Load newer version').click()
    await main.getByText(/Editing is paused/).waitFor()
    await page.evaluate(() => { Object.assign(window.wave, { failGet: false, conflict: false, failSave: true }) })
    await button('Keep my edits').click()
    await main.getByText('Write failed', { exact: true }).waitFor()
    assert.equal(await page.evaluate(() => window.wave.flush()), false)
    await page.evaluate(() => { window.wave.failSave = false })
    await button('Keep my edits').click()
    await page.waitForFunction(() => window.wave.docs.main.scene.objects.length === 0)
    await main.getByText('Saved', { exact: true }).waitFor()
  })
  assert.deepEqual(errors, [])
})

test('Canvas Wave 2 interactions, locks, draft conflicts and disk recovery', async t => {
  const { browser, origin } = await startEditing(t)
  const page = await browser.newPage({ viewport: { width: 1020, height: 590 }, reducedMotion: 'reduce' })
  page.setDefaultTimeout(6000)
  const errors = []
  page.on('pageerror', e => { errors.push(e.message); console.error(e.message, e.stack) })
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  await page.addInitScript(() => {
    window.__boardObjects = [
      { type: 'text', id: 'title', x: 58, y: 38, width: 550, height: 54, dir: 'ltr',
        text: 'Island field notes', style: { fontSize: 32, fontFamily: 'serif' } },
      { type: 'note', id: 'english', x: 60, y: 130, width: 200, height: 140, dir: 'ltr',
        text: 'Fieldwork\n\nMap the reef and record the tide.', style: { noteColor: 'blue' } },
      { type: 'note', id: 'thaana', x: 300, y: 130, width: 200, height: 140, dir: 'rtl',
        text: 'ދިވެހި', style: { noteColor: 'yellow' } },
      { type: 'frame', id: 'locked', x: 660, y: 130, width: 246, height: 175, locked: true, title: 'Reference' },
      { type: 'note', id: 'inside', x: 680, y: 170, width: 202, height: 108, frameId: 'locked',
        text: 'Survey area\n\nNorth lagoon', style: { noteColor: 'green' } },
      { type: 'card', cardKind: 'url', id: 'card', url: 'https://example.org/lagoon', title: 'Diving log',
        x: 660, y: 350, width: 246, height: 160 },
      { type: 'stroke', id: 'ink', x: 80, y: 440, width: 180, height: 30,
        points: [[0, 0, 0.5], [90, 30, 0.5], [180, 0, 0.5]], style: { strokeWidth: 4 } },
    ]
    window.__diskError = 'Disk full'
  })
  await page.goto(origin, { timeout: 30000 })
  await page.waitForSelector('[data-lifecycle="ready"]')
  const root = page.locator('.canvas-workspace')
  const editor = page.locator('.inline-editor')
  const retry = page.getByRole('button', { name: 'Retry Save', exact: true })
  const status = page.locator('.save-indicator')
  const stage = page.locator('[aria-label="Infinite canvas viewport"]')
  const box = await stage.boundingBox()
  const click = (x, y) => page.mouse.click(box.x + x, box.y + y)
  const selection = () => page.evaluate(() => window.__ws.exportState().selection)
  const press = key => page.keyboard.press(key)
  const focus = async () => { await root.focus() }
  const flush = () => page.evaluate(() => window.__ws.flush())
  const object = id => page.evaluate(id => window.__getScene().objects.find(o => o.id === id), id)
  const english = page.locator('[data-object-id="english"]')
  const thaana = page.locator('[data-object-id="thaana"]')

  await t.test('load and save responses keep the failure visible until recovery', async () => {
    await retry.waitFor()
    assert.match(await status.innerText(), /Save failed/)
    assert.equal(await flush(), false)
    assert.equal(await page.evaluate(() => window.__flushCount), 1)
    assert.equal(await page.evaluate(() => window.__saveCount), 0)
    assert.equal(await retry.isVisible(), true)
    await page.evaluate(() => { window.__diskError = '' })
    await retry.click()
    await status.getByText('Saved', { exact: true }).waitFor()
  })

  await t.test('single undo, empty Escape and explicit direction for text and notes', async () => {
    for (const key of ['t', 'n']) {
      await focus()
      await press(key)
      await click(385, 415)
      await editor.fill('Undo me')
      await press('Control+Enter')
      await focus()
      await press('Control+z')
      assert.equal(await page.getByText('Undo me').count(), 0)
      await press(key)
      await click(385, 415)
      await editor.waitFor()
      await press('Escape')
      await press('Control+Shift+z')
      await page.getByText('Undo me').waitFor()
      await press('Control+z')
      assert.equal(await flush(), true)
      assert.equal(await page.evaluate(() => window.__getScene().objects.length), 7)
    }
    for (const [id, direction, value] of [['title', 'ltr', 'Island field journal'], ['thaana', 'rtl', 'ރަށުގެ މަޢުލޫމާތު\n\nކަނޑުގެ ރީތިކަން']]) {
      await page.locator('[data-object-id="' + id + '"]').dblclick()
      assert.equal(await editor.getAttribute('dir'), direction)
      await editor.fill(value)
      await press('Control+Enter')
      assert.equal(await flush(), true)
      assert.equal((await object(id)).dir, direction)
    }
  })

  await t.test('locked child, card controls, app shortcuts and selection focus', async () => {
    await page.locator('[data-object-id="inside"]').click()
    await press('ArrowRight')
    assert.equal(await flush(), true)
    assert.equal((await object('inside')).x, 680)
    await english.click()
    const cardButton = page.locator('.canvas-card button').first()
    await cardButton.focus()
    for (const key of ['ArrowRight', 'Delete', 'Backspace', 'Tab']) {
      const accepted = await cardButton.evaluate((el, key) => el.dispatchEvent(new KeyboardEvent('keydown',
        { key, bubbles: true, cancelable: true })), key)
      assert.equal(accepted, true, key + ' must remain available to the card')
    }
    await focus()
    await press('Control+Shift+d')
    await press('Control+l')
    assert.equal(await flush(), true)
    assert.equal((await object('english')).x, 60)
    assert.ok(!(await object('english')).locked)
    await thaana.click({ modifiers: ['Shift'] })
    await thaana.click({ modifiers: ['Shift'] })
    assert.deepEqual(await selection(), ['english'])
    await press('Enter')
    assert.match(await editor.inputValue(), /Fieldwork/)
    await press('Escape')
    for (const key of ['v', 's', 'f']) {
      await press(key)
      await page.mouse.move(box.x + 540, box.y + 390)
      await page.mouse.down()
      await page.mouse.move(box.x + 600, box.y + 450)
      await press('Escape')
      await page.mouse.up()
      assert.deepEqual(await selection(), ['english'])
    }
    await press('v')
    await click(170, 470)
    assert.deepEqual(await selection(), ['ink'])
    await press('e')
    await click(170, 470)
    assert.deepEqual(await selection(), [])
    await press('v')
    assert.equal(await flush(), true)
    assert.equal(await object('ink'), undefined)
  })

  await t.test('editing the selection leaves creation defaults untouched', async () => {
    await english.click()
    await page.evaluate(() => window.__rail.setNoteColor('purple'))
    assert.equal(await flush(), true)
    assert.equal((await object('english')).style.noteColor, 'purple')
    assert.equal(await page.evaluate(() => window.__rail.noteColor), 'yellow')
    await page.evaluate(() => window.__ws.undo())
    await flush()
    assert.equal((await object('english')).style.noteColor, 'blue')
  })

  await t.test('group resize preserves offsets, ignores secondary grips and freezes camera', async () => {
    await english.click()
    for (const selector of ['.resize-handle', '.connector-anchor-handle']) {
      for (const button of [1, 2]) {
        await page.locator(selector).first().dispatchEvent('pointerdown', { pointerId: 81, button, buttons: 1 })
        await stage.dispatchEvent('pointermove', { pointerId: 81, buttons: 1, clientX: 530, clientY: 330 })
        await stage.dispatchEvent('pointerup', { pointerId: 81, buttons: 0, clientX: 530, clientY: 330 })
      }
    }
    await thaana.click({ modifiers: ['Shift'] })
    const handle = await page.locator('.resize-handle').nth(4).boundingBox()
    const x = handle.x + handle.width / 2
    const y = handle.y + handle.height / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    await stage.dispatchEvent('wheel', { ctrlKey: true, deltaY: -70, cancelable: true })
    await page.mouse.move(x + 110, y + 35, { steps: 4 })
    await page.mouse.up()
    assert.equal(await flush(), true)
    assert.equal((await object('english')).width, 250)
    assert.equal((await object('thaana')).x, 360)
    assert.equal((await object('thaana')).height, 175)
    assert.equal(await page.evaluate(() => window.__getScene().objects.length), 6)
    assert.deepEqual(await selection(), ['english', 'thaana'])
  })

  await t.test('background errors are board-scoped and Retry Save resubmits on older hosts', async () => {
    const fail = id => page.evaluate(id => window.__emitWorkspace({
      operation: 'canvas_flush_error', documentIds: [id], error: 'Disk full',
    }), id)
    await fail('other')
    assert.equal(await retry.count(), 0)
    await fail('canvas-edit-1')
    await retry.waitFor()
    assert.equal(await status.getAttribute('title'), 'Disk full')
    if (process.env.EDZET_CANVAS_INTERACTIONS_SHOT) {
      const images = []
      for (const theme of ['light', 'dark']) {
        await page.evaluate(async theme => {
          const app = document.querySelector('.app')
          app.dataset.theme = theme
          app.style.colorScheme = theme
          await document.fonts.ready
          await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
        }, theme)
        images.push((await page.screenshot({ animations: 'disabled' })).toString('base64'))
      }
      const pair = await browser.newPage({ viewport: { width: 1020, height: 1180 } })
      await pair.setContent('<body style="margin:0">' + images.map(data =>
        '<img style="display:block" src="data:image/png;base64,' + data + '">').join(''))
      await pair.screenshot({ path: process.env.EDZET_CANVAS_INTERACTIONS_SHOT })
      await pair.close()
    }
    await page.evaluate(() => { window.__noFlush = true })
    const saves = await page.evaluate(() => window.__saveCount)
    await retry.click()
    await status.getByText('Saved', { exact: true }).waitFor()
    assert.equal(await page.evaluate(() => window.__saveCount), saves + 1)
  })

  await t.test('snapshot completion during drag preserves both changes and card locks disable mutations', async () => {
    const card = page.locator('[data-object-id="card"]')
    await card.locator('.card-header').click()
    await card.locator('.snapshot-action').click()
    await page.waitForFunction(() => Boolean(window.__finishSnapshot))
    await page.mouse.move(box.x + 705, box.y + 365)
    await page.mouse.down()
    await page.mouse.move(box.x + 695, box.y + 365)
    await page.evaluate(() => window.__finishSnapshot())
    await page.mouse.move(box.x + 675, box.y + 365)
    await page.mouse.up()
    assert.equal(await flush(), true)
    assert.equal((await object('card')).x, 630)
    assert.equal((await object('card')).target.snapshotAsset, 'assets/lagoon.png')
    await page.evaluate(() => window.__ws.undo())
    await flush()
    assert.equal((await object('card')).x, 630)
    assert.equal((await object('card')).target?.snapshotAsset, undefined)
    await page.evaluate(() => window.__rail.toggleLock())
    await press('i')
    await page.locator('.inspector-panel').waitFor()
    assert.equal(await page.locator('.inspector-panel input').count(), 0)
    assert.equal(await card.locator('.snapshot-action').count(), 0)
    await press('Escape')
    await page.evaluate(() => window.__rail.toggleLock())
    await flush()
  })

  await t.test('conflict during a draft preserves focus, contents and the committed local edit', async () => {
    await english.click()
    await press('ArrowRight')
    await page.evaluate(() => { window.__delayConflict = true; void window.__ws.flush() })
    await page.waitForFunction(() => window.__rejectSave !== undefined)
    await thaana.dblclick()
    await editor.fill('Keep my draft')
    await page.evaluate(() => window.__rejectSave())
    await page.waitForFunction(() => !document.querySelector('.save-indicator').innerText.includes('Saving'))
    assert.equal(await editor.inputValue(), 'Keep my draft')
    assert.equal(await editor.evaluate(el => el === document.activeElement), true)
    await press('Control+Enter')
    await status.getByText('Conflict', { exact: true }).waitFor()
    await page.getByRole('button', { name: /Keep my edits/i }).click()
    await status.getByText('Saved', { exact: true }).waitFor()
    assert.equal((await object('thaana')).text, 'Keep my draft')
  })
  await t.test('late file reads cannot replace a newer import', async () => {
    await page.evaluate(() => window.__ws.openInsert('import'))
    const file = page.locator('dialog input[type="file"]')
    await file.waitFor({ state: 'attached' })
    await file.evaluate(el => {
      for (const name of ['First', 'Second']) {
        const data = new DataTransfer()
        const file = new File([name], name + '.canvas')
        if (name === 'First') file.text = () => new Promise(resolve => { window.__resumeRead = () => resolve(name) })
        data.items.add(file)
        el.files = data.files
        el.dispatchEvent(new Event('change', { bubbles: true }))
      }
    })
    const submit = page.getByRole('button', { name: 'Import .canvas', exact: true })
    await page.waitForFunction(() => !!window.__resumeRead)
    await page.evaluate(() => window.__resumeRead())
    await submit.click()
    await page.getByText('Test import stopped').waitFor()
    assert.equal(await page.evaluate(() => window.__importRaw), 'Second')
    await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  })

  await t.test('an old send cannot add the next selection to the previous board or dismiss its modal', async () => {
    await page.evaluate(() => window.__send.open([{ cardKind: 'document', title: 'First selection' }]))
    await page.getByRole('button', { name: 'Add to Canvas', exact: true }).click()
    await page.waitForFunction(() => !!window.__resumeTarget)
    await page.evaluate(() => {
      window.__send.close()
      window.__send.open([{ cardKind: 'document', title: 'Second selection' }])
      window.__resumeTarget()
    })
    await page.getByText('Second selection').waitFor()
    assert.ok(!await page.evaluate(() => window.__applied))
    assert.equal(await page.getByRole('button', { name: 'Add to Canvas', exact: true }).isEnabled(), true)
    await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  })
  assert.deepEqual(errors, [])
})

test('Canvas Wave 3 geometry, drag culling, semantic ink and SVG', async t => {
  const { browser, origin } = await startEditing(t)
  const page = await browser.newPage({ viewport: { width: 1140, height: 740 }, reducedMotion: 'reduce' })
  page.setDefaultTimeout(8000)
  const errors = []
  page.on('pageerror', error => { errors.push(error.message); console.error(error.message) })
  await page.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
  const paint = () => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  const button = name => page.getByRole('button', { name, exact: true })

  await t.test('DOM centers, intermediate pixels, topmost clicks and 500-object drag', async () => {
    await page.addInitScript(() => {
      // CDP updates devicePixelRatio and matches but omits the monitor change event.
      const match = window.matchMedia.bind(window)
      window.matchMedia = query => {
        const result = match(query)
        if (query.startsWith('(resolution:')) window.__resolution = result
        return result
      }
      const card = (id, x, y, rotation = 0) => ({
        type: 'card', cardKind: 'url', id, title: 'Reef map', url: 'https://example.org/',
        x, y, rotation, width: 320, height: 200,
      })
      window.__boardObjects = [
        card('a', 50, 80),
        { id: 'edge', type: 'connector', routing: 'straight', from: { x: 100, y: 200 }, to: { x: 615, y: 200 },
          x: 100, y: 200, width: 515, height: 1, style: { strokeWidth: 9, strokeColor: '#ff0055' } },
        card('b', 360, 80),
        { id: 'ink', type: 'stroke', x: 420, y: 232, width: 180, height: 1,
          points: [[0, 0, 0.5], [90, 0, 1], [180, 0, 0.5]], style: { strokeWidth: 8, strokeColor: 'auto' } },
        card('rotated', 680, 100, 90),
        ...Array.from({ length: 495 }, (_, i) => card('far' + i, 1600 + i * 36, 100)),
      ]
    })
    await page.goto(origin, { timeout: 30000 })
    await page.waitForSelector('[data-lifecycle="ready"]')
    const stage = page.locator('.canvas-stage')
    const box = await stage.boundingBox()
    const click = (x, y) => page.mouse.click(box.x + x, box.y + y)
    const selection = () => page.evaluate(() => window.__ws.exportState().selection)
    const card = page.locator('[data-object-id="rotated"]')
    await card.waitFor()
    await paint()
    const center = async zoom => {
      const bounds = await card.boundingBox()
      const x = bounds.x + bounds.width / 2 - box.x
      const y = bounds.y + bounds.height / 2 - box.y
      assert.ok(Math.abs(x - (box.width / 2 + (840 - box.width / 2) * zoom)) < 0.01, 'center X ' + x)
      assert.ok(Math.abs(y - (box.height / 2 + (200 - box.height / 2) * zoom)) < 0.01, 'center Y ' + y)
    }
    await center(1)
    const wheel = (deltaMode, deltaY) => stage.evaluate((el, init) => el.dispatchEvent(
      new WheelEvent('wheel', { ...init, bubbles: true, cancelable: true }),
    ), { deltaMode, deltaY })
    await wheel(1, 2)
    assert.equal((await card.boundingBox()).y, box.y + 40 - 32)
    await wheel(2, 0.125)
    assert.ok(Math.abs((await card.boundingBox()).y - (box.y + 8 - box.height / 8)) < 0.1)
    await button('Home camera').click()
    const cdp = await page.context().newCDPSession(page)
    for (const deviceScaleFactor of [2, 1]) {
      await cdp.send('Emulation.setDeviceMetricsOverride', { width: 1140, height: 740, mobile: false, deviceScaleFactor })
      await page.evaluate(() => {
        if (!window.__resolution.matches) window.__resolution.dispatchEvent(new Event('change'))
      })
      await page.waitForFunction(dpr => {
        const canvas = document.querySelector('.canvas-surface')
        return canvas.width === canvas.clientWidth * dpr
      }, deviceScaleFactor)
    }
    await cdp.detach()
    await button('Zoom in').click()
    await center(1.2)
    await button('Home camera').click()
    await paint()
    const pixels = await stage.screenshot({ animations: 'disabled' })
    const [front, back] = await page.evaluate(async data => {
      const img = new Image()
      img.src = 'data:image/png;base64,' + data
      await img.decode()
      const ctx = new OffscreenCanvas(img.width, img.height).getContext('2d')
      ctx.drawImage(img, 0, 0)
      return [205, 530].map(x => [...ctx.getImageData(x, 200, 1, 1).data])
    }, pixels.toString('base64'))
    assert.deepEqual(front, [255, 0, 85, 255])
    assert.notDeepEqual(back, front)
    const exported = await page.evaluate(async () => {
      const { captureCanvasSnapshot, computeExportBounds } = await import('/src/lib/canvas/exportSnapshot.ts')
      const scene = window.__getScene()
      scene.objects = scene.objects.slice(0, 3)
      const { paddedBounds } = computeExportBounds(scene, 'all')
      const snap = await captureCanvasSnapshot({ scene, canvasId: 'canvas-edit-1', scope: 'all', theme: 'light', format: 'png', scale: 1 })
      const img = new Image()
      img.src = snap.dataUrl
      await img.decode()
      const ctx = new OffscreenCanvas(img.width, img.height).getContext('2d')
      ctx.drawImage(img, 0, 0)
      return [205, 530].map(x => [...ctx.getImageData(x - paddedBounds.x, 200 - paddedBounds.y, 1, 1).data])
    })
    assert.deepEqual(exported[0], front)
    assert.notDeepEqual(exported[1], front)
    await click(205, 200)
    assert.deepEqual(await selection(), ['edge'])
    await click(530, 200)
    assert.deepEqual(await selection(), ['b'])
    await click(510, 232)
    assert.deepEqual(await selection(), ['ink'])
    await page.mouse.move(box.x + 110, box.y + 96)
    await page.mouse.down()
    for (const delta of [15, 45, 90]) {
      await page.mouse.move(box.x + 110 + delta, box.y + 96, { steps: 3 })
      assert.equal(await stage.locator('.canvas-card').count(), 3)
      assert.equal((await stage.locator('[data-object-id="a"]').boundingBox()).x, box.x + 50 + delta)
    }
    await page.mouse.up()
    await page.keyboard.press('i')
    await page.locator('.inspector-panel').waitFor()
    await button('Toggle object list').click()
    await page.locator('.object-list-panel').waitFor()
    await button('Fit all objects').click()
    await paint()
    const zoom = parseFloat(await page.locator('.strip-zoom-btn').textContent())
    assert.ok(zoom > 0 && zoom < 5)
    const left = await page.locator('.object-list-panel').boundingBox()
    const right = await page.locator('.inspector-panel').boundingBox()
    const extent = await page.locator('.canvas-surface').evaluate(canvas => {
      const ctx = canvas.getContext('2d')
      const { width, height } = canvas
      const pixels = ctx.getImageData(0, 0, width, height).data
      let min = width, max = 0
      for (let i = 0; i < pixels.length; i += 4) {
        if (pixels[i] < 160) {
          const x = (i / 4) % width
          min = Math.min(min, x)
          max = Math.max(max, x)
        }
      }
      return [min, max]
    })
    assert.ok(extent[1] > extent[0])
    assert.ok(extent[0] + box.x >= left.x + left.width && extent[1] + box.x <= right.x)
  })

  await t.test('Card readiness, sheet bidi isolation, HiDPI designs and nonblocking SVG warnings', async () => {
    const cardsPage = await browser.newPage({ viewport: { width: 1130, height: 775 }, deviceScaleFactor: 2, reducedMotion: 'reduce' })
    cardsPage.on('pageerror', error => errors.push(error.message))
    cardsPage.setDefaultTimeout(8000)
    await cardsPage.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())
    await cardsPage.addInitScript(() => {
      window.__boardObjects = [
        { type: 'card', cardKind: 'design', id: 'design', title: 'Lagoon', docId: 'd', x: 40, y: 55, width: 590, height: 365 },
        { type: 'card', cardKind: 'spreadsheet', id: 'sheet', title: 'Survey', docId: 's', x: 680, y: 55, width: 290, height: 154 },
        { type: 'card', cardKind: 'document', id: 'missing', title: 'Reference', docId: 'm', x: 680, y: 252, width: 290, height: 168 },
      ]
      window.__previews = {
        design: { status: 'ok', cardKind: 'design', design: { version: 1, artboard: {
          width: 1600, height: 900, backgroundColor: '#bce3ef', presetId: 'custom',
        }, layers: [] } },
        sheet: { status: 'ok', cardKind: 'spreadsheet', spreadsheet: {
          colLabels: ['A', 'B'], rowLabels: ['1'], cells: [[{ display: 'ފަރު' }, { display: 'Reef 12' }]],
        } },
        missing: { status: 'missing_source', cardKind: 'document' },
      }
    })
    await cardsPage.goto(origin, { timeout: 30000 })
    const design = cardsPage.locator('[data-design-render-state=ready]')
    await design.waitFor()
    assert.ok(await design.evaluate(el => el.width > 900))
    const cells = cardsPage.locator('td[dir=auto]')
    assert.deepEqual(await cells.evaluateAll(nodes => nodes.map(el => getComputedStyle(el).direction)), ['rtl', 'ltr'])
    await cardsPage.getByRole('button', { name: 'Export', exact: true }).click()
    await cardsPage.locator('.format-card', { hasText: 'SVG' }).click()
    await cardsPage.waitForFunction(() => document.querySelector('.preview-img:not(.is-refreshing)')?.src.startsWith('data:image/svg+xml'))
    await cardsPage.getByText('1 card preview incomplete').waitFor()
    assert.ok(await cardsPage.getByRole('button', { name: 'Export SVG' }).isEnabled())
    assert.ok(await cardsPage.locator('.preview-img').evaluate(img => decodeURIComponent(img.src).includes('<image href="data:image/png;base64,')))
    await cardsPage.setViewportSize({ width: 390, height: 775 })
    await cardsPage.evaluate(() => {
      const app = document.querySelector('.app')
      app.dataset.theme = app.style.colorScheme = 'dark'
    })
    await cardsPage.waitForFunction(() => document.querySelector('.preview-img:not(.is-refreshing)')?.naturalWidth > 0)
    assert.ok(await cardsPage.locator('dialog').evaluate(el => el.scrollWidth <= el.clientWidth))
    await cardsPage.close()
  })

  await t.test('Light and Dark ink, SVG copy, desktop file actions and valid XML', async () => {
    await page.goto(origin + '/?wave=vector', { timeout: 30000 })
    await page.locator('aside .format-card', { hasText: 'SVG' }).click()
    const shots = []
    for (const dark of [false, true]) {
      if (dark) await page.evaluate(() => window.wave.dark())
      await paint()
      await page.waitForFunction(() => {
        const img = document.querySelector('.preview-img:not(.is-refreshing)')
        return img?.src.startsWith('data:image/svg+xml') && img.naturalWidth > 0
      })
      await page.evaluate(() => document.fonts.ready)
      const ink = await page.locator('.canvas-foreground').evaluate(canvas => {
        const pixels = canvas.getContext('2d').getImageData(260, 375, 210, 110).data
        const opaque = []
        for (let i = 0; i < pixels.length; i += 4) if (pixels[i+3] === 255) opaque.push(pixels[i])
        return opaque.length > 1000 ? opaque[0] : null
      })
      assert.ok(ink != null && (dark ? ink > 200 : ink < 60), 'auto ink red channel ' + ink)
      if (process.env.EDZET_CANVAS_VECTOR_SHOT) shots.push((await page.screenshot({ animations: 'disabled' })).toString('base64'))
    }
    if (shots.length) {
      const pair = await browser.newPage({ viewport: { width: 1140, height: 1480 } })
      await pair.setContent('<body style="margin:0">' + shots.map(data =>
        '<img style="display:block" src="data:image/png;base64,' + data + '">').join(''))
      await pair.screenshot({ path: process.env.EDZET_CANVAS_VECTOR_SHOT })
      await pair.close()
    }
    await button('Copy as SVG').click()
    await page.getByText('Copied SVG', { exact: true }).waitFor()
    await button('Export SVG').click()
    await page.locator('.toast').getByText('/Users/demo/Downloads/Research plan.svg').waitFor()
    const result = await page.evaluate(() => {
      const [id, content, name] = window.wave.vector
      const doc = new DOMParser().parseFromString(content, 'image/svg+xml')
      return { id, name, copied: window.wave.text === content, svg: doc.documentElement.localName,
        paths: doc.querySelectorAll('path').length, rtl: !!doc.querySelector('text[direction=rtl]'),
        malformed: !!doc.querySelector('parsererror'), complete: content.endsWith('</svg>') }
    })
    assert.deepEqual(result, { id: 'main', name: 'Research plan.svg', copied: true, svg: 'svg',
      paths: 3, rtl: true, malformed: false, complete: true })
    for (const name of ['Open', 'Show in Finder']) await page.locator('.toast').getByRole('button', { name, exact: true }).click()
    assert.equal(await page.evaluate(() => window.wave.launches.length), 2)
  })
  assert.deepEqual(errors, [])
})

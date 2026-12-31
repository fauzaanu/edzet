// Headless Playwright E2E verification for issue #166:
// Typing in Chat must never lose focus while live-follow switches across
// documents, spreadsheets, presentations, canvases, designs, browser (wide & narrow),
// settings/schedules, plugin replace views, and async plugin file editors —
// while right-docked panels (Design Inspector, right-docked Files) do NOT falsely
// report isFocusInChat() and work normally.
//
// Run from frontend with playwright-core on NODE_PATH:
//   NODE_PATH=... node --test tests/chatFocus.mjs
// Set EDZET_ISSUE166_SCREENSHOTS=1 to write screenshots to ../agentdocs/issue-166/.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const { chromium } = createRequire(import.meta.url)('playwright-core')

test('Chat composer never loses focus during agent live-follow across all workspace surfaces', async t => {
  const server = await createServer({
    configFile: false,
    cacheDir: resolve('node_modules/.vite-chat-focus-e2e'),
    logLevel: 'silent',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve('src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [svelte(), {
      name: 'chat-focus-test-bindings',
      enforce: 'pre',
      resolveId(id) {
        if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability') return resolve('tests/remote/fixture.js')
      },
    }],
  })
  t.after(() => server.close())
  await server.listen()

  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())

  const screenshotsDir = resolve('../agentdocs/issue-166')
  const saveShots = Boolean(process.env.EDZET_ISSUE166_SCREENSHOTS)
  if (saveShots) mkdirSync(screenshotsDir, { recursive: true })

  const context = await browser.newContext({ viewport: { width: 1440, height: 860 }, reducedMotion: 'reduce' })
  context.setDefaultTimeout(10000)
  const page = await context.newPage()
  const pageErrors = []
  page.on('pageerror', err => { pageErrors.push(err.message); console.error(err) })

  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  await context.route('**/*', route => route.request().url().startsWith(origin + '/') ? route.continue() : route.abort())

  await context.addInitScript(() => {
    window.fixture = {
      projectId: 'proj-1',
      projectName: 'Issue 166 Lab',
      browserId: 'browser-1',
      testChat: true,
      trail: {
        meta: { version: 1, title: 'Research Browser' },
        nodes: [{ id: 'node-1', title: 'Example Research', url: 'https://example.org', parentId: null }],
        annotations: [],
      },
      files: [
        {
          id: 'doc-1',
          projectId: 'proj-1',
          title: 'Field Report',
          kind: 'note',
          direction: 'auto',
          body: '# Field Report\n\nInitial paragraph for agent edits.\n\nSecond paragraph.',
          version: 1,
          updatedAt: '2026-12-24T01:00:00Z',
        },
        {
          id: 'sheet-1',
          projectId: 'proj-1',
          title: 'Survey Data',
          kind: 'spreadsheet',
          direction: 'ltr',
          body: '',
          version: 1,
          updatedAt: '2026-12-24T01:01:00Z',
        },
        {
          id: 'deck-1',
          projectId: 'proj-1',
          title: 'Quarterly Deck',
          kind: 'presentation',
          direction: 'ltr',
          body: '---\ntitle: Quarterly Deck\n---\n# Slide 1\n\nOpening slide\n\n---\n\n# Slide 2\n\nMetrics overview',
          version: 1,
          updatedAt: '2026-12-24T01:02:00Z',
        },
        {
          id: 'browser-1',
          projectId: 'proj-1',
          title: 'Research Browser',
          kind: 'browser',
          direction: 'ltr',
          body: '',
          version: 1,
          updatedAt: '2026-12-24T01:03:00Z',
        },
        {
          id: 'canvas-1',
          projectId: 'proj-1',
          title: 'Strategy Board',
          kind: 'canvas',
          direction: 'ltr',
          body: '',
          version: 1,
          updatedAt: '2026-12-24T01:04:00Z',
        },
        {
          id: 'design-1',
          projectId: 'proj-1',
          title: 'Poster Design',
          kind: 'design',
          direction: 'ltr',
          body: '',
          version: 1,
          updatedAt: '2026-12-24T01:05:00Z',
        },
      ],
    }
    window.turn = { thread: null, messages: { items: [], nextCursor: '' }, run: null }
    window.ack = () => {}
  })

  await page.goto(origin)
  await page.waitForFunction(async () => {
    const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
    return studio.projectId === 'proj-1' && !studio.loading && !studio.switching
  })

  // Page mode changes only the local view. The writing surface starts flush with the pane.
  const sheet = page.locator('article.sheet')
  const pageMode = page.getByRole('button', { name: 'Page mode', exact: true })
  await sheet.waitFor()
  const tools = page.getByRole('button', { name: 'Document tools', exact: true })
  const direction = page.getByRole('combobox', { name: 'Document direction' })
  for (const [value, label] of [['rtl', 'RTL'], ['ltr', 'LTR'], ['auto', 'Auto']]) {
    await direction.click()
    await page.locator('.ui-select-menu:popover-open').getByRole('option', { name: label, exact: true }).click()
    assert.equal(await page.locator('.writing-body').getAttribute('dir'), value === 'rtl' ? 'rtl' : 'ltr')
  }
  assert.equal(await pageMode.count(), 0)
  await tools.click()
  await page.locator('#document-tools .export-trigger').waitFor()
  assert.equal(await pageMode.getAttribute('aria-pressed'), 'false')
  assert.ok(await sheet.evaluate(el => {
    const pane = el.closest('.writing-pane')
    const style = getComputedStyle(el)
    return pane.clientWidth === el.clientWidth && getComputedStyle(pane).backgroundColor === style.backgroundColor &&
      style.boxShadow === 'none' && style.borderRadius === '0px' && parseFloat(style.paddingTop) <= 32
  }))
  await pageMode.click()
  assert.ok(await sheet.evaluate(el => el.clientWidth < el.closest('.writing-pane').clientWidth &&
    getComputedStyle(el).boxShadow !== 'none'))
  await page.reload()
  await pageMode.waitFor()
  assert.equal(await pageMode.getAttribute('aria-pressed'), 'true')
  await pageMode.click()
  assert.equal(await pageMode.getAttribute('aria-pressed'), 'false')
  await tools.click()

  // Enable bundled browser plugin so BrowserWorkspace can mount on live-follow.
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const { workspaceMode } = await import('/src/lib/stores/mode.svelte.ts')
    const { BROWSER_TAB_MODE } = await import('/src/lib/browser/feature.svelte.ts')
    plugins.list = [
      { id: 'browser', name: 'Browser', enabled: true },
    ]
    plugins.workspaceTabs = [
      { key: BROWSER_TAB_MODE, pluginId: 'browser', id: 'browser', mode: BROWSER_TAB_MODE, title: 'Browser', label: 'Browser' },
    ]
    workspaceMode.pluginTabs = [
      { id: BROWSER_TAB_MODE, pluginId: 'browser', label: 'Browser', title: 'Browser', icon: 'Globe', slot: true, openOnLoad: false },
    ]
  })

  // The rail uses the same dock beside the document even as Chat remains mounted.
  const history = page.locator('.masthead .quick-history')
  await history.press('Enter')
  const dock = page.locator('#workspace-tool')
  await dock.locator('.snapshot-form').waitFor()
  assert.ok(await dock.locator('header button').first().evaluate(el => el === document.activeElement))
  assert.ok(await dock.evaluate(el => !el.closest('dialog, [popover]') && el.closest('.workspace') !== null))
  await page.locator('.masthead .quick-export').press('Enter')
  await dock.locator('.export-row').first().waitFor()
  assert.equal(await page.locator('[data-dock="history"]').count(), 0)
  assert.ok(await page.evaluate(() => {
    const headers = ['.dock-header', '.tool-header', '.document-header', '.chat-header'].map(q => document.querySelector(q))
    const boxes = headers.map(header => header.getBoundingClientRect())
    return boxes.every((box, i) => box.top === 0 && box.height === 44 && getComputedStyle(headers[i]).borderBottomWidth === '1px' &&
      (!i || boxes[i - 1].right <= box.left))
  }))
  // This page emulates reduced motion. Only the token-based CSS frames should be visible.
  assert.equal(await page.locator('.workspace-region').evaluate(el => el.style.getPropertyValue('--chrome-reflection')), '')
  assert.equal(await dock.locator('.ui-panel-frame').evaluate(el => getComputedStyle(el).borderImageSource), 'none')
  assert.match(await dock.locator('.tool-header').evaluate(el => getComputedStyle(el).backgroundImage), /radial-gradient/)
  await page.keyboard.press('Escape')
  assert.equal(await dock.count(), 0)
  assert.ok(await page.locator('.masthead .quick-export').evaluate(el => el === document.activeElement))

  const composer = page.locator('#bottom-chat [data-chat-pane] textarea[data-chat-prompt]')
  await composer.waitFor()
  const shelf = page.locator('#bottom-chat .composer .context-shelf')
  const projectScope = shelf.locator('[data-scope-kind="project"]')
  const fileScope = shelf.locator('[data-scope-kind="file"]')
  assert.equal(await projectScope.getAttribute('aria-pressed'), 'true')
  assert.equal(await fileScope.locator('bdi').textContent(), 'Field Report')
  const detached = await context.newPage()
  await detached.setViewportSize({ width: 340, height: 600 })
  await detached.goto(origin + '/?detachedPanel=chat')
  const detachedFile = detached.locator('.context-shelf [data-scope-kind="file"] bdi')
  assert.equal(await detachedFile.textContent(), 'Field Report')
  await detached.evaluate(async () => {
    const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
    studio.documents = studio.documents.map(file => file.id === 'doc-1'
      ? { ...file, title: 'Kling AI video generation costs' } : file)
    await document.fonts.ready
  })
  const scopeBoxes = () => detached.locator('.composer, .context-shelf, .context-shelf .scope, .context-shelf bdi')
    .evaluateAll(items => items.map(el => el.getBoundingClientRect().toJSON()))
  const initialBoxes = await scopeBoxes()
  await detachedFile.click()
  assert.deepEqual(await scopeBoxes(), initialBoxes)
  assert.ok(await detachedFile.evaluate(label => {
    const pill = label.closest('button')
    const shelf = pill.parentElement
    return shelf.children.length === 2 && shelf.scrollWidth <= shelf.clientWidth &&
      label.scrollWidth > label.clientWidth && getComputedStyle(label).textOverflow === 'ellipsis' &&
      pill.getBoundingClientRect().right - label.getBoundingClientRect().right === 10
  }))
  await detached.locator('[data-scope-kind="project"]').click()
  assert.deepEqual(await scopeBoxes(), initialBoxes)
  await composer.fill('Keep this draft')
  await fileScope.press('Enter')
  assert.equal(await fileScope.getAttribute('aria-pressed'), 'true')
  assert.equal(await composer.getAttribute('placeholder'), 'Ask about this file…')
  await projectScope.click()
  assert.equal(await composer.inputValue(), 'Keep this draft')
  assert.equal(await composer.getAttribute('placeholder'), 'Ask about this project…')
  await composer.fill('')
  await composer.click()

  // Attach blur counter on composer so even a transient blur is caught immediately!
  await page.evaluate(() => {
    window.__chatBlurCount = 0
    const el = document.querySelector('#bottom-chat [data-chat-pane] textarea[data-chat-prompt]')
    el.addEventListener('blur', () => { window.__chatBlurCount++ })
  })

  async function assertStillFocusedInChat(stepLabel, expectedText) {
    const state = await page.evaluate(() => {
      const el = document.querySelector('#bottom-chat [data-chat-pane] textarea[data-chat-prompt]')
      return {
        isActive: document.activeElement === el,
        activeTag: document.activeElement?.tagName,
        activeClass: document.activeElement?.className,
        value: el?.value,
        blurs: window.__chatBlurCount,
      }
    })
    assert.equal(state.isActive, true, `${stepLabel}: expected focus on chat composer, got <${state.activeTag} class="${state.activeClass}">`)
    assert.equal(state.blurs, 0, `${stepLabel}: chat composer suffered ${state.blurs} blur event(s)`)
    assert.equal(state.value, expectedText, `${stepLabel}: typed text dropped or mutated`)
  }

  // Start typing in Chat (English + Dhivehi/Thaana).
  await page.keyboard.type('Steering: ', { delay: 10 })
  await assertStillFocusedInChat('initial typing', 'Steering: ')

  // 1. Live-follow opens a Spreadsheet (previously SpreadsheetView.load() stole focus via grid?.focus()!).
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.start('run-1', 'chat', 'codex', { projectId: 'proj-1', documentId: 'doc-1' })
    presence.follow({
      callId: 'c-sheet',
      toolName: 'edzet_read_range',
      arguments: JSON.stringify({ id: 'sheet-1', sheet: 'Counts', range: 'A1:B2' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'sheet-1' },
    }, 'proj-1')
  })
  await page.locator('.spreadsheet').waitFor()
  await page.waitForTimeout(150)
  assert.equal(await fileScope.locator('bdi').textContent(), 'Survey Data')
  await detachedFile.filter({ hasText: 'Survey Data' }).waitFor()
  await detached.close()
  await page.keyboard.type('check sheet, ', { delay: 10 })
  await assertStillFocusedInChat('after live-follow to spreadsheet', 'Steering: check sheet, ')
  if (saveShots) {
    await page.screenshot({ path: resolve(screenshotsDir, '01-light-spreadsheet-follow.png'), animations: 'disabled' })
  }

  // 2. Live-follow opens a Presentation slide.
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.follow({
      callId: 'c-deck',
      toolName: 'edzet_get_slide',
      arguments: JSON.stringify({ id: 'deck-1', number: 2 }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'deck-1' },
    }, 'proj-1')
  })
  await page.locator('.writing-pane.deck-pane').waitFor()
  await page.waitForTimeout(120)
  await page.keyboard.type('update deck, ', { delay: 10 })
  await assertStillFocusedInChat('after live-follow to presentation', 'Steering: check sheet, update deck, ')

  // 2b. Live-follow opens a Canvas board — CanvasWorkspace must NOT steal Chat focus!
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.follow({
      callId: 'c-canvas',
      toolName: 'edzet_get_canvas',
      arguments: JSON.stringify({ id: 'canvas-1' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'canvas-1' },
    }, 'proj-1')
  })
  await page.locator('.canvas-surface').waitFor()
  await page.waitForTimeout(150)
  await page.keyboard.type('canvas ok, ', { delay: 10 })
  await assertStillFocusedInChat('after live-follow to canvas', 'Steering: check sheet, update deck, canvas ok, ')
  if (saveShots) {
    await page.screenshot({ path: resolve(screenshotsDir, '05-light-canvas-follow.png'), animations: 'disabled' })
  }

  // 3. Live-follow opens a Markdown Document.
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.follow({
      callId: 'c-doc',
      toolName: 'edzet_get_document',
      arguments: JSON.stringify({ id: 'doc-1' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'doc-1' },
    }, 'proj-1')
  })
  await page.locator('.sheet').waitFor()
  await page.waitForTimeout(120)
  await page.keyboard.type('ދިވެހި ', { delay: 10 })
  await assertStillFocusedInChat('after live-follow to document + Thaana typing', 'Steering: check sheet, update deck, canvas ok, ދިވެހި ')

  // 4. Live-follow opens Browser workspace (wide viewport) with findOpen already set!
  await page.evaluate(async () => {
    const { browserStore } = await import('/src/lib/stores/browser.svelte.ts')
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    browserStore.findOpen = true
    presence.follow({
      callId: 'c-browser',
      toolName: 'edzet_browser_navigate',
      arguments: JSON.stringify({ url: 'https://example.org' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'browser-1' },
    }, 'proj-1')
    browserStore.hostHooks.onAgentPage?.('proj-1')
    await browserStore.openBrowserFile('browser-1')
  })
  await page.locator('[data-browser-surface="workspace"]').waitFor()
  await page.locator('.find-bar').waitFor()
  await page.waitForTimeout(150)
  await page.keyboard.type('check browser, ', { delay: 10 })
  await assertStillFocusedInChat('after live-follow to browser + FindBar', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, ')
  if (saveShots) {
    await page.screenshot({ path: resolve(screenshotsDir, '02-light-browser-follow.png'), animations: 'disabled' })
  }

  // 4b. Test async replace plugin document view mounting while typing in Chat!
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.follow({
      callId: 'c-doc-plugin',
      toolName: 'edzet_get_document',
      arguments: JSON.stringify({ id: 'doc-1' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'doc-1' },
    }, 'proj-1')
  })
  await page.locator('.sheet').waitFor()
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.documentViews = [{
      key: 'test:replace-view',
      pluginId: 'test',
      id: 'replace-view',
      label: 'Notebook View',
      mode: 'replace',
      async render(el) {
        await new Promise(r => setTimeout(r, 40))
        const inp = document.createElement('input')
        inp.className = 'greedy-plugin-input'
        inp.value = 'plugin'
        el.appendChild(inp)
        // Simulate an async third-party plugin calling .focus() after mount!
        inp.focus()
      },
    }]
    plugins.openDocumentView('test:replace-view')
  })
  await page.locator('.greedy-plugin-input').waitFor()
  await page.waitForTimeout(120)
  await page.evaluate(() => { window.__chatBlurCount = 0 })
  await page.keyboard.type('plugin ok, ', { delay: 10 })
  await assertStillFocusedInChat('after async greedy replace plugin view mount', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, plugin ok, ')
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    plugins.openDocumentView(null)
    plugins.documentViews = []
  })

  // 4c. Test async VaultFileEditor.mount() (plugin file editor) calling .focus() after an await!
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const { fileEditors } = await import('/src/lib/plugins/fileEditors.svelte.ts')
    plugins.list = [
      ...plugins.list,
      {
        id: 'custom-plugin',
        name: 'Custom',
        enabled: true,
        fileFormats: [{ id: 'custom', label: 'Custom', extensions: ['.custom'], defaultExtension: '.custom', binary: false }],
      },
    ]
    fileEditors.project = 'proj-1'
    const fakeFile = {
      path: 'demo/sample.custom',
      relativePath: 'demo/sample.custom',
      name: 'sample.custom',
      extension: '.custom',
      formatId: 'custom',
      pluginId: 'custom-plugin',
      revision: 'rev-1',
      size: 12,
      modTime: '2026-12-24T01:06:00Z',
    }
    fileEditors.entries = [{
      key: 'custom-plugin:custom',
      pluginId: 'custom-plugin',
      writable: true,
      spec: { id: 'custom', label: 'Custom', extensions: ['.custom'], defaultExtension: '.custom', binary: false },
      handler: {
        async mount(container) {
          await new Promise(r => setTimeout(r, 40))
          const inp = document.createElement('input')
          inp.className = 'async-file-editor-input'
          inp.value = 'custom content'
          container.appendChild(inp)
          // Programmatically attempt to steal focus after async delay!
          inp.focus()
          return { dispose() {} }
        },
      },
      async read() { return { file: fakeFile, base64: btoa('hello custom') } },
      async write() { return fakeFile },
      async create() { return fakeFile },
      async move() { return fakeFile },
      async remove() {},
    }]
    fileEditors.select(fakeFile)
  })
  await page.locator('.async-file-editor-input').waitFor()
  await page.waitForTimeout(120)
  await page.evaluate(() => { window.__chatBlurCount = 0 })
  await page.keyboard.type('file-editor ok, ', { delay: 10 })
  await assertStillFocusedInChat('after async VaultFileEditor.mount()', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, plugin ok, file-editor ok, ')
  // Verify user CAN still explicitly click inside the plugin file editor and type there.
  await page.locator('.async-file-editor-input').click()
  assert.equal(await page.locator('.async-file-editor-input').evaluate(el => el === document.activeElement), true, 'manual click into async plugin file editor should focus input')
  // Return focus to Chat and close the synthetic plugin file editor.
  await page.evaluate(async () => {
    const { fileEditors } = await import('/src/lib/plugins/fileEditors.svelte.ts')
    fileEditors.close()
    fileEditors.entries = []
  })
  await composer.click()
  await page.evaluate(() => {
    const el = document.querySelector('#bottom-chat [data-chat-pane] textarea[data-chat-prompt]')
    el.setSelectionRange(el.value.length, el.value.length)
    window.__chatBlurCount = 0
  })

  // 5. Switch back to Doc, resize to NARROW window (where Chat normally folds),
  //    then agent opens Browser again! Previously setCompactPanels closed Chat & killed focus!
  await page.evaluate(async () => {
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    presence.follow({
      callId: 'c-doc2',
      toolName: 'edzet_get_document',
      arguments: JSON.stringify({ id: 'doc-1' }),
      runId: 'run-1',
      status: 'Running',
      scope: { projectId: 'proj-1', documentId: 'doc-1' },
    }, 'proj-1')
  })
  await page.locator('.sheet').waitFor()
  await page.setViewportSize({ width: 920, height: 760 })
  await page.waitForTimeout(100)
  await assertStillFocusedInChat('after narrow resize on doc', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, plugin ok, file-editor ok, ')

  await page.evaluate(async () => {
    const { browserStore } = await import('/src/lib/stores/browser.svelte.ts')
    browserStore.hostHooks.onAgentPage?.('proj-1')
  })
  await page.locator('[data-browser-surface="workspace"]').waitFor()
  await page.waitForTimeout(150)
  await page.keyboard.type('narrow ok, ', { delay: 10 })
  await assertStillFocusedInChat('after narrow live-follow to browser', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, plugin ok, file-editor ok, narrow ok, ')
  if (saveShots) {
    await page.screenshot({ path: resolve(screenshotsDir, '03-narrow-browser-chat-preserved.png'), animations: 'disabled' })
  }

  // Restore wide viewport and test dark mode + Settings/Schedules/Appearance reveals.
  await page.setViewportSize({ width: 1440, height: 860 })
  await page.evaluate(async () => {
    const { openAppearance, openSchedules } = await import('/src/lib/studioView.ts')
    await openAppearance('chat-width')
    await openSchedules()
  })
  await page.locator('.settings-view').waitFor()
  await page.waitForTimeout(150)
  await page.keyboard.type('settings ok!', { delay: 10 })
  await assertStillFocusedInChat('after agent Appearance & Schedules reveal', 'Steering: check sheet, update deck, canvas ok, ދިވެހި check browser, plugin ok, file-editor ok, narrow ok, settings ok!')
  if (saveShots) {
    await page.evaluate(() => { document.querySelector('.app').dataset.theme = 'dark' })
    await page.waitForTimeout(80)
    await page.screenshot({ path: resolve(screenshotsDir, '04-dark-settings-follow.png'), animations: 'disabled' })
    await page.evaluate(() => { document.querySelector('.app').dataset.theme = 'light' })
  }

  // 6. Test Design Inspector inside #bottom-chat > [data-right-panel]:
  //    isFocusInChat() MUST return false for .inspector inputs, and flush() MUST blur them!
  await page.evaluate(async () => {
    const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
    const { layout } = await import('/src/lib/stores/layout.svelte.ts')
    await studio.selectDocument('design-1')
    layout.selectRight('design')
  })
  await page.locator('.design').waitFor()
  await page.locator('#bottom-chat [data-right-panel] .inspector').waitFor()
  // Click an input inside the Design Inspector and verify isFocusInChat() === false and flush() blurs it!
  const inspectorInput = page.locator('#bottom-chat [data-right-panel] .inspector input').first()
  await inspectorInput.waitFor()
  await inspectorInput.click()
  const inspectorCheck = await page.evaluate(async () => {
    const { isFocusInChat } = await import('/src/lib/ai/chatFocus.ts')
    const { editor } = await import('/src/lib/stores/editor.svelte.ts')
    const beforeEl = document.activeElement
    const inChat = isFocusInChat(beforeEl)
    await editor.flush()
    const afterEl = document.activeElement
    return {
      inChat,
      wasInspectorInput: Boolean(beforeEl?.closest('[data-right-panel] .inspector')),
      blurred: afterEl !== beforeEl,
    }
  })
  assert.equal(inspectorCheck.wasInspectorInput, true, 'expected focus on Design Inspector input')
  assert.equal(inspectorCheck.inChat, false, 'Design Inspector inside #bottom-chat > [data-right-panel] must NOT report isFocusInChat() === true')
  assert.equal(inspectorCheck.blurred, true, 'DesignEditor.flush() must blur .inspector inputs inside #bottom-chat > [data-right-panel]')
  if (saveShots) {
    await page.screenshot({ path: resolve(screenshotsDir, '06-light-design-inspector-right-panel.png'), animations: 'disabled' })
  }

  // 7. Test right-docked Files panel inside #bottom-chat > [data-right-panel]:
  //    isFocusInChat() MUST return false and clicking a file opens & focuses the spreadsheet grid cleanly!
  await page.evaluate(async () => {
    const { layout } = await import('/src/lib/stores/layout.svelte.ts')
    layout.dock('files', 'right')
    layout.selectRight('files')
  })
  const rightFilesItem = page.locator('#bottom-chat [data-right-panel]').getByRole('button', { name: /Survey Data/ })
  await rightFilesItem.waitFor()
  await rightFilesItem.focus()
  const rightFilesInChat = await page.evaluate(async () => {
    const { isFocusInChat } = await import('/src/lib/ai/chatFocus.ts')
    return isFocusInChat()
  })
  assert.equal(rightFilesInChat, false, 'right-docked Files panel inside #bottom-chat > [data-right-panel] must NOT report isFocusInChat() === true')
  await rightFilesItem.click()
  await page.locator('.spreadsheet').waitFor()
  await page.waitForTimeout(150)
  const focusedInSheetFromRightDock = await page.evaluate(() => Boolean(document.activeElement?.closest('.spreadsheet')))
  assert.equal(focusedInSheetFromRightDock, true, 'clicking a file from right-docked Files panel must open and focus the spreadsheet grid normally')

  // Dock Files back to left and verify manual Browser address bar focus still works!
  await page.evaluate(async () => {
    const { layout } = await import('/src/lib/stores/layout.svelte.ts')
    layout.dock('files', 'left')
    layout.selectRight('chat')
  })
  await page.getByRole('button', { name: /Research Browser/ }).click()
  await page.locator('[data-browser-surface="workspace"]').waitFor()
  const addressInput = page.locator('.address-input')
  await addressInput.click()
  assert.equal(await addressInput.evaluate(el => el === document.activeElement), true, 'manual click on browser address bar should focus address bar')

  assert.deepEqual(pageErrors, [])
})

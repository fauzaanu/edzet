import assert from 'node:assert/strict'
import { resolve } from 'node:path'

export async function checkChat(page, lines, output) {
  const shot = name => page.screenshot({ path: resolve(output, name + '.png') })
  page.setDefaultTimeout(4000)
  const composer = page.getByLabel('Chat message', { exact: true })
  await composer.fill('Unsent desktop draft')
  await page.getByLabel('Close chat', { exact: true }).click()
  const saved = await page.evaluate(async () => {
    const { editor } = await import('/src/lib/stores/editor.svelte.ts')
    const { chatThreads } = await import('/src/lib/stores/chatThreads.svelte.ts')
    const { presence } = await import('/src/lib/stores/presence.svelte.ts')
    window.stores = { editor, chatThreads, presence }
    editor.editDocument({ body: 'Keep my desktop edits.' })
    const { projectId, files } = window.fixture
    window.prepareChat = async (project = projectId) => {
      const ack = new Promise(resolve => { window.ack = resolve })
      window._wails.dispatchWailsEvent({ name: 'remote:open', data: {
        requestId: crypto.randomUUID(), projectId: project, documentId: files[1].id, prepareChat: true, expiresAt: Date.now() + 3000,
      } })
      return (await ack).opened
    }
    if (await window.prepareChat('other-project')) return false
    editor.conflict = true
    const refused = !await window.prepareChat()
    editor.conflict = false
    return refused && await window.prepareChat() && files[0].body === 'Keep my desktop edits.' && editor.draft.document.id === files[0].id
  })
  assert.ok(saved, 'prepare must save without retargeting')
  await shot('collapsed')
  console.log('READY')
  let turn = 0
  for await (const line of lines) {
    const update = JSON.parse(line)
    const { stage, run, messages } = update
    if (stage === 'prepare') {
      assert.ok(await page.evaluate(() => window.prepareChat()))
      console.log('OK')
      continue
    }
    if (stage === 'working') turn++
    try {
      await page.evaluate(update => {
        window.turn = update
        Object.assign(window.fixture.files[1], update.files[1])
        for (const event of update.events) window._wails.dispatchWailsEvent(event)
      }, update)
      const busy = run.status === 'running'
      await page.getByLabel(busy ? 'Stop' : 'Send', { exact: true }).first().waitFor()
      await page.waitForFunction(({ busy, count }) => {
        const { chatThreads, presence } = window.stores
        const { thread, run } = window.turn
        return chatThreads.activeThread(thread)?.id === thread.id &&
          !!presence.runs[run.runId] === busy && !!chatThreads.runs[thread.id] === busy &&
          document.querySelectorAll('#bottom-chat .message').length === count
      }, { busy, count: messages.items.length + Number(busy) })
      assert.equal(await composer.inputValue(), 'Unsent desktop draft')
      if (busy) {
        await page.locator('#bottom-chat .trigger-model').filter({ hasText: 'Survey' }).waitFor()
        assert.equal(await page.locator('#bottom-chat .trigger-effort').innerText(), 'High')
      } else assert.equal(await page.locator('#bottom-chat .trigger-model').innerText(), 'Default')
      if (stage === 'working' || stage === 'thinking') await page.locator('.thinking.live').waitFor()
      if (stage === 'thinking') await page.locator('.thinking.live button[aria-expanded]').waitFor()
      if (stage.startsWith('edzet_')) {
        await page.locator('#bottom-chat').getByText(stage, { exact: true }).waitFor()
        await page.waitForFunction(index => window.stores.editor.draft.document.id === window.fixture.files[index].id,
          stage === 'edzet_update_document' ? 1 : 2)
      }
      if (stage === 'edited') {
        await page.waitForFunction(() => window.stores.editor.draft.document.body === 'The reef survey is complete.')
      }
      const expected = { stream: 'I updated the survey', done: 'I updated the survey and opened the tide chart.',
        failed: 'Test provider unavailable', cancelled: 'Stopped' }[stage]
      if (expected) await page.locator('.message.assistant').last().getByText(expected, { exact: true }).waitFor()
      await shot(turn + '-' + stage)
      if (stage === 'done') await page.setViewportSize({ width: 780, height: 720 })
      if (stage === 'failed') await checkTargets(page, shot)
      console.log('OK')
    } catch (error) {
      await shot('error')
      throw error
    }
  }
}

// Additional coordinate fixtures use the same trusted dispatch channels as
// the native app. They don't invoke a provider or a native browser engine.
async function checkTargets(page, shot) {
  const follow = (toolName, args, status = 'Running') => page.evaluate(({ toolName, args, status }) => {
    window._wails.dispatchWailsEvent({ name: 'workspace:tool', data: {
      scope: { projectId: window.fixture.projectId }, status, callId: toolName, toolName, arguments: JSON.stringify(args),
    } })
  }, { toolName, args, status })
  await page.setViewportSize({ width: 1440, height: 820 })
  await follow('edzet_get_slide', { id: 'deck', number: 2 })
  await page.locator('li[data-index="1"][aria-selected="true"]').first().waitFor()
  await shot('slide')
  await follow('edzet_get_slide', {}, 'Done')
  await follow('edzet_read_range', { id: 'grid', range: 'Counts!B2' })
  await page.locator('[role="tab"][data-tab="1"][aria-selected="true"]').waitFor()
  await page.locator('[role="gridcell"][aria-selected="true"]').getByText('12', { exact: true }).first().waitFor()
  await shot('sheet')
  await follow('edzet_read_range', {}, 'Done')
  await page.evaluate(async () => {
    const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
    const { workspaceMode } = await import('/src/lib/stores/mode.svelte.ts')
    const { BROWSER_TAB_MODE: mode } = await import('/src/lib/browser/feature.svelte.ts')
    const { browserStore } = await import('/src/lib/stores/browser.svelte.ts')
    window.stores.browserStore = browserStore
    const tab = { pluginId: 'browser', label: 'Browser', title: 'Browser', slot: true }
    plugins.list = [{ id: 'browser', enabled: true }]
    plugins.workspaceTabs = [{ ...tab, id: 'browser', key: mode, mode }]
    workspaceMode.registerTab({ ...tab, id: mode })
  })
  await page.waitForFunction(() => window.stores.browserStore.installed)
  const tabs = background => page.evaluate(background => {
    const { projectId, browserId } = window.fixture
    window._wails.dispatchWailsEvent({ name: 'browser:tabs', data: {
      agentProjectId: projectId, agentDocumentId: browserId, agentBackground: background,
      revision: background ? 3 : 2, activeTabId: 'atlas',
      tabs: [{ id: 'atlas', projectId, documentId: browserId, title: 'Coral atlas', active: true, visible: true,
        url: 'https://example.invalid/atlas', zoom: 1 }],
    } })
  }, background)
  await tabs(false)
  await page.waitForFunction(() => window.stores.browserStore.activeTab?.id === 'atlas')
  await page.locator('.browser-viewport .native-placeholder').waitFor()
  await shot('browser')
  await follow('edzet_get_document_blocks', { id: 'notes', from: 55 })
  await page.waitForFunction(() => {
    const node = [...document.querySelectorAll('p')].find(p => p.innerText === 'Observation 55')
    return node && node.getBoundingClientRect().top > 0 && node.getBoundingClientRect().bottom < innerHeight
  })
  await tabs(true)
  await page.locator('.browser-viewport .native-placeholder').waitFor({ state: 'hidden' })
  await shot('section')
  await follow('edzet_get_document_blocks', {}, 'Done')
}

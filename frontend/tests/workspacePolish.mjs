// Run with playwright-core on NODE_PATH, e.g. node --test frontend/tests/workspacePolish.mjs.
// Set EDZET_WORKSPACE_SCREENSHOTS to a directory under agentdocs to capture the visual matrix.
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'
import { assertRowSpacing } from './rowSpacing.mjs'

const { chromium } = createRequire(import.meta.url)('playwright-core')
const root = fileURLToPath(new URL('..', import.meta.url))
const output = process.env.EDZET_WORKSPACE_SCREENSHOTS
const body = `# Reading the lagoon

At first light the lagoon looked like a single sheet of glass. By low tide, three distinct bands had appeared along the eastern shore.

## Along the waterline

We walked from the pier to the point, stopping every fifty metres. The palest band was bare sand. Beyond it, the blades of a seagrass meadow bent in the current.

**East bank** was the only station where we found a continuous bed of seagrass. At the other two stations it grew in small, isolated patches.

## For the next survey

- Return at the same stage of the tide.
- Photograph each station from the shore.
- Compare the edge of the meadow with the June map.`
const files = [
  ['notes', 'note', 'Island field notes', body],
  ['board', 'canvas', 'Survey plan'],
  ['trail', 'browser', 'Field guide'],
  ['a', 'note', 'East bank'],
  ['b', 'note', 'North point'],
  ['c', 'note', 'South channel'],
  ['d', 'note', 'ކަނޑުފަޅު'],
  ['e', 'note', 'Tide records'],
].map(([id, kind, title, body = '']) => ({
  id,
  kind,
  title,
  body,
  projectId: 'lagoon',
  direction: 'auto',
  version: 1,
  updatedAt: '2026-06-18T01:00:00Z',
}))
const scene = {
  version: 1,
  meta: { background: 'dots', gridSize: 24 },
  objects: [
    {
      id: 'title',
      type: 'text',
      x: 80,
      y: 95,
      width: 600,
      height: 52,
      text: 'Lagoon survey',
      style: { fontFamily: 'serif', fontSize: 38 },
    },
    {
      id: 'caption',
      type: 'text',
      x: 80,
      y: 159,
      width: 600,
      height: 42,
      text: '18 June   /   Eastern shore   /   Low tide',
      style: { fontSize: 18 },
    },
    ...['North point', 'East bank', 'South channel'].flatMap((label, i) => {
      const x = 80 + i * 246
      return [
        {
          id: 'site' + i,
          type: 'shape',
          shape: 'rounded',
          x,
          y: 260,
          width: 210,
          height: 65,
          label,
          style: { fontSize: 17 },
        },
        {
          id: 'link' + i,
          type: 'connector',
          x: x + 105,
          y: 325,
          width: 1,
          height: 70,
          from: { x: x + 105, y: 325 },
          to: { x: x + 105, y: 395 },
          routing: 'straight',
          endArrow: 'arrow',
        },
        {
          id: 'note' + i,
          type: 'note',
          x,
          y: 395,
          width: 210,
          height: 176,
          text: [
            'Photograph the sand flats before the tide turns.',
            'Map the edge of the seagrass meadow.',
            'Measure depth along the channel at three points.',
          ][i],
          style: { noteColor: ['yellow', 'green', 'blue'][i], fontSize: 17 },
        },
      ]
    }),
  ],
}
const trail = {
  meta: { activeNode: 'n1', zoom: 1, appearance: 'system', viewport: 'responsive' },
  nodes: [
    { id: 'n1', parentId: '', active: true, title: 'Reading a lagoon', url: 'https://survey.example/lagoon' },
    { id: 'n2', parentId: 'n1', active: false, title: 'Tides and currents', url: 'https://survey.example/tides' },
    { id: 'n3', parentId: 'n1', active: false, title: 'Mapping seagrass', url: 'https://survey.example/seagrass' },
    { id: 'n4', parentId: '', active: false, title: 'Reef monitoring', url: 'https://atlas.example/reef' },
    { id: 'n5', parentId: '', active: false, title: 'ކަނޑުފަޅު', url: 'https://atlas.example/lagoon' },
  ],
  annotations: [
    {
      id: 'c1',
      node: 'n1',
      color: 'green',
      quote: 'The darkest patches are often seagrass.',
      body: 'Compare with the east bank photographs from June.',
    },
    {
      id: 'c2',
      node: 'n1',
      color: 'amber',
      quote: 'Follow the edge of the meadow.',
      body: 'Mark the last continuous patch before the channel.',
    },
    {
      id: 'c3',
      node: 'n1',
      color: 'blue',
      pageLevel: true,
      body: 'Add this guide to the reading list for the next survey.',
    },
  ],
}
const quota = (period, leftPercent, hours, group = '') => ({
  period,
  leftPercent,
  resetAt: new Date(Date.now() + hours * 3600000).toISOString(),
  group,
})
const usage = [
  {
    harness: 'codex',
    label: 'Codex',
    plan: 'Pro',
    available: true,
    quota: [quota('5h', 68, 2.25), quota('7d', 85, 109)],
  },
  {
    harness: 'claude',
    label: 'Claude',
    plan: 'Max',
    available: true,
    quota: [quota('5h', 42, 1.5), quota('7d', 18, 49)],
  },
  {
    harness: 'agy',
    label: 'Antigravity',
    plan: 'Local CLI',
    available: true,
    quota: [quota('5h', 96, 4.5, 'Gemini'), quota('7d', 72, 84, 'Gemini'), quota('7d', 57, 26, 'Claude & GPT')],
  },
]
const fixture = {
  projectId: 'lagoon',
  projectName: 'Lagoon survey',
  assets: ['lagoon.svg', 'shore.svg'].map(name => ({
    name, path: 'assets/' + name, kind: 'image', ext: '.svg', sizeBytes: 1024,
    mediaUrl: '/edzet-media/assets/' + name, modTime: '1',
  })),
  files,
  browserId: 'trail',
  trail,
  usage,
  boards: { board: { ...files[1], scene, readOnly: false, corrupt: false } },
}
test('Docked rails, panel geometry and browser presets in Light and Dark', async (t) => {
  const server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'node_modules/.vite-workspace-polish'),
    logLevel: 'error',
    define: { __EDZET_VERSION__: '"test"' },
    resolve: { alias: { '@lucide/svelte': resolve(root, 'src/lib/ui/icons/solarExports.ts') } },
    server: { host: '127.0.0.1', port: 0, hmr: false },
    plugins: [
      svelte(),
      {
        name: 'workspace-fixture',
        enforce: 'pre',
        resolveId(id) {
          if (/(?:^|\/)core\/capability(?:\.[jt]s)?$/.test(id) || id === './capability')
            return resolve(root, 'tests/remote/fixture.js')
        },
      },
    ],
  })
  t.after(() => server.close())
  await server.listen()
  const origin = 'http://127.0.0.1:' + server.httpServer.address().port
  const browser = await chromium.launch({ headless: true })
  t.after(() => browser.close())
  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({
      viewport: { width: 1580, height: 900 },
      deviceScaleFactor: output ? 2 : 1,
      reducedMotion: 'reduce',
      colorScheme: theme,
    })
    page.setDefaultTimeout(10000)
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.route('**/*', (route) =>
      route.request().url().startsWith(origin + '/') ? route.continue() : route.abort(),
    )
    await page.route('**/edzet-media/assets/*.svg*', route => route.fulfill({
      contentType: 'image/svg+xml',
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><rect width="120" height="60"/></svg>',
    }))
    await page.addInitScript(
      (value) => {
        window.fixture = value
      },
      { ...fixture, settings: [{ key: 'theme', value: theme, version: 1 }] },
    )
    await page.goto(origin, { timeout: 60000 })
    await page.waitForFunction(
      async () => {
        const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
        return studio.projectId && !studio.loading && !studio.switching
      },
      null,
      { timeout: 60000 },
    )
    await page.evaluate(async () => {
      const { studio } = await import('/src/lib/stores/workspace.svelte.ts')
      const { layout } = await import('/src/lib/stores/layout.svelte.ts')
      const { sharedUsage } = await import('/src/lib/stores/modelPicker.svelte.ts')
      const { appearance } = await import('/src/lib/appearance/index.svelte.ts')
      const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
      const { workspaceMode } = await import('/src/lib/stores/mode.svelte.ts')
      const { BROWSER_TAB_MODE: mode } = await import('/src/lib/browser/feature.svelte.ts')
      const { browserStore } = await import('/src/lib/stores/browser.svelte.ts')
      const tab = { pluginId: 'browser', label: 'Browser', title: 'Browser', slot: true }
      plugins.list = [{ id: 'browser', name: 'Browser', enabled: true }]
      plugins.workspaceTabs = [{ ...tab, id: 'browser', key: mode, mode }]
      workspaceMode.registerTab({ ...tab, id: mode })
      Object.assign(window, { studio, layout, sharedUsage, appearance, browserStore, workspaceMode, mode })
      if (layout.rightOpen) layout.toggleChat()
      await studio.selectDocument('notes')
    })
    const el = (s) => page.locator(s).first()
    const click = (s) => el(s).click()
    const boxes = (selector) =>
      page.locator(selector).evaluateAll((nodes) =>
        nodes.map((el) => {
          const { x, y, width, height } = el.getBoundingClientRect()
          return [x, y, width, height]
        }),
      )
    async function stable(selector, action) {
      const before = await boxes(selector)
      assert.ok(before.length, selector)
      await action()
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))))
      assert.deepEqual(await boxes(selector), before, selector + ' shifted')
    }
    const rail = '.masthead .masthead-group > button'
    const expand = () => click('.masthead .rail-toggle')
    const header =
      '.rail-header:visible,.dock-header:visible,.document-header:visible,.tool-header:visible,.browser-toolbar-wrap:not(.compact):visible,.pages-header:visible,.ann-top:visible,.chat-header:visible'
    async function shot(name, selector, hover = false) {
      if (!hover) await page.mouse.move(0, 0)
      await page.evaluate(() => document.fonts.ready)
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))))
      for (const [, y, , height] of await boxes(header)) {
        assert.equal(height, 44, name)
        if (!name.startsWith('stack') && !name.startsWith('side')) assert.equal(y, 0, name)
      }
      const over = await page
        .locator(
          '.context-tools,.canvas-options,.opt-row,.usage-panel-root,.controls-panel,.ann-panel,.ann-top,.pages-header,.pages,.emulation-bar,.ann-header,.browser-toolbar,.opt-chip,.ui-row',
        )
        .evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.className))
      assert.deepEqual(over, [], name + ' overflow')
      if (!output) return
      await (selector ? el(selector) : page).screenshot({
        path: resolve(output, name + '-' + theme + '.png'),
        animations: 'disabled',
      })
    }
    async function checkRail(mode, width) {
      assert.equal(await el('.masthead').getAttribute('data-rail-context'), mode)
      assert.equal((await el('.masthead').boundingBox()).width, width)
      await assertRowSpacing(page.locator('.context-tools > button:visible'), mode)
      const b = await el('#controls-toggle').boundingBox()
      const bar = await el('.app > [data-recorder-hud="true"]').boundingBox()
      assert.deepEqual(bar, { x: 0, y: page.viewportSize().height - 28, width: page.viewportSize().width, height: 28 })
      assert.equal(b.y + b.height, bar.y - 6)
    }
    const setHeight = (height) => page.setViewportSize({ width: 1581, height })
    const options = '[data-canvas-options-panel]'
    const controls = '[data-controls-panel]'
    await el('.app[data-theme="' + theme + '"]').waitFor()
    await checkRail('document', 40)
    await page.evaluate(() => {
      studio.cards = [...studio.cards, ...['Reef atlas', 'Field journal'].map((name, i) => ({
        path: '/demo/' + name, active: false, missing: false, projectId: 'archive' + i, name, documents: 12 + i,
      }))]
    })
    const left = '.left-rail'
    const pins = '.left-rail button, .right-rail button'
    const usageRail = '.left-rail [data-panel="usage"]'
    const projects = '.left-rail #files-toggle'
    const collapse = '.left-rail .rail-toggle'
    const split = '[aria-label="Resize stacked left panels"]'
    assert.equal(await page.locator('.left-rail #controls-toggle').count(), 1)
    assert.equal(await page.locator('.masthead #controls-toggle, .masthead-lead').count(), 0)
    assert.equal((await el(left).boundingBox()).width, (await el('.right-rail').boundingBox()).width)
    await assertRowSpacing(page.locator('.left-rail > .rail-button'), 'Left rail')
    await t.test('Panel layout stacks Projects above Usage in ' + theme, async () => {
      const items = page.getByRole('menuitem')
      async function stackFrom(panel, label) {
        await click(`[data-dock="${panel}"] .panel-layout-btn`)
        assert.equal(await items.first().innerText(), label)
        await page.getByRole('menuitem', { name: label, exact: true }).click()
        await el(split).waitFor()
        const panels = page.locator('.dock-column [data-dock]')
        assert.deepEqual(await panels.evaluateAll(nodes => nodes.map(node => node.dataset.dock)), ['files', 'usage'])
        const [top, bottom] = await boxes('.dock-column [data-dock]')
        assert.equal(top[0], bottom[0])
        assert.equal(top[2], bottom[2])
        assert.ok(top[1] + top[3] <= bottom[1] + 1) // Stacked cells share a 1px border.
      }

      await stackFrom('files', 'Stack Usage below')
      await click(usageRail)
      await stackFrom('usage', 'Stack Projects above')
      await page.evaluate(() => layout.close('usage'))
      await stackFrom('files', 'Stack Usage below')
      for (const edge of ['right', 'bottom', 'top']) {
        await page.evaluate(edge => layout.dockPanel('usage', edge), edge)
        await stackFrom('files', 'Stack Usage below')
      }
      await page.evaluate(() => {
        layout.dockPanel('usage', 'right')
        layout.close('usage')
        layout.selectRight('chat')
      })
      await click('[aria-label="Chat panel layout"]')
      await page.getByRole('menuitem', { name: 'Stack with Usage', exact: true }).click()
      assert.deepEqual(await page.evaluate(() => [...layout.rightStack]), ['usage', 'chat'])
      await page.evaluate(() => {
        layout.dock('usage', 'left', 'controls', true)
        layout.close('usage')
        layout.rightOpen = false
      })
    })
    await stable(pins, () => el(usageRail).hover())
    await stable(pins, () => click(usageRail))
    await checkHalo(usageRail)
    assert.equal(await page.locator('[data-dock="files"]').count(), 0)
    await el('[data-dock="usage"]').waitFor()
    await shot('usage-solo')
    await stable(pins, () => click(usageRail))
    assert.equal(await el(collapse).getAttribute('aria-expanded'), 'false')
    await stable(pins, () => click(projects))
    await stable(pins, () => el(usageRail).click({ modifiers: ['Shift'] }))
    await el('.provider-item').waitFor()
    await checkHalo(projects)
    await checkHalo(usageRail)
    const stacked = '.dock-column [data-dock]'
    const initial = await boxes(stacked)
    assert.equal(initial.length, 2)
    assert.equal(initial[0][0], initial[1][0])
    assert.equal(initial[0][2], initial[1][2])
    assert.ok(initial[0][1] < initial[1][1])
    await el(split).press('ArrowDown')
    const resized = await boxes(stacked)
    assert.ok(resized[0][3] > initial[0][3] && resized[1][3] < initial[1][3])
    await shot('stack-left')
    await stable(pins, () => click(collapse))
    assert.equal(await page.locator('[data-left-slot], .masthead-lead').count(), 0)
    assert.equal((await el('.document-header').boundingBox()).y, 0)
    assert.equal((await el('.masthead').boundingBox()).x, (await el(left).boundingBox()).width)
    await shot('collapsed-left')
    await stable(pins, () => click(collapse))
    assert.deepEqual(await boxes(stacked), resized)
    await click('[data-dock="usage"] .panel-layout-btn')
    await click('[role="menuitem"]:has-text("Unstack to column")')
    assert.equal(await page.locator(split).count(), 0)
    await click('[data-dock="usage"] .panel-layout-btn')
    await click('[role="menuitem"]:has-text("Stack below Projects")')
    await el(split).waitFor()
    await el(usageRail).click({ modifiers: ['Shift'] })
    assert.equal(await page.locator('[data-dock="usage"]').count(), 0)
    await page.evaluate(() => layout.unstackLeft('usage'))
    await stable(pins, () => click(projects))
    await stable(pins, () => click('.left-rail #controls-toggle'))
    await checkHalo('#controls-toggle')
    await el(controls).waitFor()
    await stable(pins, () => click(projects))
    await el(usageRail).dragTo(el('[data-dock="files"]'), { targetPosition: { x: 90, y: 760 } })
    await el(split).waitFor()
    await click('[data-dock="usage"] .dock-controls button:last-child')
    assert.equal(await page.evaluate(() => document.activeElement.id), 'usage-rail-toggle')
    const dictionaryKey = 'plugin:dhivehi-thaana:dictionary'
    await page.evaluate(async key => {
      const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
      plugins.list = [...plugins.list, { id: 'dhivehi-thaana', enabled: true }]
      plugins.panels = [...plugins.panels, { key, dockId: key, title: 'Dhivehi Dictionary', icon: 'BookOpen', pluginId: 'dhivehi-thaana' }]
      layout.register(key, 'right', false)
      layout.unstackLeft('usage')
      layout.dockPanel(key, 'left')
    }, dictionaryKey)
    const dictionary = '.left-rail [data-panel="' + dictionaryKey + '"]'
    await checkHalo(dictionary)
    await el(dictionary).click({ modifiers: ['Shift'] })
    await el(dictionary).click({ modifiers: ['Shift'] })
    await el(split).waitFor()
    await shot('stack-dictionary')
    await page.evaluate(async key => {
      const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
      layout.unregister(key)
      plugins.panels = plugins.panels.filter(panel => panel.key !== key)
      plugins.list = plugins.list.filter(plugin => plugin.id !== 'dhivehi-thaana')
    }, dictionaryKey)
    assert.equal(await page.locator(dictionary).count(), 0)
    await page.setViewportSize({ width: 360, height: 740 })
    await el(collapse + '[aria-expanded="false"]').waitFor()
    for (const [button, panel] of [[projects, 'files'], [usageRail, 'usage'], ['#controls-toggle', 'controls']]) {
      await stable(pins, () => click(button))
      const box = await el('[data-dock="' + panel + '"]').boundingBox()
      assert.ok(box.x >= 40 && box.x + box.width <= 320, panel + ' fits between both rails')
      await shot('mobile-' + panel)
    }
    await click('#usage-toggle')
    await el('[data-dock="usage"]').waitFor()
    assert.equal(await page.locator('[data-dock="controls"]').count(), 0)
    await click(collapse)
    await shot('mobile-collapsed')
    await page.setViewportSize({ width: 1580, height: 900 })
    await click(projects)
    const add = page.locator('.project-head .card-new')
    await page.mouse.move(0, 0)
    assert.equal(await add.count(), 3)
    for (const button of await add.all()) {
      assert.equal(await button.evaluate(el => {
        const r = el.getBoundingClientRect()
        return el.checkVisibility({ checkOpacity: true }) && el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
      }), true)
    }
    await shot('projects', '[data-dock="files"]')
    await click('.folder-tab:nth-child(2)')
    await page.waitForFunction(() => document.querySelector('.asset-thumb img')?.naturalWidth > 0)
    const grid = await boxes('.asset-card')
    assert.equal(grid.length, 2)
    assert.equal(grid[0][1], grid[1][1])
    assert.equal(await el('.asset-thumb img').evaluate(img => getComputedStyle(img).objectFit), 'contain')
    const metadata = () => el('.asset-meta').evaluate(el => getComputedStyle(el).opacity)
    assert.equal(await metadata(), '0')
    await stable('.asset-card', () => el('.asset-preview').hover())
    assert.equal(await metadata(), '1')
    await shot('asset-hover', '[data-dock="files"]', true)
    await click('.folder-tab:first-child')
    await stable('.project-head, .project-title, .project-actions button', () => add.nth(1).hover())
    await shot('project-hover', '[data-dock="files"]', true)
    await page.mouse.move(0, 0)
    await stable('.project-head, .project-title, .project-actions button', () => add.nth(1).focus())
    await page.keyboard.press('Enter')
    await el('.ft-menu').waitFor()
    await shot('project-add')
    await page.keyboard.press('Escape')
    await el('.ft-menu').waitFor({ state: 'hidden' })
    await stable(pins + ', ' + rail, () => click('#controls-toggle'))
    await stable(controls + ' button, ' + rail, () => click('#usage-toggle'))
    await el('.provider-item').waitFor()
    await shot('docs')
    await stable('.folder-tab', () => click('.folder-tab:nth-child(3)'))
    await stable('.folder-tab', () => click('.folder-tab:first-child'))
    await expand()
    await checkRail('document', 164)
    await assertRowSpacing(page.locator('.controls-section:first-child .ui-row'), 'Panel controls')
    await el('.controls-section:first-child .ui-row:nth-child(3)').hover()
    await shot('docs-expanded', '.workspace', true)
    await expand()
    await page.evaluate(() => {
      layout.resize('usage', 220)
      sharedUsage.entries = []
      sharedUsage.loading = true
    })
    await shot('loading', '[data-dock="usage"]')
    await page.evaluate(() => {
      sharedUsage.loading = false
    })
    await shot('empty', '[data-dock="usage"]')
    await page.evaluate(() => {
      sharedUsage.failed = true
    })
    await shot('failed', '[data-dock="usage"]')
    await page.evaluate(() => {
      sharedUsage.failed = false
      sharedUsage.entries = fixture.usage
    })
    await click('.provider-item .hide')
    await click('.provider-item .hide')
    await assertRowSpacing(page.locator('.hidden-providers .restore'), 'Restore')
    await shot('hidden', '[data-dock="usage"]', true)
    await page.setViewportSize({width:1580, height:478})
    await el('[data-dock="controls"] .dock-content').evaluate(e=>e.scrollTop=e.scrollHeight)
    await shot('controls-end', '[data-dock="controls"]')
    await page.setViewportSize({width:1580, height:900})
    await click('#usage-toggle')
    await click('#controls-toggle')
    await page.evaluate(() => layout.toggleChat())
    await el('.chat-header:visible').waitFor()
    async function checkHalo(selector) {
      const [halo, bar] = await el(selector).evaluate(node => [
        getComputedStyle(node, '::before').backgroundImage, getComputedStyle(node, '::after').content,
      ])
      assert.match(halo, /radial-gradient/)
      assert.equal(bar, 'none')
    }
    await checkHalo('#chat-toggle')
    await shot('chat', '.right-rail')
    await page.evaluate(() => layout.toggleChat())
    await page.evaluate(async () => {
      const url = fixture.trail.nodes[0].url
      fixture.boards.board.scene.objects.push({
        id: 'web', type: 'card', cardKind: 'url', url, title: 'Lagoon', x: 80, y: 596, width: 320, height: 180,
        target: { snapshotAsset: 'assets/lagoon.svg' },
      })
      fixture.previews = { web: {
        status: 'ok', cardKind: 'url', title: 'Lagoon',
        url: { url, host: 'survey.example', snapshotUrl: '/edzet-media/assets/lagoon.svg' },
      } }
      await studio.selectDocument('board')
      browserStore.tabs = [{ id: 'atlas', documentId: 'trail', title: 'Lagoon', url, zoomFactor: 1 }]
    })
    await click('[data-tool="canvas-options"]')
    await el('.canvas-surface').waitFor()
    await checkRail('canvas', 40)
    await el('.snapshot-action').waitFor()
    await stable('.web-card-actions button', () => el('.snapshot-action').hover())
    await el('.ui-tooltip').waitFor()
    assert.ok(await el('.snapshot-action').evaluate(button => {
      const { color, backgroundColor } = getComputedStyle(button)
      return button.matches(':hover') && backgroundColor.startsWith('rgb(') && color !== backgroundColor
    }))
    await page.mouse.move(0, 0)
    await setHeight(478)
    const scrollRail = async (position) =>
      el('.context-tools').evaluate((node, position) => {
        if (node.scrollHeight <= node.clientHeight) throw Error('Expected a scrollable tool group')
        node.scrollTop = position === 'end' ? node.scrollHeight : 0
      }, position)
    await stable('#controls-toggle', () => scrollRail('end'))
    await shot('short-collapsed', '.masthead')
    await expand()
    await scrollRail('start')
    await checkRail('canvas', 164)
    assert.ok(await el('[data-tool="canvas-options"]').evaluate(button =>
      parseFloat(getComputedStyle(button, '::before').width) >= button.clientWidth))
    await stable('#controls-toggle', () => scrollRail('end'))
    await shot('short-expanded', '.masthead')
    await setHeight(900)
    await el('.context-tools').evaluate((e) => (e.scrollTop = 0))
    await stable(rail, () => click('[data-canvas-tool="pen"]'))
    assert.equal(await page.locator('.canvas-workspace .toolbar-stack, .canvas-workspace .tool-pill').count(), 0)
    await shot('canvas')
    await click(collapse)
    await checkRail('canvas', 164)
    assert.equal(await page.locator('[data-left-slot]').count(), 0)
    await shot('canvas-left-collapsed')
    await click(collapse)
    await el(options).waitFor()
    await el('[aria-label="Board background"] button:nth-child(2)').hover()
    await shot('hover-options', '[data-dock="canvas-options"]', true)
    await page.evaluate(() => {
      layout.resize('files', 260)
      layout.stackLeft('tools', 'files', 'top')
    })
    await el('[data-dock="canvas-options"].stacked').waitFor()
    assert.equal((await el('[data-dock="canvas-options"]').boundingBox()).width, 260)
    await shot('stack-narrow', '[data-dock="canvas-options"]')
    await el('#workspace-tool .dock-content').evaluate((e) => (e.scrollTop = e.scrollHeight))
    await shot('stack-end', '[data-dock="canvas-options"]')
    const dockBottomGap = await el('#workspace-tool .dock-content').evaluate((dock) =>
      dock.getBoundingClientRect().bottom - dock.querySelector('[data-canvas-options-panel]').getBoundingClientRect().bottom,
    )
    assert.ok(dockBottomGap >= 6, 'Last option must clear the panel frame')
    await page.evaluate(() => {
      layout.unstackLeft('tools')
      layout.resize('files', 244)
      layout.resize('tools', 276)
    })
    for (const label of [
      'Board background',
      'Pen color',
      'Pen stroke width',
      'Sticky note color',
      'Shape kind',
      'Shape palette',
      'Connector routing',
      'Connector end arrow',
    ]) {
      await stable(options + ' button', () => click('[aria-label="' + label + '"] button:nth-child(2)'))
    }
    await shot('changed', '[data-dock="canvas-options"]')
    await click('[data-canvas-tool="select"]')
    await el('.canvas-stage[aria-label="Infinite canvas viewport"]').click({ position: { x: 161, y: 115 } })
    await el('[aria-label="Text size"]').waitFor()
    await stable(options + ' button', () => click('[aria-label="Text size"] button:nth-child(3)'))
    await stable(options + ' button', () => click('[aria-label="Font family"] button:nth-child(2)'))
    await el('#workspace-tool .dock-content').evaluate((e) => (e.scrollTop = e.scrollHeight))
    await shot('selection', '[data-dock="canvas-options"]')
    await click('.folder-tab:nth-child(2)')
    await el('.asset-preview').dragTo(el('.canvas-surface'), { targetPosition: { x: 550, y: 220 } })
    await el('.media-img-body img').waitFor()
    await click('.folder-tab:first-child')
    await page.evaluate(async () => {
      layout.selectTool(null)
      await studio.selectDocument('trail')
      workspaceMode.set(mode)
      browserStore.activeFile = { ...fixture.files[2], ...fixture.trail }
      browserStore.tabs = [
        {
          id: 'atlas',
          projectId: 'lagoon',
          documentId: 'trail',
          title: 'Reading a lagoon',
          active: true,
          visible: true,
          url: fixture.trail.nodes[0].url,
          zoomFactor: 1,
          viewportPreset: 'responsive',
          canGoBack: true,
        },
      ]
      browserStore.activeTabId = 'atlas'
      browserStore.workspaceTrailOpen = false
    })
    await t.test('Activity and recording controls reserve one stable row in ' + theme, async () => {
      await page.evaluate(() => layout.selectRight('chat'))
      await el('.native-placeholder').waitFor()
      await el('.composer:visible').waitFor()
      await showGuide()
      await page.evaluate(() => document.fonts.ready)
      const shell = '.workspace-region, .left-rail, .right-rail, .native-placeholder, .composer:visible, .activity-strip'
      const controls = '.activity-strip button'
      const capture = (state, hideFloatingHud = false) => page.evaluate(async ({ state, hideFloatingHud }) => {
        const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
        const { recorderStore } = await import('/src/lib/recorder/store.svelte.ts')
        recorderStore.state = { ...recorderStore.state, state, hideFloatingHud }
        const active = state === 'recording'
        const key = 'plugin:recorder:controls'
        layout.register(key, 'right')
        plugins.panels = [{
          key, dockId: key, pluginId: 'recorder', title: 'Screen Recorder', active,
          icon: active ? 'CircleDot' : state === 'paused' ? 'Pause' : 'Video',
          tone: active ? 'danger' : state === 'paused' ? 'accent' : 'default',
        }]
        plugins.activityIndicators = state === 'idle' ? [] : [{
          key: 'recorder:activity:live', pluginId: 'recorder', visible: true, active,
          icon: active ? 'CircleDot' : 'Pause', tone: active ? 'danger' : 'accent',
          label: active ? 'Recording 02:44' : 'Paused 02:44', onClick() {},
          actions: [
            active ? { id: 'pause', icon: 'Pause', label: 'Pause' } : { id: 'resume', icon: 'Play', label: 'Resume', tone: 'accent' },
            { id: 'stop', icon: 'Square', label: 'Stop', tone: 'danger' },
          ],
        }]
      }, { state, hideFloatingHud })
      const recorderRail = () => el('.right-rail [aria-label="Screen Recorder"]').evaluate(button => ({
        icon: button.querySelector('svg').innerHTML,
        active: button.classList.contains('indicator-active'),
        tone: button.dataset.tone,
      }))
      await capture('idle')
      const idleRail = await recorderRail()
      const idle = await boxes(shell)
      assert.equal(idle.length, 6)
      for (const [, y, , height] of idle.slice(0, -1)) assert.ok(y + height <= idle.at(-1)[1])
      await stable(shell, () => page.evaluate(async () => {
        const { presence } = await import('/src/lib/stores/presence.svelte.ts')
        presence.start('survey', 'chat', 'codex', { projectId: studio.projectId, documentId: 'trail' })
        presence.recordBrowserTarget(studio.projectId, 'trail', 'Island field guide', 'atlas')
      }))
      await stable(shell + ', .agents > button', () => capture('recording'))
      const liveRail = await recorderRail()
      assert.equal(liveRail.tone, 'danger')
      assert.equal(liveRail.active, true)
      assert.notEqual(liveRail.icon, idleRail.icon)
      await shot('dedicated-bottom-bar')
      await stable(controls, () => click('.agents > .agent-follow'))
      await stable(controls, () => click('.agents > .agent-follow'))
      await el('.recorder .activity-action').focus()
      await stable(shell + ', ' + controls + ', .phase-icon, .phase', () => capture('paused'))
      assert.equal(await page.evaluate(() => document.activeElement.getAttribute('aria-label')), 'Resume')
      assert.equal((await recorderRail()).tone, 'accent')
      await capture('paused', true)
      assert.deepEqual(await recorderRail(), idleRail)
      assert.equal(await page.locator('[data-recorder-hud]').count(), 0)
      await capture('recording', true)
      assert.deepEqual(await recorderRail(), idleRail)
      assert.equal(await page.locator('[data-recorder-hud]').count(), 0)
      assert.equal((await el('.workspace-region').boundingBox()).height, idle[0][3] + 28)
      await capture('idle', true)
      await page.evaluate(async () => {
        const { presence } = await import('/src/lib/stores/presence.svelte.ts')
        const { plugins } = await import('/src/lib/plugins/runtime.svelte.ts')
        layout.unregister('plugin:recorder:controls')
        plugins.panels = []
        delete presence.runs.survey
      })
      assert.deepEqual(await boxes(shell), idle)
      await page.evaluate(() => layout.toggleChat())
    })
    await click('[data-browser-tool="notes"]')
    await el('.ann-top').waitFor()
    await checkRail('browser', 164)
    const browserGeometry = rail + ', .browser-toolbar-wrap,.address-form,.ann-top,.ann-header,.scope-btn,.quiet-btn'
    await stable(browserGeometry, () => click('.scope-btn:nth-child(2)'))
    await stable(browserGeometry, () => click('.scope-btn:first-child'))
    await stable(browserGeometry, () => click('.quiet-btn'))
    await stable(browserGeometry, () => click('.quiet-btn'))
    await stable(browserGeometry, () => page.evaluate(() => (browserStore.pinModeActive = true)))
    await shot('pin', '.browser-toolbar-wrap')
    await shot('pin-notes', '.ann-top')
    await stable(browserGeometry, () => page.evaluate(() => (browserStore.pinModeActive = false)))
    await shot('desktop', '.masthead')
    async function showGuide() {
      // Substitute a local page at the native anchor, as the Electron subview is absent in Chromium.
      if (!output) return
      await el('.native-placeholder').evaluate((node, theme) => {
          const frame = document.createElement('iframe')
          frame.title = 'Local field guide'
          frame.style.cssText = 'display:block;border:0;width:100%;height:100%'
          frame.srcdoc = `<!doctype html><meta name="viewport" content="width=device-width"><style>
      :root{color-scheme:${theme};background:light-dark(#fff,#191e22);color:light-dark(#172323,#e9efef);--ink:light-dark(#076654,#7bd8b6)}
      body{max-width:590px;margin:0 auto;padding:0 24px 40px;font:16px/1.53 system-ui}
      header{display:flex;justify-content:space-between;border-bottom:1px solid #7885;align-items:center;padding:18px 0;font:600 14px system-ui}
      small{color:var(--ink);font:600 11px system-ui;letter-spacing:1.3px;text-transform:uppercase}
      h1,h2{font:500 39px/1.08 Georgia,serif;letter-spacing:-1.2px;margin:12px 0 16px}h2{font-size:25px;letter-spacing:-.5px;margin-top:28px}
      main{margin-top:30px}p{margin:0 0 20px}svg{display:block;width:100%;border-radius:4px}
      figcaption{font-size:12px;margin-top:8px;opacity:.75}footer{margin-top:30px;border-top:1px solid #7885;padding-top:18px;color:var(--ink);font:500 14px system-ui}
      </style><header>Island field guide <small>03 / 08</small></header>
      <main><small>Coastal habitats</small><h1>Reading a lagoon</h1>
      <p>A lagoon can look uniform from the shore. At low tide, pale sand gives way to dark patches of green.</p>
      <svg viewBox="0 0 360 196" xmlns="http://www.w3.org/2000/svg">
      <defs><linearGradient id="sea" x2=".9" y2=".6"><stop stop-color="#124d59"/><stop offset="1" stop-color="#218e91"/></linearGradient>
      <path id="isle" d="M-109 7Q-95 -52 -26 -50T82 -30Q125 -7 94 18T6 46T-78 40Q-119 36 -109 7Z"/>
      </defs><path fill="url(#sea)" d="M0 0H360V196H0Z"/>
      <g transform="translate(180,100) rotate(-15)"><use href="#isle" fill="none" stroke="#96e8dd" stroke-width=".6" opacity=".5" transform="scale(1.82)"/><use href="#isle" fill="none" stroke="#c7fff1" stroke-dasharray="3 3" opacity=".6" transform="scale(1.55)"/>
      <use href="#isle" fill="#4fc1ae" stroke="#ace3ce" stroke-width="1.2" transform="scale(1.34)"/>
      <use href="#isle" fill="#8edac3" transform="scale(1.19)"/><use href="#isle" fill="#f7e5b6" transform="scale(.91 .84)"/>
      <use href="#isle" fill="#659f69" transform="translate(-4 0) scale(.77 .63)"/><use href="#isle" fill="#28684e" transform="translate(-8 -2) scale(.63 .46)"/>
      </g><g fill="white" font-size="10" text-anchor="middle"><text x="332" y="24">N</text><path d="M332 29l-5 17 5-3 5 3Z"/></g></svg>
      <figcaption>Fig. 1 &nbsp; / &nbsp; Reef, lagoon and sand bank</figcaption>
      <h2>Along the waterline</h2><p>The darkest patches are often seagrass. Follow the edge of the meadow. Where it breaks into smaller patches, look for a change in depth.</p>
      <footer>Next chapter &nbsp; → &nbsp; Tides and currents</footer></main>`
          const loaded = new Promise(resolve => frame.onload = () => resolve())
          node.replaceChildren(frame)
          return loaded
        }, theme)
    }
    const pagesButton = '[data-browser-tool="pages"]'
    async function checkPages() {
      await el('[data-browser-bubbles]').waitFor()
      assert.equal(await el(pagesButton).getAttribute('aria-pressed'), 'true')
      assert.equal(await page.locator('.browser-sidebar').count(), 0)
      assert.equal(await page.locator('[data-browser-bubbles] [aria-label="Browser tools"]').count(), 0)
      if (await page.locator('.masthead.docked').count()) await checkHalo(pagesButton)
      // Match the measured anchor and its neighbours in the same frame as the bounds push.
      await page.waitForFunction(() => {
        const b = browserStore.lastBounds
        const r = document.querySelector('.native-placeholder')?.getBoundingClientRect()
        if (!b || !r || !b.width || !b.height) return false
        return ['x', 'y', 'width', 'height'].every(key => Math.abs(b[key] - r[key]) < 1) &&
          [...document.querySelectorAll('.ann-panel')].every(panel => {
            const { left, right, top, bottom } = panel.getBoundingClientRect()
            return right <= b.x || left >= b.x + b.width || bottom <= b.y || top >= b.y + b.height
          })
      })
    }
    await click(pagesButton)
    await checkPages()
    await assertRowSpacing(page.locator('[data-trail-node]'), 'Trail pages')
    await shot('trail-hover', '[data-browser-bubbles]', true)
    await assertRowSpacing(page.locator('.ann-card'), 'Page notes')
    for (const tool of ['pin-note', 'extensions', 'view'])
      await el('[data-browser-tool="' + tool + '"]').waitFor()
    await showGuide()
    await shot('polish-wave-c')
    await expand()
    await checkPages()
    await shot('desktop-collapsed', '.masthead')
    await click(collapse)
    await checkRail('browser', 40)
    assert.equal((await el('.browser-toolbar-wrap').boundingBox()).y, 0)
    await shot('browser-left-collapsed')
    await click(collapse)
    await page.setViewportSize({ width: 1840, height: 900 })
    await page.evaluate(() => {
      layout.dock('usage', 'right')
      layout.open('usage')
    })
    await el('.provider-item').waitFor()
    await checkHalo('.right-rail .rail-button.active')
    await checkPages()
    await shot('both-rails')
    await click(usageRail)
    assert.equal(await page.evaluate(() => layout.visible('usage')), false)
    await click(usageRail)
    assert.equal(await page.evaluate(() => layout.panelZone('usage')), 'right')
    await el('.provider-item').waitFor()
    await page.evaluate(() => layout.close('usage'))
    await expand()
    await click('[data-browser-bubbles] [aria-label="Move or collapse pages"]')
    assert.equal(await el(pagesButton).getAttribute('aria-pressed'), 'false')
    await click(pagesButton)
    await page.setViewportSize({ width: 1840, height: 900 })
    for (const [preset, width] of [
      ['tablet', 768],
      ['mobile', 390],
    ]) {
      await stable(browserGeometry, () => click('[data-browser-viewport="' + preset + '"]'))
      const surface = el('.native-placeholder')
      const b = await surface.boundingBox(),
        stage = await el('.emulation-stage').boundingBox()
      assert.equal(b.width, width)
      assert.ok(Number.isInteger(b.x))
      assert.ok(Math.abs((b.x - stage.x) * 2 + width - stage.width) <= 1)
      assert.equal(await el('[data-browser-viewport="' + preset + '"]').getAttribute('aria-pressed'), 'true')
      await checkPages()
      await showGuide()
      await shot(preset === 'mobile' ? 'browser' : 'tablet')
      await expand()
      await checkRail('browser', 40)
      await shot(preset + '-collapsed', '.masthead')
      await expand()
    }
    await page.evaluate(() => appearance.set('notes-width', 260))
    await shot('notes-narrow', '.ann-panel')
    await stable(browserGeometry, () => click('.quiet-btn'))
    await stable(browserGeometry, () => click('.scope-btn:nth-child(2)'))
    await shot('trail-narrow', '.ann-panel')
    await stable(browserGeometry, () => click('.emulation-reset'))
    assert.equal(await page.locator('.emulation-stage').count(), 0)
    await page.evaluate(() => {
      browserStore.activeFile = {
        ...browserStore.activeFile,
        annotations: [...fixture.trail.annotations, {
          id: 'c4', node: 'n1', color: 'rose', unanchored: true, body: 'Check the tide table for this transect.',
        }],
      }
    })
    await el('.ann-card.unanchored').waitFor()
    assert.equal(await page.locator('.ann-card').evaluateAll(cards => cards.every(card => {
      const style = getComputedStyle(card)
      const dot = getComputedStyle(card.querySelector('.ann-meta'), '::before')
      return style.borderWidth === '1px' && style.borderColor === style.borderTopColor &&
        dot.width === '7px' && dot.height === '7px' && parseFloat(dot.borderRadius) >= 3.5
    })), true)
    await shot('unanchored', '.ann-panel')
    await page.setViewportSize({ width: 620, height: 900 })
    await el(pagesButton + '[aria-pressed="false"]').waitFor()
    await click(pagesButton)
    await el('.browser-workspace.stacked').waitFor()
    await checkPages()
    await showGuide()
    await shot('stack-browser', '.browser-workspace')
    await page.setViewportSize({ width: 1580, height: 900 })
    await el('.browser-workspace:not(.stacked) [data-browser-bubbles]').waitFor()
    await checkPages()
    await click('[aria-label="Move browser to panel"]')
    await click('[role="menuitem"]:has-text("Center Split")')
    await el('.browser-side-pane').waitFor()
    assert.equal(await el(pagesButton).getAttribute('aria-pressed'), 'false')
    await click(pagesButton)
    await checkPages()
    await showGuide()
    await shot('side', '.browser-side-pane')
    await page.evaluate(() => browserStore.setSidePaneWidth(360))
    await el('.browser-side-pane .browser-stage.stacked').waitFor()
    await checkPages()
    await showGuide()
    await shot('side-stacked', '.browser-side-pane')
    await click('[data-browser-bubbles] [aria-label="New branch"]')
    await el('[aria-current="page"] .page-title:text-is("New Tab")').waitFor()
    await click('[data-browser-bubbles] [aria-label="Move or collapse pages"]')
    assert.equal(await el(pagesButton).getAttribute('aria-pressed'), 'false')
    assert.deepEqual(errors, [])
    await page.close()
  }
})

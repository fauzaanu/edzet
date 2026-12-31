// Headless tests for Plugins 3.0 live activity indicators, PanelHandle.update(),
// WorkingAgentIndicator rendering, and bundled Screen Recorder state synchronization.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { ALL, manifest, startHarness } from './pluginHarness.mjs'

const readRepo = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

let h
let render
let WorkingAgentIndicator
let presence
let layout

before(async () => {
  h = await startHarness('plugin-indicators')
  ;({ render } = await h.load('svelte/server'))
  WorkingAgentIndicator = (await h.load('/src/lib/ai/WorkingAgentIndicator.svelte')).default
  ;({ presence } = await h.load('/src/lib/stores/presence.svelte.ts'))
  ;({ layout } = await h.load('/src/lib/stores/layout.svelte.ts'))

  h.sources.demo = {
    'index.js': `
      export function activate(api) {
        globalThis.__demo = { api }
      }
    `,
  }
  h.sources.bare = {
    'index.js': `
      export function activate(api) {
        globalThis.__bare = { api }
      }
    `,
  }
  h.sources.recorder = {
    'index.js': readRepo('../../internal/plugins/bundled/recorder/index.js'),
  }
})

after(async () => {
  await h?.server.close()
})

test('ui.registerActivityIndicator checks ui:chrome permission, validates inputs, updates, disposes, and cleans up on disable', async () => {
  await h.use(
    manifest('demo', { icon: 'Sparkles' }),
    manifest('bare', { permissions: ALL.filter(p => p !== 'ui:chrome') }),
  )

  assert.throws(
    () => globalThis.__bare.api.ui.registerActivityIndicator({ id: 'live', label: 'Running' }),
    /needs the "ui:chrome" permission/,
  )

  const ui = globalThis.__demo.api.ui

  // Validation checks
  assert.throws(() => ui.registerActivityIndicator({ id: 'Bad Id', label: 'Running' }), /id/)
  assert.throws(() => ui.registerActivityIndicator({ id: 'empty', label: '   ' }), /1 to 60/)
  assert.throws(() => ui.registerActivityIndicator({ id: 'long', label: 'x'.repeat(61) }), /1 to 60/)
  assert.throws(() => ui.registerActivityIndicator({ id: 'tone', label: 'Ok', tone: 'purple' }), /tone/)
  assert.throws(() => ui.registerActivityIndicator({
    id: 'too-many',
    label: 'Ok',
    actions: [
      { id: 'a', label: 'A', onClick() {} },
      { id: 'b', label: 'B', onClick() {} },
      { id: 'c', label: 'C', onClick() {} },
      { id: 'd', label: 'D', onClick() {} },
    ],
  }), /at most 3/)
  assert.throws(() => ui.registerActivityIndicator({
    id: 'dup-action',
    label: 'Ok',
    actions: [
      { id: 'a', label: 'A', onClick() {} },
      { id: 'a', label: 'B', onClick() {} },
    ],
  }), /Duplicate/)
  assert.throws(() => ui.registerActivityIndicator({
    id: 'bad-action',
    label: 'Ok',
    actions: [{ id: 'a', label: 'A', tone: 'green', onClick() {} }],
  }), /tone/)
  assert.throws(() => ui.registerActivityIndicator({
    id: 'no-fn',
    label: 'Ok',
    actions: [{ id: 'a', label: 'A' }],
  }), /function/)

  const clicks = []
  const handle = ui.registerActivityIndicator({
    id: 'sync',
    label: 'Syncing vault',
    tooltip: 'Uploading changes',
    icon: 'RefreshCw',
    tone: 'accent',
    active: true,
    onClick: () => clicks.push('main'),
    actions: [
      { id: 'pause', label: 'Pause', icon: 'Pause', onClick: () => clicks.push('pause') },
    ],
  })

  // Duplicate id rejected
  assert.throws(() => ui.registerActivityIndicator({ id: 'sync', label: 'Again' }), /already registered/)

  assert.equal(h.plugins.activityIndicators.length, 1)
  assert.equal(h.plugins.inspect('demo').activityIndicators.length, 1)
  let entry = h.plugins.activityIndicators[0]
  assert.deepEqual(
    {
      key: entry.key,
      label: entry.label,
      tooltip: entry.tooltip,
      icon: entry.icon,
      tone: entry.tone,
      visible: entry.visible,
      active: entry.active,
      actionIds: entry.actions.map(a => a.id),
    },
    {
      key: 'demo:activity:sync',
      label: 'Syncing vault',
      tooltip: 'Uploading changes',
      icon: 'RefreshCw',
      tone: 'accent',
      visible: true,
      active: true,
      actionIds: ['pause'],
    },
  )

  h.plugins.runActivityIndicator(entry)
  h.plugins.runActivityIndicatorAction(entry, entry.actions[0])
  assert.deepEqual(clicks, ['main', 'pause'])

  // Update atomicity on invalid patch
  assert.throws(() => handle.update({ label: 'Changed', tone: 'invalid' }), /tone/)
  assert.equal(h.plugins.activityIndicators[0].label, 'Syncing vault')

  // Valid update including disabled action and clearing onClick
  handle.update({
    label: 'Recording 04:57',
    tooltip: 'Live session',
    icon: 'CircleDot',
    tone: 'danger',
    visible: true,
    active: true,
    onClick: undefined,
    actions: [
      { id: 'stop', label: 'Stop', icon: 'Square', tone: 'danger', disabled: true, onClick: () => clicks.push('stop') },
    ],
  })
  entry = h.plugins.activityIndicators[0]
  assert.equal(entry.label, 'Recording 04:57')
  assert.equal(entry.tone, 'danger')
  assert.equal(entry.onClick, undefined)
  assert.equal(entry.actions[0].disabled, true)

  h.plugins.runActivityIndicatorAction(entry, entry.actions[0])
  assert.deepEqual(clicks, ['main', 'pause'], 'disabled action does not run')

  // Dispose removes entry and subsequent updates are ignored
  handle.dispose()
  assert.equal(h.plugins.activityIndicators.length, 0)
  handle.update({ label: 'Should be ignored', tone: 'accent' })
  assert.equal(h.plugins.activityIndicators.length, 0)

  // Automatic cleanup when plugin is disabled
  const liveHandle = ui.registerActivityIndicator({ id: 'auto', label: 'Auto cleanup', visible: true })
  assert.equal(h.plugins.activityIndicators.length, 1)
  await h.use(manifest('demo', { enabled: false, revision: 2 }))
  assert.equal(h.plugins.activityIndicators.length, 0)
  assert.equal(h.plugins.inspect('demo').activityIndicators.length, 0)
  liveHandle.update({ label: 'After unload' })
  assert.equal(h.plugins.activityIndicators.length, 0)
})

test('PanelHandle.update updates icon, tone, active, badgeText, tooltip safely and ignores updates after dispose/unload', async () => {
  await h.use(manifest('demo', { icon: 'Sparkles', revision: 3 }))
  const ui = globalThis.__demo.api.ui

  const handle = ui.registerPanel({
    id: 'monitor',
    title: 'Monitor',
    icon: 'Video',
    defaultSide: 'right',
    render() {},
  })

  assert.equal(h.plugins.panels.length, 1)
  const panel = h.plugins.panels[0]
  assert.equal(panel.title, 'Monitor')
  assert.equal(panel.icon, 'Video')
  assert.equal(panel.tone, 'default')
  assert.equal(panel.active, false)
  assert.equal(panel.badgeText, '')
  assert.equal(panel.tooltip, '')

  handle.update({
    icon: 'CircleDot',
    tone: 'danger',
    active: true,
    badgeText: 'Recording 04:57',
    tooltip: 'Screen Recorder — Recording 04:57',
  })

  // Preserves object identity so mounted PluginPanel instances are not torn down on tick updates
  assert.equal(h.plugins.panels[0], panel)
  assert.equal(panel.icon, 'CircleDot')
  assert.equal(panel.tone, 'danger')
  assert.equal(panel.active, true)
  assert.equal(panel.badgeText, 'Recording 04:57')
  assert.equal(panel.tooltip, 'Screen Recorder — Recording 04:57')

  // Validation rejects bad tone / empty title without mutating existing fields
  assert.throws(() => handle.update({ title: 'New', tone: 'neon' }), /tone/)
  assert.throws(() => handle.update({ title: '   ' }), /1 to 40/)
  assert.equal(panel.title, 'Monitor')
  assert.equal(panel.tone, 'danger')

  // Bounded text lengths are clamped safely
  handle.update({ badgeText: 'a'.repeat(80), tooltip: 'b'.repeat(300) })
  assert.equal(panel.badgeText.length, 40)
  assert.equal(panel.tooltip.length, 160)

  // Empty icon restores default icon
  handle.update({ icon: '' })
  assert.equal(panel.icon, 'Video')

  // Dispose ignores later updates
  handle.dispose()
  assert.equal(h.plugins.panels.length, 0)
  handle.update({ icon: 'Pause', tone: 'accent', active: false, badgeText: 'Paused' })
  assert.equal(panel.icon, 'Video')
  assert.equal(panel.tone, 'danger')

  // Unload ignores later updates
  const second = ui.registerPanel({ id: 'second', title: 'Second', render() {} })
  const secondEntry = h.plugins.panels[0]
  await h.use(manifest('demo', { enabled: false, revision: 4 }))
  assert.equal(h.plugins.panels.length, 0)
  second.update({ title: 'Mutated', tone: 'danger', active: true })
  assert.equal(secondEntry.title, 'Second')
  assert.equal(secondEntry.tone, 'default')
})

test('Workspace status persists when idle and combines plugin activity with working agents', async () => {
  await h.use(manifest('demo', { revision: 5 }))
  const ui = globalThis.__demo.api.ui

  const props = {
    projectId: 'p1',
    workspaceName: 'ކަނޑުފަޅު',
    projectName: () => 'Project One',
    documentName: () => 'Notes',
    onfocusagent: async () => {},
  }

  // An idle bar retains the project name and the same telemetry boundary.
  const hidden = ui.registerActivityIndicator({ id: 'rec', label: 'Recording 00:00', visible: false })
  let html = render(WorkingAgentIndicator, { props }).body
  assert.match(html, /<footer [^>]*data-recorder-hud="true"/)
  assert.match(html, /<bdi [^>]*dir="auto"[^>]*>ކަނޑުފަޅު/)
  assert.doesNotMatch(html, /plugin-activity|Working agents|Recording 00:00/)

  // Only plugin indicator visible
  hidden.update({
    visible: true,
    icon: 'CircleDot',
    label: 'Recording 04:57',
    tone: 'danger',
    active: true,
    onClick() {},
    actions: [
      { id: 'pause', label: 'Pause', icon: 'Pause', onClick() {} },
      { id: 'stop', label: 'Stop', icon: 'Square', tone: 'danger', onClick() {} },
    ],
  })
  html = render(WorkingAgentIndicator, { props }).body
  assert.match(html, /class="workspace-name/)
  assert.match(html, /class="plugin-activity[^"]*indicator-active/)
  assert.match(html, /data-tone="danger"/)
  assert.match(html, /Recording 04:57/)
  assert.match(html, />Pause</)
  assert.match(html, />Stop</)
  assert.doesNotMatch(html, /class="agents"/, 'no agent actions when no agents run')

  // Both plugin indicator and working agents visible
  presence.start('run-1', 'chat', 'claude', { projectId: 'p1', documentId: '' })
  presence.start('run-2', 'chat', 'codex', { projectId: 'p1', documentId: '' })
  presence.start('run-3', 'chat', 'gemini', { projectId: 'p1', documentId: '' })
  try {
    html = render(WorkingAgentIndicator, { props }).body
    assert.doesNotMatch(html, /class="workspace-name/)
    assert.match(html, /Working agents/)
    assert.match(html, /Recording 04:57/)
    assert.match(html, /3 agents working/)
    assert.match(html, /Focus/)
  } finally {
    delete presence.runs['run-1']
    delete presence.runs['run-2']
    delete presence.runs['run-3']
    hidden.dispose()
  }
})

test('bundled recorder plugin syncs edzet:recorder-state transitions to both panel and workspace activity indicator', async () => {
  const bus = new EventTarget()
  const prevAdd = globalThis.addEventListener
  const prevRemove = globalThis.removeEventListener
  const prevDispatch = globalThis.dispatchEvent
  globalThis.addEventListener = bus.addEventListener.bind(bus)
  globalThis.removeEventListener = bus.removeEventListener.bind(bus)
  globalThis.dispatchEvent = bus.dispatchEvent.bind(bus)

  const requests = []
  const commands = []
  const onRequest = () => requests.push('requested')
  const onCommand = event => commands.push(event.detail)

  globalThis.addEventListener('edzet:recorder-state-request', onRequest)
  globalThis.addEventListener('edzet:recorder-command', onCommand)

  try {
    await h.use(manifest('recorder', {
      name: 'Screen Recorder',
      icon: 'Video',
      permissions: ['ui:chrome', 'ui:css'],
      revision: 1,
    }))

    assert.equal(requests.length, 1, 'recorder plugin requests initial state on activate')
    assert.equal(h.plugins.panels.length, 1)
    assert.equal(h.plugins.activityIndicators.length, 1)
    assert.equal(h.plugins.activityIndicators[0].visible, false)
    assert.equal(h.plugins.panels[0].icon, 'Video')
    assert.equal(h.plugins.panels[0].tone, 'default')

    const emitState = detail => {
      globalThis.dispatchEvent(new CustomEvent('edzet:recorder-state', { detail }))
    }

    // idle -> recording
    emitState({ state: 'recording', elapsedMs: 297_000, controlling: false, stopping: false })
    let panel = h.plugins.panels[0]
    let indicator = h.plugins.activityIndicators[0]
    assert.equal(panel.icon, 'CircleDot')
    assert.equal(panel.tone, 'danger')
    assert.equal(panel.active, true)
    assert.equal(panel.badgeText, 'Recording 04:57')
    assert.equal(panel.tooltip, 'Screen Recorder — Recording 04:57')

    assert.equal(indicator.visible, true)
    assert.equal(indicator.icon, 'CircleDot')
    assert.equal(indicator.label, 'Recording 04:57')
    assert.equal(indicator.tone, 'danger')
    assert.equal(indicator.active, true)
    assert.deepEqual(indicator.actions.map(a => [a.id, a.label, a.icon, a.tone, a.disabled]), [
      ['pause', 'Pause', 'Pause', 'default', false],
      ['stop', 'Stop', 'Square', 'danger', false],
    ])

    const props = { projectId: 'p1', projectName: () => '', documentName: () => '', onfocusagent: async () => {} }
    const bar = render(WorkingAgentIndicator, { props }).body
    assert.equal(bar.match(/data-recorder-hud="true"/g)?.length, 1)
    assert.match(bar, /class="plugin-activity[^"]*recorder/)
    assert.match(bar, /Recording 04:57/)

    // Clicking Pause & Stop dispatches recorder commands; clicking main opens panel
    h.plugins.runActivityIndicatorAction(indicator, indicator.actions[0])
    h.plugins.runActivityIndicatorAction(indicator, indicator.actions[1])
    assert.deepEqual(commands.map(c => c.action), ['pause-recording', 'stop-recording'])

    layout.show(panel.dockId, false)
    h.plugins.runActivityIndicator(indicator)
    assert.equal(layout.rightActive, panel.dockId)
    assert.equal(layout.rightOpen, true)

    // recording -> paused (busy disables actions)
    emitState({ state: 'paused', elapsedMs: 72_000, controlling: true, stopping: false })
    panel = h.plugins.panels[0]
    indicator = h.plugins.activityIndicators[0]
    assert.equal(panel.icon, 'Pause')
    assert.equal(panel.tone, 'accent')
    assert.equal(panel.active, false)
    assert.equal(panel.badgeText, 'Paused 01:12')
    assert.equal(panel.tooltip, 'Screen Recorder — Paused 01:12')

    assert.equal(indicator.visible, true)
    assert.equal(indicator.icon, 'Pause')
    assert.equal(indicator.label, 'Paused 01:12')
    assert.equal(indicator.tone, 'accent')
    assert.equal(indicator.active, false)
    assert.deepEqual(indicator.actions.map(a => [a.id, a.label, a.icon, a.disabled]), [
      ['resume', 'Resume', 'Play', true],
      ['stop', 'Stop', 'Square', true],
    ])

    // paused (ready) -> clicking Resume dispatches resume-recording
    emitState({ state: 'paused', elapsedMs: 72_000, controlling: false, stopping: false })
    indicator = h.plugins.activityIndicators[0]
    commands.length = 0
    h.plugins.runActivityIndicatorAction(indicator, indicator.actions[0])
    assert.deepEqual(commands.map(c => c.action), ['resume-recording'])

    // paused -> finalizing
    emitState({ state: 'finalizing', elapsedMs: 72_000, controlling: false, stopping: true })
    panel = h.plugins.panels[0]
    indicator = h.plugins.activityIndicators[0]
    assert.equal(panel.icon, 'Video')
    assert.equal(panel.tone, 'accent')
    assert.equal(panel.active, true)
    assert.equal(panel.badgeText, 'Saving…')
    assert.equal(panel.tooltip, 'Screen Recorder — Saving recording…')

    assert.equal(indicator.visible, true)
    assert.equal(indicator.icon, 'Video')
    assert.equal(indicator.label, 'Saving recording…')
    assert.equal(indicator.tone, 'accent')
    assert.equal(indicator.active, true)
    assert.equal(indicator.actions.length, 0)

    // finalizing -> idle
    emitState({ state: 'idle', elapsedMs: 0, controlling: false, stopping: false })
    panel = h.plugins.panels[0]
    indicator = h.plugins.activityIndicators[0]
    assert.equal(panel.icon, 'Video')
    assert.equal(panel.tone, 'default')
    assert.equal(panel.active, false)
    assert.equal(panel.badgeText, '')
    assert.equal(panel.tooltip, 'Screen Recorder')
    assert.equal(indicator.visible, false)
    assert.equal(indicator.active, false)
    assert.equal(indicator.actions.length, 0)

    // Disabling recorder cleans up panel, activity indicator, and window listener
    await h.use(manifest('recorder', {
      name: 'Screen Recorder',
      icon: 'Video',
      permissions: ['ui:chrome', 'ui:css'],
      enabled: false,
      revision: 2,
    }))
    assert.equal(h.plugins.panels.length, 0)
    assert.equal(h.plugins.activityIndicators.length, 0)
    assert.ok(commands.some(c => c.action === 'plugin-deactivated'))

    // Emitting state after disable does nothing
    emitState({ state: 'recording', elapsedMs: 5_000, controlling: false, stopping: false })
    assert.equal(h.plugins.activityIndicators.length, 0)
  } finally {
    globalThis.removeEventListener('edzet:recorder-state-request', onRequest)
    globalThis.removeEventListener('edzet:recorder-command', onCommand)
    if (prevAdd === undefined) delete globalThis.addEventListener
    else globalThis.addEventListener = prevAdd
    if (prevRemove === undefined) delete globalThis.removeEventListener
    else globalThis.removeEventListener = prevRemove
    if (prevDispatch === undefined) delete globalThis.dispatchEvent
    else globalThis.dispatchEvent = prevDispatch
  }
})

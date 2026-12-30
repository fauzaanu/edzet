// Screen Recorder: an internal, off-by-default built-in Edzet plugin.
// The workspace tab (`recorder:tab:studio`) is host-mounted by Edzet using
// RecorderStudio.svelte; the renderer below serves as a clean fallback
// whenever no host Svelte view is attached.

const COMMAND_EVENT = 'edzet:recorder-command'
const STATE_EVENT = 'edzet:recorder-state'
const STATE_REQUEST_EVENT = 'edzet:recorder-state-request'

let teardown = null

function dispatchRecorderCommand(action, detail = {}) {
  if (typeof globalThis.dispatchEvent !== 'function' || typeof CustomEvent !== 'function') return
  globalThis.dispatchEvent(new CustomEvent(COMMAND_EVENT, { detail: { action, ...detail } }))
}

function formatElapsed(elapsedMs) {
  const totalSeconds = Math.max(0, Math.floor((Number(elapsedMs) || 0) / 1000))
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  const mm = String(minutes).padStart(2, '0')
  const ss = String(seconds).padStart(2, '0')
  return hours > 0 ? `${hours}:${mm}:${ss}` : `${mm}:${ss}`
}

function renderFallback(container, heading, copy) {
  const root = document.createElement('div')
  root.className = 'edzet-recorder-fallback'
  const title = document.createElement('h3')
  title.className = 'edzet-recorder-fallback-title'
  title.textContent = heading
  const note = document.createElement('p')
  note.className = 'edzet-recorder-fallback-copy'
  note.textContent = copy
  root.append(title, note)
  container.append(root)
  return () => root.remove()
}

export function activate(api) {
  const disposers = []

  const workspaceTab = api.ui.registerWorkspaceTab({
    id: 'studio',
    label: 'Recorder',
    title: 'Recorder',
    icon: 'Video',
    render(container) {
      return renderFallback(
        container,
        'Screen Recorder',
        'Edzet Screen Recorder Studio runs inside the desktop host view. Use the Screen Recorder sidebar or Recorder commands to capture and export Edzet demos.',
      )
    },
  })
  disposers.push(() => workspaceTab.dispose())

  const sidebarPanel = api.ui.registerPanel({
    id: 'controls',
    title: 'Screen Recorder',
    icon: 'Video',
    defaultSide: 'right',
    defaultVisible: true,
    render(container) {
      return renderFallback(
        container,
        'Screen Recorder',
        'Screen Recorder controls run inside the desktop host sidebar.',
      )
    },
  })
  disposers.push(() => sidebarPanel.dispose())

  const activityIndicator = api.ui.registerActivityIndicator({
    id: 'live',
    label: 'Recording',
    icon: 'CircleDot',
    tone: 'danger',
    visible: false,
  })
  disposers.push(() => activityIndicator.dispose())

  const applyRecorderState = detail => {
    const phase = detail?.state ?? 'idle'
    const mmss = formatElapsed(detail?.elapsedMs)
    const busy = Boolean(detail?.controlling || detail?.stopping)

    if (phase === 'recording') {
      sidebarPanel.update({
        icon: 'CircleDot',
        tone: 'danger',
        active: true,
        badgeText: 'Recording ' + mmss,
        tooltip: 'Screen Recorder — Recording ' + mmss,
      })
      activityIndicator.update({
        visible: true,
        icon: 'CircleDot',
        label: 'Recording ' + mmss,
        tooltip: 'Screen recording in progress — click to open Recorder',
        tone: 'danger',
        active: true,
        onClick: () => sidebarPanel.show(),
        actions: [
          {
            id: 'pause',
            label: 'Pause',
            title: 'Pause recording',
            icon: 'Pause',
            tone: 'default',
            disabled: busy,
            onClick: () => dispatchRecorderCommand('pause-recording'),
          },
          {
            id: 'stop',
            label: 'Stop',
            title: 'Stop recording',
            icon: 'Square',
            tone: 'danger',
            disabled: busy,
            onClick: () => dispatchRecorderCommand('stop-recording'),
          },
        ],
      })
      return
    }

    if (phase === 'paused') {
      sidebarPanel.update({
        icon: 'Pause',
        tone: 'accent',
        active: false,
        badgeText: 'Paused ' + mmss,
        tooltip: 'Screen Recorder — Paused ' + mmss,
      })
      activityIndicator.update({
        visible: true,
        icon: 'Pause',
        label: 'Paused ' + mmss,
        tooltip: 'Screen recording paused — click to open Recorder',
        tone: 'accent',
        active: false,
        onClick: () => sidebarPanel.show(),
        actions: [
          {
            id: 'resume',
            label: 'Resume',
            title: 'Resume recording',
            icon: 'Play',
            tone: 'accent',
            disabled: busy,
            onClick: () => dispatchRecorderCommand('resume-recording'),
          },
          {
            id: 'stop',
            label: 'Stop',
            title: 'Stop recording',
            icon: 'Square',
            tone: 'danger',
            disabled: busy,
            onClick: () => dispatchRecorderCommand('stop-recording'),
          },
        ],
      })
      return
    }

    if (phase === 'finalizing') {
      sidebarPanel.update({
        icon: 'Video',
        tone: 'accent',
        active: true,
        badgeText: 'Saving…',
        tooltip: 'Screen Recorder — Saving recording…',
      })
      activityIndicator.update({
        visible: true,
        icon: 'Video',
        label: 'Saving recording…',
        tooltip: 'Finalizing screen recording',
        tone: 'accent',
        active: true,
        onClick: () => sidebarPanel.show(),
        actions: [],
      })
      return
    }

    sidebarPanel.update({
      icon: 'Video',
      tone: 'default',
      active: false,
      badgeText: '',
      tooltip: 'Screen Recorder',
    })
    activityIndicator.update({
      visible: false,
      active: false,
      actions: [],
    })
  }

  const onRecorderState = event => {
    applyRecorderState(event?.detail)
  }
  if (typeof globalThis.addEventListener === 'function') {
    globalThis.addEventListener(STATE_EVENT, onRecorderState)
    disposers.push(() => globalThis.removeEventListener(STATE_EVENT, onRecorderState))
  }

  const registerCommand = (id, name, description, run) => {
    disposers.push(api.commands.registerCommand({
      id,
      name,
      description,
      category: 'Recorder',
      run,
    }))
  }

  registerCommand(
    'start-recording',
    'Start Screen Recording',
    'Start recording the Edzet window',
    () => {
      dispatchRecorderCommand('start-recording')
    },
  )

  registerCommand(
    'stop-recording',
    'Stop Screen Recording',
    'Stop the active screen recording and open it in Recorder Studio',
    () => {
      dispatchRecorderCommand('stop-recording')
    },
  )

  registerCommand(
    'open-studio',
    'Open Recorder Studio',
    'Switch to the Recorder Studio workspace tab',
    () => {
      workspaceTab.activate()
      dispatchRecorderCommand('open-studio')
    },
  )

  registerCommand(
    'drop-marker',
    'Drop Recording Marker',
    'Drop a manual highlight marker on the active recording timeline',
    () => {
      dispatchRecorderCommand('drop-marker')
    },
  )

  if (typeof globalThis.dispatchEvent === 'function' && typeof CustomEvent === 'function') {
    globalThis.dispatchEvent(new CustomEvent(STATE_REQUEST_EVENT))
  }

  teardown = () => {
    applyRecorderState({ state: 'idle' })
    dispatchRecorderCommand('plugin-deactivated')
    for (const dispose of disposers.splice(0).reverse()) {
      try { dispose() } catch { /* Edzet removes remaining registrations. */ }
    }
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}

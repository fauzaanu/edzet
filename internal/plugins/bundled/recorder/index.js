// Screen Recorder: an internal, off-by-default built-in Edzet plugin.
// The workspace tab (`recorder:tab:studio`) is host-mounted by Edzet using
// RecorderStudio.svelte; the renderer below serves as a clean fallback
// whenever no host Svelte view is attached.

const COMMAND_EVENT = 'edzet:recorder-command'

let teardown = null

function dispatchRecorderCommand(action, detail = {}) {
  if (typeof globalThis.dispatchEvent !== 'function' || typeof CustomEvent !== 'function') return
  globalThis.dispatchEvent(new CustomEvent(COMMAND_EVENT, { detail: { action, ...detail } }))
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

  teardown = () => {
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

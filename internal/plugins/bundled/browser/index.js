// Browser: a built-in Edzet plugin.
// Uses only the generic plugin API. The workspace tab (`browser:tab:browser`)
// and settings page (`browser:settings:browser`) are host-mounted by Edzet
// using BrowserWorkspace.svelte and BrowserSettings.svelte; the renderers below
// serve as clean fallbacks whenever no host Svelte view is attached.

const COMMAND_EVENT = 'edzet:browser-command'

let teardown = null

function dispatchBrowserCommand(action, detail = {}) {
  if (typeof globalThis.dispatchEvent !== 'function' || typeof CustomEvent !== 'function') return
  globalThis.dispatchEvent(new CustomEvent(COMMAND_EVENT, { detail: { action, ...detail } }))
}

function renderFallback(container, heading, copy) {
  const root = document.createElement('div')
  root.className = 'edzet-browser-fallback'
  const title = document.createElement('h3')
  title.className = 'edzet-browser-fallback-title'
  title.textContent = heading
  const note = document.createElement('p')
  note.className = 'edzet-browser-fallback-copy'
  note.textContent = copy
  root.append(title, note)
  container.append(root)
  return () => root.remove()
}

export function activate(api) {
  const disposers = []

  const workspaceTab = api.ui.registerWorkspaceTab({
    id: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    render(container) {
      return renderFallback(
        container,
        'Browser',
        'Edzet Browser runs inside the desktop host view. Open Settings → Browser to manage the embedded browser engine, ad blocker, and defaults.',
      )
    },
  })
  disposers.push(() => workspaceTab.dispose())

  const settingsTab = api.ui.registerSettingsTab({
    id: 'browser',
    title: 'Browser',
    icon: 'Globe',
    render(container) {
      return renderFallback(
        container,
        'Browser Settings',
        'Manage the embedded Chromium engine, built-in ad blocker, annotation pins, defaults, and AI browser access in the Edzet desktop host.',
      )
    },
  })
  disposers.push(settingsTab)

  const registerCommand = (id, name, description, run) => {
    disposers.push(api.commands.registerCommand({
      id,
      name,
      description,
      category: 'Browser',
      run,
    }))
  }

  registerCommand(
    'open-browser',
    'Open Browser',
    'Switch to the Browser workspace tab',
    () => {
      workspaceTab.activate()
      dispatchBrowserCommand('open-browser')
    },
  )

  registerCommand(
    'new-tab',
    'New Browser Tab',
    'Open a new tab in the embedded Browser',
    () => {
      dispatchBrowserCommand('new-tab')
    },
  )

  registerCommand(
    'toggle-side-pane',
    'Toggle Browser Side Pane',
    'Show or hide the Browser side pane beside your document',
    () => {
      dispatchBrowserCommand('toggle-side-pane')
    },
  )

  registerCommand(
    'browser-settings',
    'Browser Settings',
    'Open Browser engine, ad blocker, and AI access settings',
    () => {
      dispatchBrowserCommand('open-settings')
    },
  )

  teardown = () => {
    dispatchBrowserCommand('plugin-deactivated')
    for (const dispose of disposers.splice(0).reverse()) {
      try { dispose() } catch { /* Edzet removes remaining registrations. */ }
    }
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}

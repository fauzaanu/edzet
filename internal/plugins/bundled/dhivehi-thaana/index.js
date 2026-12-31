// Dhivehi & Thaana: an off-by-default built-in Edzet plugin.
// The dictionary sidebar panel (`plugin:dhivehi-thaana:dictionary`) is
// host-mounted by Edzet using DhivehiDictionaryPanel.svelte; the renderer below
// serves as a clean fallback whenever no host Svelte view is attached.
// It also ships the dhivehi-thaana Agent Skill under skills/ and gates the
// Dhivehi Radheef/dictionary MCP tools.

let teardown = null

function renderFallback(container, heading, copy) {
  const root = document.createElement('div')
  root.className = 'edzet-dhivehi-fallback'
  const title = document.createElement('h3')
  title.textContent = heading
  const note = document.createElement('p')
  note.textContent = copy
  root.append(title, note)
  container.append(root)
  return () => root.remove()
}

export function activate(api) {
  const disposers = []

  const dictionaryPanel = api.ui.registerPanel({
    id: 'dictionary',
    title: 'Dhivehi Dictionary',
    icon: 'BookOpen',
    defaultSide: 'right',
    defaultVisible: true,
    render(container) {
      return renderFallback(
        container,
        'Dhivehi Dictionary',
        'Dhivehi Radheef lookup, orthography checks, and custom glossaries run inside the desktop host sidebar.',
      )
    },
  })
  disposers.push(() => dictionaryPanel.dispose())

  disposers.push(api.commands.registerCommand({
    id: 'open-dictionary',
    name: 'Open Dhivehi Dictionary',
    description: 'Open the Dhivehi Dictionary & Radheef sidebar panel',
    category: 'Dhivehi',
    run() {
      dictionaryPanel.show()
    },
  }))

  teardown = () => {
    for (const dispose of disposers.splice(0).reverse()) {
      try { dispose() } catch { /* Edzet removes remaining registrations. */ }
    }
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}

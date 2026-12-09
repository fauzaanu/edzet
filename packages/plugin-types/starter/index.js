/** @type {import('@edzet/plugin-types').PluginModule} */
export default {
  activate(api) {
    const greet = async () => {
      const greeting = (await api.settings.get('greeting')) || 'Hello!'
      const doc = api.editor.getActiveDocument()
      api.ui.notify(doc ? `${greeting} (${doc.title})` : String(greeting))
    }

    api.commands.registerCommand({
      id: 'greet',
      name: 'Starter: Greet',
      description: 'Show a notification with the configured greeting.',
      run: greet,
    })

    // A status item in the strip under the page. Edzet removes it with the plugin.
    const status = api.ui.registerStatusItem({
      id: 'words',
      align: 'right',
      text: '',
      tooltip: 'Words in the open document. Click to greet.',
      when: ctx => !!ctx.document,
      onClick: greet,
    })
    const refresh = () => status.update({ text: api.editor.getStats().words + ' words' })
    api.hooks.addAction('document:open', refresh)
    api.hooks.addAction('document:change', refresh)
    refresh()
  },
}

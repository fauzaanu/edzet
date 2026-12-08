/** @type {import('@edzet/plugin-types').PluginModule} */
export default {
  activate(api) {
    api.commands.registerCommand({
      id: 'greet',
      name: 'Starter: Greet',
      description: 'Show a notification with the configured greeting.',
      run: async () => {
        const greeting = (await api.settings.get('greeting')) || 'Hello!'
        const doc = api.editor.getActiveDocument()
        api.ui.notify(doc ? `${greeting} (${doc.title})` : String(greeting))
      },
    })
  },
}

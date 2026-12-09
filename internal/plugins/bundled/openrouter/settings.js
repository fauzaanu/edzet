// The OpenRouter settings page. The saved key is never read back into it.
import { baseUrl, DEFAULT_BASE_URL, validKey } from './client.js'

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag)
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on')) node.addEventListener(key.slice(2), value)
    else node[key] = value
  }
  node.append(...children)
  return node
}

export function settingsTab(api, client, refresh) {
  return {
    id: 'openrouter-settings',
    title: 'OpenRouter',
    icon: 'KeyRound',
    render(container, context) {
      const status = el('p', { className: 'openrouter-status' })
      status.setAttribute('role', 'status')
      const say = text => { if (!context.signal.aborted) status.textContent = text }
      const act = work => async () => {
        say('Working…')
        try { say(await work()) } catch (cause) { say(cause?.message || 'OpenRouter settings could not be saved.') }
      }

      const key = el('input', { type: 'password', dir: 'ltr', autocomplete: 'new-password', spellcheck: false,
        maxLength: 4096, className: 'openrouter-key' })
      const state = el('p', { className: 'openrouter-state' })
      const clear = el('button', { type: 'button', className: 'ghost sm danger', textContent: 'Clear', title: 'Delete the saved API key' })
      const showKey = async () => {
        const saved = await api.secrets.has('apiKey')
        state.textContent = saved ? 'Key saved' : 'No key saved'
        key.placeholder = saved ? 'Type to replace it' : 'sk-or-…'
        clear.hidden = !saved
      }
      const save = el('button', { type: 'button', className: 'primary sm', textContent: 'Save', title: 'Save the API key' })
      save.addEventListener('click', act(async () => {
        const typed = key.value.trim()
        if (!validKey(typed)) return 'That is not an API key.'
        await api.secrets.set('apiKey', typed)
        key.value = ''
        refresh()
        await showKey()
        return 'Key saved in secure storage.'
      }))
      clear.addEventListener('click', act(async () => {
        await api.secrets.delete('apiKey')
        key.value = ''
        refresh()
        await showKey()
        return 'Key deleted.'
      }))

      const field = (name, label, placeholder) => {
        const input = el('input', { type: 'text', dir: 'ltr', placeholder, spellcheck: false, name })
        input.addEventListener('change', act(async () => {
          const value = input.value.trim()
          if (name === 'baseUrl') baseUrl(value)
          // Saved for this computer, never in a folder.
          await api.settings.set(name, value || null, { scope: 'global' })
          return 'Saved.'
        }))
        return { input, node: el('label', { className: 'openrouter-field' }, el('span', { textContent: label }), input) }
      }
      const base = field('baseUrl', 'Base URL', DEFAULT_BASE_URL)
      const site = field('siteUrl', 'Site URL', 'https://edzet.com')
      const title = field('appTitle', 'App title', 'Edzet')

      const test = el('button', { type: 'button', className: 'sm', textContent: 'Test', title: 'Check the saved key with OpenRouter' })
      test.addEventListener('click', act(async () => {
        await client.keyInfo()
        return 'The key works.'
      }))
      const models = el('button', { type: 'button', className: 'sm', textContent: 'Refresh models', title: 'Fetch the model list again' })
      models.addEventListener('click', act(async () => {
        refresh()
        return (await client.listModels()).length + ' models listed.'
      }))

      container.append(el('div', { className: 'openrouter-settings' },
        el('label', { className: 'openrouter-field' }, el('span', { textContent: 'API key' }), key),
        el('div', { className: 'openrouter-actions' }, state, save, clear),
        base.node, site.node, title.node,
        el('div', { className: 'openrouter-actions' }, test, models),
        status))
      void showKey()
      void api.storage.get({ scope: 'global' }).then(saved => {
        for (const { input } of [base, site, title]) input.value = typeof saved[input.name] === 'string' ? saved[input.name] : ''
      })
    },
  }
}

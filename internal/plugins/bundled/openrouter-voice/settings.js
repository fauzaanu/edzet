// OpenRouter Voice settings tab. The saved API key is never read back into the DOM.
import { baseUrl, DEFAULT_BASE_URL, DEFAULT_MODEL, FALLBACK_MODELS, validKey } from './client.js'
import { LANGUAGES, normalizeLanguage } from './prompts.js'

const PRIVACY_NOTE =
  "Microphone audio is sent to OpenRouter only while you are actively dictating with OpenRouter Voice selected. Your API key is stored in the operating system's secure storage and never saved in vault folders. Gemini 3+ and Gemini 4 audio models transcribe Dhivehi (Thaana) and English accurately."

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag)
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on')) node.addEventListener(key.slice(2), value)
    else if (key.startsWith('aria-')) node.setAttribute(key, value)
    else node[key] = value
  }
  node.append(...children)
  return node
}

export function settingsTab(api, client, refresh) {
  return {
    id: 'settings',
    title: 'OpenRouter Voice',
    icon: 'KeyRound',
    render(container, context) {
      let alive = true
      const isAborted = () => !alive || !!context?.signal?.aborted

      const status = el('p', { className: 'or-voice-status' })
      status.setAttribute('role', 'status')
      const say = text => { if (!isAborted()) status.textContent = text }
      const act = work => async () => {
        say('Working…')
        try { say(await work()) } catch (cause) { say(cause?.message || 'OpenRouter Voice settings could not be saved.') }
      }

      // ---- API key (OS Keychain only, write-only input) ----
      const key = el('input', {
        type: 'password',
        dir: 'ltr',
        autocomplete: 'new-password',
        spellcheck: false,
        maxLength: 4096,
        className: 'or-voice-key',
      })
      const state = el('p', { className: 'or-voice-state' })
      const clear = el('button', {
        type: 'button',
        className: 'ghost sm danger',
        textContent: 'Clear',
        title: 'Delete the saved API key',
      })
      const showKey = async () => {
        const saved = await api.secrets.has('apiKey')
        if (isAborted()) return
        state.textContent = saved ? 'Key saved' : 'No key saved'
        key.placeholder = saved ? 'Type to replace it' : 'sk-or-…'
        clear.hidden = !saved
      }
      const save = el('button', {
        type: 'button',
        className: 'primary sm',
        textContent: 'Save',
        title: 'Save the API key in secure storage',
      })
      save.addEventListener('click', act(async () => {
        const typed = key.value.trim()
        if (!validKey(typed)) return 'That is not an API key.'
        await api.secrets.set('apiKey', typed)
        key.value = ''
        await refresh({ forgetCatalog: false, forceRegister: false })
        await showKey()
        return 'Key saved in secure storage.'
      }))
      clear.addEventListener('click', act(async () => {
        await api.secrets.delete('apiKey')
        key.value = ''
        await refresh({ forgetCatalog: false, forceRegister: false })
        await showKey()
        return 'Key deleted.'
      }))

      // ---- Default model picker (with compact filter input) ----
      let allModels = [...FALLBACK_MODELS]
      let selectedModel = DEFAULT_MODEL

      const modelFilter = el('input', {
        type: 'search',
        dir: 'ltr',
        placeholder: 'Filter models…',
        spellcheck: false,
        className: 'or-voice-filter',
        'aria-label': 'Filter default voice models',
      })
      const modelSelect = el('select', {
        name: 'defaultModel',
        'aria-label': 'Default voice model',
      })

      const renderModelOptions = () => {
        if (isAborted()) return
        const query = modelFilter.value.trim().toLowerCase()
        const filtered = query
          ? allModels.filter(m =>
              m.label.toLowerCase().includes(query) ||
              m.id.toLowerCase().includes(query) ||
              (m.sizeLabel ?? '').toLowerCase().includes(query) ||
              (m.description ?? '').toLowerCase().includes(query),
            )
          : allModels

        const list = filtered.some(m => m.id === selectedModel)
          ? filtered
          : [
              allModels.find(m => m.id === selectedModel) ?? {
                id: selectedModel,
                label: selectedModel,
                sizeLabel: '',
              },
              ...filtered,
            ]

        modelSelect.replaceChildren(
          ...list.map(model =>
            el('option', {
              value: model.id,
              textContent: model.label + (model.sizeLabel ? ' · ' + model.sizeLabel : ''),
            }),
          ),
        )
        modelSelect.value = selectedModel
      }

      modelFilter.addEventListener('input', renderModelOptions)
      modelSelect.addEventListener('change', act(async () => {
        selectedModel = modelSelect.value || DEFAULT_MODEL
        await api.settings.set('defaultModel', selectedModel, { scope: 'global' })
        await refresh({ forgetCatalog: false, forceRegister: false })
        return 'Default model saved.'
      }))

      // ---- Default language picker ----
      const langSelect = el(
        'select',
        {
          name: 'defaultLanguage',
          'aria-label': 'Default dictation language',
        },
        ...LANGUAGES.map(lang => el('option', { value: lang.code, textContent: lang.label })),
      )
      langSelect.addEventListener('change', act(async () => {
        const chosen = normalizeLanguage(langSelect.value)
        await api.settings.set('defaultLanguage', chosen, { scope: 'global' })
        await refresh({ forgetCatalog: false, forceRegister: false })
        return 'Default language saved.'
      }))

      // ---- Global endpoint & attribution fields ----
      const field = (name, label, placeholder) => {
        const input = el('input', { type: 'text', dir: 'ltr', placeholder, spellcheck: false, name })
        input.addEventListener('change', act(async () => {
          const value = input.value.trim()
          if (name === 'baseUrl') baseUrl(value)
          await api.settings.set(name, value || null, { scope: 'global' })
          if (name === 'baseUrl') await refresh({ forgetCatalog: true, forceRegister: false })
          return 'Saved.'
        }))
        return { input, node: el('label', { className: 'or-voice-field' }, el('span', { textContent: label }), input) }
      }
      const base = field('baseUrl', 'Base URL', DEFAULT_BASE_URL)
      const site = field('siteUrl', 'Site URL', 'https://edzet.com')
      const title = field('appTitle', 'App title', 'Edzet')

      // ---- Actions: Test & Refresh models ----
      const test = el('button', {
        type: 'button',
        className: 'sm',
        textContent: 'Test',
        title: 'Check the saved key with OpenRouter',
      })
      test.addEventListener('click', act(async () => {
        await client.testConnection()
        return 'The key works.'
      }))

      const refreshBtn = el('button', {
        type: 'button',
        className: 'sm',
        textContent: 'Refresh models',
        title: 'Fetch the audio model list from OpenRouter',
      })
      refreshBtn.addEventListener('click', act(async () => {
        await refresh({ forgetCatalog: true, forceRegister: false })
        const list = await client.listModels()
        allModels = list.length ? list : [...FALLBACK_MODELS]
        renderModelOptions()
        return allModels.length + ' audio models listed.'
      }))

      const root = el(
        'div',
        { className: 'or-voice-settings', lang: 'en', dir: 'ltr' },
        el('label', { className: 'or-voice-field' }, el('span', { textContent: 'API key' }), key),
        el('div', { className: 'or-voice-actions' }, state, save, clear),
        el(
          'div',
          { className: 'or-voice-field' },
          el('span', { textContent: 'Default model' }),
          modelFilter,
          modelSelect,
        ),
        el('label', { className: 'or-voice-field' }, el('span', { textContent: 'Default language' }), langSelect),
        base.node,
        site.node,
        title.node,
        el('div', { className: 'or-voice-actions' }, test, refreshBtn),
        status,
        el('p', { className: 'or-voice-note', textContent: PRIVACY_NOTE }),
      )
      container.append(root)

      renderModelOptions()
      void showKey().catch(() => undefined)
      void api.storage.get({ scope: 'global' }).then(saved => {
        if (isAborted() || !saved) return
        for (const { input } of [base, site, title]) {
          input.value = typeof saved[input.name] === 'string' ? saved[input.name] : ''
        }
        if (typeof saved.defaultModel === 'string' && saved.defaultModel.trim()) {
          selectedModel = saved.defaultModel.trim()
        }
        langSelect.value = normalizeLanguage(saved.defaultLanguage)
        renderModelOptions()
      }).catch(() => undefined)
      void client.listModels().then(list => {
        if (isAborted() || !list?.length) return
        allModels = list
        renderModelOptions()
      }).catch(() => undefined)

      return () => { alive = false }
    },
  }
}

// Whisper Voice: built-in offline speech-to-text plugin for Edzet.
// Uses only the public Plugin 3.0 API (api.voice.registerProvider,
// api.net.downloadToData, api.data, api.jobs, api.settings,
// api.ui.registerSettingsTab, api.ui.confirm, api.ui.notify).
// Ships zero weights: ONNX Runtime Web + Whisper ONNX models download on demand
// into global api.data with pinned SHA-256 verification and then run offline.
import { createStore, formatBytes } from './assets.js'
import { startEngine } from './engine.js'
import {
  DEFAULT_MODEL,
  MODELS,
  UI_LANGUAGES,
  modelById,
  normalizeLanguage,
} from './models.js'

const OFFLINE_NOTE =
  'Whisper runs locally on this computer in WebAssembly. Models are stored in Edzet\'s app data for this plugin (never in your folders) and work completely offline after download.'
const DHIVEHI_NOTE =
  'Standard Whisper models support 99 languages (including English, Arabic, Urdu, Hindi, and Sinhala) but do not include Dhivehi (dv). Third-party voice:provider plugins can add Dhivehi or cloud speech-to-text engines.'

let teardown = null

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

export function activate(api) {
  const store = createStore(api)
  const settings = { model: DEFAULT_MODEL, language: 'auto' }
  const disposers = []
  const views = new Set()

  let stopped = false
  let engine = null
  let enginePromise = null
  let engineModelId = ''
  let download = null
  let storage = null
  let busy = ''
  let providerDisposer = null
  let registeredDefaultModel = ''
  let registeredDefaultLanguage = ''

  const cancelled = error => !!error?.cancelled || error?.name === 'AbortError'
  const report = (error, what = 'Whisper Voice') => {
    if (stopped || cancelled(error)) return
    api.ui.notify(what + ': ' + String(error?.message ?? error))
  }

  function refresh() {
    for (const update of views) update()
  }

  async function loadStorage() {
    try {
      storage = await store.status()
    } catch {
      storage = null
    }
    if (!stopped) refresh()
    return storage
  }

  function resetEngine() {
    engine?.dispose()
    engine = null
    enginePromise = null
    engineModelId = ''
  }

  function isWhisperVoiceActive() {
    try {
      const state = api.voice.getState()
      return !!state?.active && state.providerKey === api.plugin.id + ':voice:whisper'
    } catch {
      return false
    }
  }

  function applySettings(values) {
    const model = modelById(values?.model ?? settings.model).id
    const language = normalizeLanguage(values?.language ?? settings.language)
    settings.model = model
    settings.language = language
    if (!stopped) {
      syncProviderRegistration()
      refresh()
    }
  }

  function setSetting(key, value) {
    applySettings({ ...settings, [key]: value })
    void api.settings.set(key, settings[key]).catch(error => report(error, 'Could not save Whisper settings'))
  }

  function runDownload(files, modelLabel, externalSignal, externalProgress) {
    if (download) return download.promise
    const controller = new AbortController()
    const onExternalAbort = () => controller.abort()
    externalSignal?.addEventListener('abort', onExternalAbort, { once: true })

    const entry = { controller, label: '', fraction: 0, promise: null, settled: null }
    let taskPromise = Promise.resolve()
    download = entry
    entry.promise = api.jobs
      .run(
        ({ signal, progress }) => {
          taskPromise = store.download(files, {
            signal,
            progress(step) {
              entry.label = step.label
              entry.fraction = step.fraction
              const msg = step.label ? 'Downloading ' + step.label : 'Downloaded'
              progress(msg, step.fraction)
              externalProgress?.(msg, step.fraction)
              if (!stopped) refresh()
            },
          })
          return taskPromise
        },
        { label: 'Download ' + modelLabel, signal: controller.signal },
      )
      .finally(() => {
        externalSignal?.removeEventListener('abort', onExternalAbort)
        if (download === entry) download = null
        void loadStorage()
      })
    entry.settled = () => Promise.allSettled([entry.promise, taskPromise])
    refresh()
    return entry.promise
  }

  async function ensureModelFiles(modelId, { ask = false, signal, progress } = {}) {
    const model = modelById(modelId)
    let missing = await store.missing(model.id)
    if (!missing.length) return true
    if (ask && !download) {
      const total = missing.reduce((sum, file) => sum + file.size, 0)
      const ok = await api.ui.confirm({
        title: 'Download Whisper speech model?',
        confirmLabel: 'Download',
        message:
          'Whisper Voice runs offline on this computer using ' +
          model.label +
          '. It needs a one-time download of ' +
          formatBytes(total) +
          ' into Edzet app data. After that, dictation works offline.',
      })
      if (!ok) return false
    }
    while (missing.length) {
      if (signal?.aborted) throw new DOMException('Cancelled.', 'AbortError')
      await runDownload(missing, model.label, signal, progress)
      missing = await store.missing(model.id)
    }
    return true
  }

  function ensureEngine(modelId) {
    const targetId = modelById(modelId).id
    if (engine && engineModelId === targetId) return Promise.resolve(engine)
    if (enginePromise && engineModelId === targetId) return enginePromise

    resetEngine()
    engineModelId = targetId
    let startedPromise = null
    startedPromise = startEngine(() => store.readModelBundle(targetId), {
      workerUrl: '/edzet-plugins/' + api.plugin.id + '/worker.js',
      onFallback: reason =>
        console.warn('Whisper Voice runs in the page thread: its worker did not start (' + reason + ').'),
    }).then(started => {
      if (stopped || enginePromise !== startedPromise) {
        started.dispose()
        throw Object.assign(new Error('Cancelled.'), { cancelled: true })
      }
      engine = started
      return started
    })
    enginePromise = startedPromise
    startedPromise.catch(() => {
      if (enginePromise === startedPromise) {
        enginePromise = null
        engineModelId = ''
      }
    })
    return startedPromise
  }

  // ---- Voice Provider Registration ----

  function createVoiceProviderDefinition() {
    return {
      id: 'whisper',
      name: 'Whisper (Local)',
      description: 'Offline on-device speech-to-text across 99 languages via ONNX WebAssembly.',
      icon: 'Mic',
      settingsTab: 'settings',
      local: true,
      defaultModel: settings.model,
      defaultLanguage: settings.language,
      languages: UI_LANGUAGES.map(item => ({ code: item.code, label: item.label })),

      async status() {
        const info = await loadStorage()
        const selected = modelById(settings.model)
        if (info?.installedModels?.includes(selected.id)) {
          return { ready: true, message: selected.label + ' · Offline ready' }
        }
        if (info?.installedModels?.length) {
          const fallback = modelById(info.installedModels[0])
          return { ready: true, message: fallback.label + ' · Offline ready' }
        }
        const missing = await store.missing(selected.id)
        const bytes = missing.reduce((sum, file) => sum + file.size, 0)
        return {
          ready: false,
          needsSetup: true,
          message: 'Model download needed (~' + formatBytes(bytes) + ')',
        }
      },

      async listModels() {
        const info = await loadStorage()
        const installed = new Set(info?.installedModels ?? [])
        return MODELS.map(model => ({
          id: model.id,
          label: model.label,
          description: model.description,
          sizeLabel: model.sizeLabel,
          installed: installed.has(model.id),
          languages: model.multilingual ? undefined : ['en'],
        }))
      },

      async prepare(ctx) {
        const model = modelById(ctx?.model || settings.model)
        return ensureModelFiles(model.id, {
          ask: true,
          signal: ctx?.signal,
          progress: ctx?.progress,
        })
      },

      async transcribe(audio, options, ctx) {
        const requestedModel = modelById(options?.model || settings.model)
        const requestedLang = options?.language || settings.language || 'auto'
        const ok = await ensureModelFiles(requestedModel.id, {
          ask: false,
          signal: ctx?.signal,
          progress: ctx?.progress,
        })
        if (!ok) return { text: '' }

        ctx?.progress?.('Loading ' + requestedModel.label + '…', 0.05)
        let started
        const pendingEngine = ensureEngine(requestedModel.id)
        try {
          started = await pendingEngine
        } catch (error) {
          if (engineModelId === requestedModel.id && (!enginePromise || enginePromise === pendingEngine)) {
            resetEngine()
          }
          void loadStorage()
          throw error
        }

        const result = await started.transcribe(
          { pcm: audio.pcm, language: requestedLang },
          {
            signal: ctx?.signal,
            progress: (msg, frac) => ctx?.progress?.(msg, frac),
            onChunk: interim => ctx?.emitInterim?.(interim),
          },
        )
        return {
          text: result.text || '',
          language: result.language,
          segments: result.segments,
        }
      },
    }
  }

  function syncProviderRegistration() {
    if (stopped) return
    if (
      providerDisposer &&
      registeredDefaultModel === settings.model &&
      registeredDefaultLanguage === settings.language
    ) return
    if (providerDisposer && isWhisperVoiceActive()) return
    const prev = providerDisposer
    providerDisposer = null
    if (prev) {
      try {
        prev()
      } catch {
        // Ignore dispose errors when syncing defaults.
      }
    }
    registeredDefaultModel = settings.model
    registeredDefaultLanguage = settings.language
    providerDisposer = api.voice.registerProvider(createVoiceProviderDefinition())
  }

  const flushDeferredSync = () => {
    syncProviderRegistration()
    Promise.resolve()
      .then(() => syncProviderRegistration())
      .then(() => undefined)
      .then(() => undefined)
      .then(() => syncProviderRegistration())
  }

  syncProviderRegistration()

  // ---- Settings Tab ----

  disposers.push(
    api.ui.registerSettingsTab({
      id: 'settings',
      title: 'Whisper Voice',
      icon: 'Mic',
      render(container) {
        const modelSelect = el(
          'select',
          { 'aria-label': 'Default model', onchange: () => setSetting('model', modelSelect.value) },
          ...MODELS.map(model => el('option', { value: model.id, textContent: model.label + ' · ' + model.sizeLabel })),
        )
        const langSelect = el(
          'select',
          { 'aria-label': 'Default language', onchange: () => setSetting('language', langSelect.value) },
          ...UI_LANGUAGES.map(lang => el('option', { value: lang.code, textContent: lang.label })),
        )

        const stateText = el('p', { className: 'whisper-state' })
        const bar = el('progress', { max: 1, value: 0 })
        const dlLabel = el('span', {})
        const cancelDl = el('button', {
          type: 'button',
          className: 'secondary',
          textContent: 'Cancel',
          title: 'Cancel the download',
          onclick: () => download?.controller.abort(),
        })
        const dlBox = el(
          'div',
          { className: 'whisper-download', hidden: true },
          bar,
          el('div', { className: 'whisper-download-row' }, dlLabel, cancelDl),
        )

        const modelList = el('ul', { className: 'whisper-models' })

        const act = (label, work) => async () => {
          busy = label
          refresh()
          try {
            await work()
          } catch (error) {
            report(error)
          } finally {
            busy = ''
            await loadStorage()
          }
        }

        const downloadBtn = el('button', {
          type: 'button',
          className: 'primary',
          textContent: 'Download model',
          title: 'Download the selected Whisper model and runtime',
          onclick: act('Downloading', async () => {
            const target = modelById(settings.model)
            await ensureModelFiles(target.id, { ask: false })
            api.ui.notify(target.label + ' is ready and works offline.')
          }),
        })

        const verifyBtn = el('button', {
          type: 'button',
          className: 'secondary',
          textContent: 'Verify',
          title: 'Check every downloaded file against its pinned SHA-256',
          onclick: act('Verifying files', async () => {
            const result = await store.verify()
            if (result.removed.length) resetEngine()
            api.ui.notify(
              !result.checked
                ? 'No Whisper files are downloaded yet.'
                : result.removed.length
                  ? 'Removed ' + result.removed.length + ' damaged file(s): ' + result.removed.join(', ') + '.'
                  : 'All ' + result.checked + ' Whisper files match their SHA-256 checksums.',
            )
          }),
        })

        const deleteAllBtn = el('button', {
          type: 'button',
          className: 'danger',
          textContent: 'Delete all',
          title: 'Delete all downloaded Whisper models and runtime files',
          onclick: act('Deleting', async () => {
            const ok = await api.ui.confirm({
              title: 'Delete all Whisper models?',
              confirmLabel: 'Delete',
              danger: true,
              message:
                'This removes all downloaded Whisper models and the ONNX runtime from this computer. Offline dictation will require downloading again.',
            })
            if (!ok) return
            const activeDownload = download
            activeDownload?.controller.abort()
            await activeDownload?.settled()
            resetEngine()
            await store.removeAll()
          }),
        })

        const root = el(
          'div',
          { className: 'whisper-voice', lang: 'en', dir: 'ltr' },
          el('label', { className: 'whisper-field' }, el('span', { textContent: 'Model' }), modelSelect),
          el('label', { className: 'whisper-field' }, el('span', { textContent: 'Language' }), langSelect),
          el(
            'section',
            { className: 'whisper-storage' },
            el('h3', { textContent: 'Offline model storage' }),
            stateText,
            dlBox,
            el('div', { className: 'whisper-actions' }, downloadBtn, verifyBtn, deleteAllBtn),
            modelList,
            el('p', { className: 'whisper-note', textContent: OFFLINE_NOTE }),
            el('p', { className: 'whisper-note', textContent: DHIVEHI_NOTE }),
          ),
        )
        container.append(root)

        const update = () => {
          modelSelect.value = settings.model
          langSelect.value = settings.language
          dlBox.hidden = !download
          if (download) {
            bar.value = download.fraction
            dlLabel.textContent = (download.label || 'Starting') + ' · ' + Math.round(download.fraction * 100) + '%'
          }

          const installed = new Set(storage?.installedModels ?? [])
          stateText.textContent = download
            ? 'Downloading model files…'
            : busy
              ? busy + '…'
              : !storage
                ? 'Checking…'
                : storage.ready
                  ? 'Installed · ' +
                    formatBytes(storage.bytes) +
                    ' · ' +
                    storage.installedModels.length +
                    (storage.installedModels.length === 1 ? ' model' : ' models')
                  : storage.files
                    ? 'Incomplete · ' + formatBytes(storage.bytes) + ' on disk'
                    : 'Not downloaded · about ' + formatBytes(storage.defaultDownloadBytes) + ' for Tiny'

          const working = !!busy || !!download
          downloadBtn.disabled = working || installed.has(settings.model)
          verifyBtn.disabled = working || !storage?.files
          deleteAllBtn.disabled = !!busy || !storage?.files

          modelList.replaceChildren(
            ...MODELS.map(model => {
              const isInstalled = installed.has(model.id)
              const rowBtn = isInstalled
                ? el('button', {
                    type: 'button',
                    className: 'secondary',
                    textContent: 'Remove',
                    disabled: working,
                    title: 'Delete ' + model.label + ' weights',
                    onclick: act('Removing ' + model.id, async () => {
                      const activeDownload = download
                      activeDownload?.controller.abort()
                      await activeDownload?.settled()
                      if (engineModelId === model.id) resetEngine()
                      await store.removeModel(model.id)
                    }),
                  })
                : el('button', {
                    type: 'button',
                    className: 'secondary',
                    textContent: 'Download',
                    disabled: working,
                    title: 'Download ' + model.label,
                    onclick: act('Downloading ' + model.id, async () => {
                      await ensureModelFiles(model.id, { ask: false })
                      api.ui.notify(model.label + ' is ready and works offline.')
                    }),
                  })

              return el(
                'li',
                { className: 'whisper-model-row' },
                el(
                  'div',
                  { className: 'whisper-model-meta' },
                  el('span', { className: 'whisper-model-name', textContent: model.label }),
                  el('span', {
                    className: 'whisper-model-sub',
                    textContent: (isInstalled ? 'Installed' : 'Not installed') + ' · ' + model.sizeLabel,
                  }),
                ),
                rowBtn,
              )
            }),
          )
        }

        update()
        views.add(update)
        void loadStorage()
        return () => views.delete(update)
      },
    }),
  )

  disposers.push(api.settings.onChange(applySettings))
  disposers.push(api.hooks.addAction('voice:stop', flushDeferredSync))
  disposers.push(api.hooks.addAction('voice:transcript', flushDeferredSync))
  void api.settings.getAll().then(applySettings).catch(() => undefined)
  void loadStorage()

  teardown = () => {
    stopped = true
    download?.controller.abort()
    resetEngine()
    if (providerDisposer) {
      try {
        providerDisposer()
      } catch {
        // Edzet cleans up remaining registrations.
      }
      providerDisposer = null
    }
    for (const dispose of disposers.splice(0).reverse()) {
      try {
        dispose()
      } catch {
        // Edzet cleans up remaining registrations.
      }
    }
    views.clear()
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}

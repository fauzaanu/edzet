// Read Aloud: a built-in Edzet plugin.
// It reads the open document or the selection aloud with Kokoro-82M v1.0,
// which runs on this computer in WebAssembly, inside the Edzet webview. The
// model, its runtime and the voices are not part of Edzet: they are
// downloaded once into the plugin's own data (api.data) with a SHA-256 check,
// and after that reading works offline.
//
//   text.js    Markdown to sentences, each with its place in the document
//   kokoro.js  the pinned downloads, the vocabulary, phonemes and the model call
//   assets.js  download, verify and delete the files in api.data
//   engine.js  the engine in a web worker (worker.js), or in the page
//   player.js  the sentence queue and Web Audio playback
//
// It uses only the public plugin API, starts no OS process and never calls
// Edzet Chat or an AI CLI.
import { createStore, formatBytes } from './assets.js'
import { startEngine } from './engine.js'
import { DEFAULT_VOICE, SPEEDS, VOICES, clampSpeed, voiceById } from './kokoro.js'
import { createPlayer } from './player.js'
import { prepare, shiftSentences } from './text.js'

const ENGLISH_ONLY = 'Kokoro v1.0 reads English text. Dhivehi (Thaana) and other scripts are skipped.'
const DECORATIONS = 'sentence'

let teardown = null

/** A small DOM builder: properties, `on<event>` listeners and element children. */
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
  const settings = { voice: DEFAULT_VOICE, speed: 1, highlight: true }
  const disposers = []
  /** One update function per mounted panel or settings page. */
  const views = new Set()
  let stopped = false
  let enginePromise = null
  let engine = null
  const loadedVoices = new Set()
  const voiceLoads = new Map()
  /** What is being read: the document, its text when the offsets were made, and the sentences. */
  let reading = null
  /** Bumped by every read and stop, so an earlier read that was still setting up gives way. */
  let ticket = 0
  /** The running download: { controller, label, fraction, promise }. */
  let download = null
  let storage = null
  let busy = ''
  let painted = ''
  let statusText = ''

  const cancelled = error => !!error?.cancelled || error?.name === 'AbortError'
  const report = (error, what = 'Read Aloud') => {
    if (stopped || cancelled(error)) return
    api.ui.notify(what + ': ' + String(error?.message ?? error))
  }

  // ---- Files ----

  const loadStorage = async () => {
    try { storage = await store.status() } catch { storage = null }
    if (!stopped) refresh()
  }

  function runDownload(files) {
    if (download) return download.promise
    const controller = new AbortController()
    const entry = { controller, label: '', fraction: 0, promise: null }
    download = entry
    entry.promise = api.jobs.run(({ signal, progress }) => store.download(files, { signal, progress(step) {
      entry.label = step.label
      entry.fraction = step.fraction
      progress(step.label ? 'Downloading ' + step.label : 'Downloaded', step.fraction)
      if (!stopped) refresh()
    } }), { label: 'Download Kokoro', signal: controller.signal }).finally(() => {
      if (download === entry) download = null
      void loadStorage()
    })
    refresh()
    return entry.promise
  }

  /** Makes sure the engine and a voice are on disk. With `ask`, the first large download is confirmed. */
  async function ensureFiles(voiceId, ask) {
    let missing = await store.missing(voiceId)
    if (!missing.length) return true
    if (ask && !download && missing.some(file => store.runtime.includes(file))) {
      const ok = await api.ui.confirm({ title: 'Download the voice model?', confirmLabel: 'Download',
        message: 'Read Aloud uses Kokoro-82M v1.0, which runs on this computer. It needs a one-time download of ' +
          formatBytes(missing.reduce((sum, file) => sum + file.size, 0)) + '. After that it works offline. ' + ENGLISH_ONLY })
      if (!ok) return false
    }
    while (missing.length) {
      await runDownload(missing)
      missing = await store.missing(voiceId)
    }
    return true
  }

  // ---- Engine ----

  function resetEngine() {
    engine?.dispose()
    engine = null
    enginePromise = null
    loadedVoices.clear()
    voiceLoads.clear()
  }

  function ensureEngine() {
    enginePromise ??= startEngine(
      async () => Object.fromEntries(await Promise.all(store.runtime.map(async file => [file.id, await store.read(file)]))),
      { workerUrl: '/edzet-plugins/' + api.plugin.id + '/worker.js',
        onFallback: reason => console.warn('Read Aloud runs Kokoro in the page: its worker did not start (' + reason + ').') },
    ).then(started => {
      if (stopped) {
        started.dispose()
        throw Object.assign(new Error('Cancelled.'), { cancelled: true })
      }
      engine = started
      return started
    })
    const mine = enginePromise
    mine.catch(() => { if (enginePromise === mine) enginePromise = null })
    return mine
  }

  async function loadVoice(started, voiceId) {
    if (loadedVoices.has(voiceId)) return
    let loading = voiceLoads.get(voiceId)
    if (!loading) {
      loading = (async () => {
        await ensureFiles(voiceId, false)
        started.setVoice(voiceId, await store.read(store.voiceFile(voiceId)))
        loadedVoices.add(voiceId)
      })().finally(() => voiceLoads.delete(voiceId))
      voiceLoads.set(voiceId, loading)
    }
    await loading
  }

  /** One sentence to 24 kHz PCM, with the voice and speed chosen now. */
  async function synth(sentence, signal) {
    const { voice, speed } = settings
    const started = await ensureEngine()
    await loadVoice(started, voice)
    if (signal.aborted) throw Object.assign(new Error('Cancelled.'), { cancelled: true })
    return started.synth({ text: sentence.text, voice, speed }, { signal })
  }

  // ---- Player ----

  const player = createPlayer({
    createContext() {
      const Context = globalThis.AudioContext ?? globalThis.webkitAudioContext
      if (!Context) throw new Error('This system has no Web Audio.')
      return new Context()
    },
    synth,
    onState(state) {
      if (state.status === 'idle') reading = null
      if (!stopped) refresh()
    },
    onError(error) {
      // A file that failed its check was removed: the engine starts again from a new download.
      resetEngine()
      void loadStorage()
      report(error)
    },
  })

  function stopReading() {
    ticket++
    player.stop()
  }

  async function read(mode) {
    try {
      // First, while the click or command still counts as a user gesture.
      player.unlock()
    } catch (error) {
      return report(error)
    }
    const doc = api.editor.getActiveDocument()
    if (!doc) return api.ui.notify('Open a document to read it aloud.')
    const content = api.editor.getContent()
    let range
    if (mode === 'selection') {
      const selection = api.editor.getSelection()
      if (!selection || selection.end <= selection.start) return api.ui.notify('Select some text to read it aloud.')
      range = { from: selection.start, to: selection.end }
    }
    const prepared = prepare(content, range)
    if (!prepared.sentences.length) {
      return api.ui.notify(!content.trim() ? 'This document is empty.'
        : prepared.thaana ? 'This text is Dhivehi (Thaana). Read Aloud uses Kokoro v1.0, which reads English only.'
          : 'There is no English text to read here. Kokoro v1.0 reads English only.')
    }
    if (prepared.skipped && prepared.thaana) api.ui.notify('Reading the English text only. Kokoro v1.0 cannot read Dhivehi (Thaana).')
    stopReading()
    const mine = ticket
    try {
      if (!(await ensureFiles(settings.voice, true))) return
    } catch (error) {
      return report(error, 'Read Aloud could not download its files')
    }
    if (stopped || mine !== ticket || api.editor.getActiveDocument()?.id !== doc.id) return
    const now = api.editor.getContent()
    reading = { documentId: doc.id, content: now, sentences: shiftSentences(prepared.sentences, content, now) }
    player.load(reading.sentences)
  }

  function togglePause() {
    if (player.state().status === 'idle') return api.ui.notify('Nothing is being read.')
    try { player.unlock() } catch { /* The context exists while something is read. */ }
    player.toggle()
  }

  /** The sentence in play gets a mark on the page; pausing, stopping and leaving the document clear it. */
  function paint() {
    const state = player.state()
    const sentence = player.current()
    const show = settings.highlight && reading && state.status === 'playing' && !state.buffering && sentence &&
      sentence.start >= 0 && api.editor.getActiveDocument()?.id === reading.documentId
    const key = show ? sentence.start + ':' + sentence.end : ''
    if (key === painted) return
    painted = key
    if (show) {
      api.editor.setDecorations(DECORATIONS, [{ start: sentence.start, end: sentence.end, severity: 'info',
        className: 'read-aloud-sentence', message: 'Read Aloud is reading this sentence.' }])
    } else {
      api.editor.clearDecorations(DECORATIONS)
    }
  }

  // ---- Settings ----

  function applySettings(values) {
    const voice = voiceById(values?.voice).id
    const speed = clampSpeed(values?.speed ?? 1)
    const highlight = values?.highlight !== false
    const changed = voice !== settings.voice || speed !== settings.speed
    Object.assign(settings, { voice, speed, highlight })
    if (changed) player.invalidate()
    if (!stopped) refresh()
  }
  function setSetting(key, value) {
    applySettings({ ...settings, [key]: value })
    void api.settings.set(key, settings[key]).catch(error => report(error, 'Read Aloud could not save its settings'))
  }

  // ---- Chrome ----

  const summary = () => {
    const state = player.state()
    if (download) return 'Downloading ' + Math.round(download.fraction * 100) + '%'
    if (state.status === 'idle') return 'Read aloud'
    const place = (state.index + 1) + '/' + state.total
    if (state.status === 'paused') return 'Paused ' + place
    return state.buffering ? 'Preparing voice' : 'Reading ' + place
  }

  const voiceField = () => {
    const select = el('select', { 'aria-label': 'Voice', onchange: () => setSetting('voice', select.value) },
      ...VOICES.map(voice => el('option', { value: voice.id, textContent: voice.label })))
    return { node: el('label', { className: 'read-aloud-field' }, el('span', { textContent: 'Voice' }), select),
      sync() { select.value = settings.voice } }
  }
  const speedField = () => {
    const select = el('select', { 'aria-label': 'Speed', onchange: () => setSetting('speed', Number(select.value)) },
      ...SPEEDS.map(speed => el('option', { value: String(speed), textContent: speed + 'x' })))
    return { node: el('label', { className: 'read-aloud-field' }, el('span', { textContent: 'Speed' }), select),
      sync() { select.value = String(SPEEDS.includes(settings.speed) ? settings.speed : 1) } }
  }
  const downloadRow = () => {
    const bar = el('progress', { max: 1, value: 0 })
    const label = el('span', {})
    const node = el('div', { className: 'read-aloud-download', hidden: true }, bar,
      el('div', { className: 'read-aloud-download-row' }, label,
        el('button', { type: 'button', className: 'secondary', textContent: 'Cancel', title: 'Cancel the download',
          onclick: () => download?.controller.abort() })))
    return { node, sync() {
      node.hidden = !download
      if (!download) return
      bar.value = download.fraction
      label.textContent = (download.label || 'Starting') + ' · ' + Math.round(download.fraction * 100) + '%'
    } }
  }

  const panel = api.ui.registerPanel({
    id: 'player',
    title: 'Read Aloud',
    defaultSide: 'right',
    defaultVisible: false,
    render(container) {
      const now = el('p', { className: 'read-aloud-now', dir: 'auto' })
      const count = el('p', { className: 'read-aloud-count' })
      const previous = el('button', { type: 'button', className: 'secondary', textContent: 'Prev', title: 'Previous sentence', onclick: () => player.previous() })
      const main = el('button', { type: 'button', className: 'primary', onclick: () => {
        if (player.state().status === 'idle') void read('document')
        else togglePause()
      } })
      const stop = el('button', { type: 'button', className: 'secondary', textContent: 'Stop', title: 'Stop reading', onclick: stopReading })
      const next = el('button', { type: 'button', className: 'secondary', textContent: 'Next', title: 'Next sentence', onclick: () => player.next() })
      const voice = voiceField()
      const speed = speedField()
      const progress = downloadRow()
      const root = el('div', { className: 'read-aloud' }, now, count,
        el('div', { className: 'read-aloud-transport' }, previous, main, stop, next), voice.node, speed.node, progress.node,
        el('p', { className: 'read-aloud-note', textContent: ENGLISH_ONLY }))
      container.append(root)

      const update = () => {
        const state = player.state()
        const idle = state.status === 'idle'
        const sentence = player.current()
        now.textContent = sentence ? sentence.text : download ? 'Downloading the voice model. Reading starts when it is done.'
          : 'Read the open document, or select text and run Read Selection.'
        now.className = 'read-aloud-now' + (sentence ? '' : ' read-aloud-quiet')
        count.hidden = idle
        count.textContent = idle ? '' : state.buffering && state.status === 'playing' ? 'Preparing sentence ' + (state.index + 1) + ' of ' + state.total
          : (state.status === 'paused' ? 'Paused at ' : 'Sentence ') + (state.index + 1) + ' of ' + state.total
        main.textContent = idle ? 'Read' : state.status === 'paused' ? 'Resume' : 'Pause'
        main.title = idle ? 'Read the open document' : state.status === 'paused' ? 'Resume reading' : 'Pause reading'
        previous.disabled = idle || state.index <= 0
        next.disabled = idle || state.index + 1 >= state.total
        stop.disabled = idle
        voice.sync()
        speed.sync()
        progress.sync()
      }
      update()
      views.add(update)
      return () => views.delete(update)
    },
  })
  disposers.push(() => panel.dispose())

  const status = api.ui.registerStatusItem({
    id: 'status',
    align: 'right',
    priority: 40,
    text: statusText = summary(),
    tooltip: 'Read Aloud. Click for the player.',
    icon: 'Volume2',
    when: context => !!context.document,
    onClick() { panel.toggle() },
  })
  disposers.push(() => status.dispose())

  function refresh() {
    const text = summary()
    if (text !== statusText) {
      statusText = text
      status.update({ text })
    }
    paint()
    for (const update of views) update()
  }

  disposers.push(api.ui.registerSettingsTab({
    id: 'settings',
    title: 'Read Aloud',
    icon: 'Volume2',
    render(container) {
      const voice = voiceField()
      const speed = speedField()
      const highlight = el('input', { type: 'checkbox', onchange: () => setSetting('highlight', highlight.checked) })
      const state = el('p', {})
      const progress = downloadRow()
      const act = (label, work) => async () => {
        busy = label
        refresh()
        try { await work() } catch (error) { report(error) } finally {
          busy = ''
          await loadStorage()
        }
      }
      const downloadButton = el('button', { type: 'button', className: 'primary', textContent: 'Download', title: 'Download the engine and the chosen voice',
        onclick: act('Downloading', async () => {
          await ensureFiles(settings.voice, false)
          api.ui.notify('Read Aloud is ready and works offline.')
        }) })
      const verifyButton = el('button', { type: 'button', className: 'secondary', textContent: 'Verify', title: 'Check every file against its SHA-256',
        onclick: act('Checking the files', async () => {
          const result = await store.verify()
          if (result.removed.length) resetEngine()
          api.ui.notify(!result.checked ? 'Nothing is downloaded yet.'
            : result.removed.length ? 'Removed ' + result.removed.length + ' damaged ' + (result.removed.length === 1 ? 'file' : 'files') + ': ' + result.removed.join(', ') + '. Download again to restore.'
              : 'All ' + result.checked + ' files match their checksums.')
        }) })
      const deleteButton = el('button', { type: 'button', className: 'danger', textContent: 'Delete', title: 'Delete the downloaded engine and voices',
        onclick: act('Deleting', async () => {
          if (!(await api.ui.confirm({ title: 'Delete the voice model?', confirmLabel: 'Delete', danger: true,
            message: 'This removes the downloaded Kokoro engine and voices from this computer. Reading aloud will need the download again.' }))) return
          download?.controller.abort()
          stopReading()
          resetEngine()
          await store.remove()
        }) })
      const root = el('div', { className: 'read-aloud' }, voice.node, speed.node,
        el('label', { className: 'read-aloud-check' }, highlight, el('span', { textContent: 'Highlight the sentence being read' })),
        el('section', { className: 'read-aloud-storage' },
          el('h3', { textContent: 'Model storage' }), state, progress.node,
          el('div', { className: 'read-aloud-actions' }, downloadButton, verifyButton, deleteButton),
          el('p', { className: 'read-aloud-note', textContent: 'Kokoro-82M v1.0 runs on this computer. Its files are kept in Edzet\'s app data for this plugin, not in your folders, and reading works offline once they are downloaded.' }),
          el('p', { className: 'read-aloud-note', textContent: ENGLISH_ONLY })))
      container.append(root)

      const update = () => {
        voice.sync()
        speed.sync()
        highlight.checked = settings.highlight
        progress.sync()
        state.textContent = busy && !download ? busy + '…'
          : !storage ? 'Checking…'
            : storage.ready ? 'Installed · ' + formatBytes(storage.bytes) + ' · ' + storage.voices.length + (storage.voices.length === 1 ? ' voice' : ' voices')
              : storage.files ? 'Incomplete · ' + formatBytes(storage.bytes) + ' on disk'
                : 'Not downloaded · about ' + formatBytes(storage.downloadBytes)
        const working = !!busy || !!download
        downloadButton.disabled = working || !!storage?.ready && storage.voices.includes(settings.voice)
        verifyButton.disabled = working || !storage?.files
        deleteButton.disabled = !!busy || !storage?.files
      }
      update()
      views.add(update)
      void loadStorage()
      return () => views.delete(update)
    },
  }))

  // ---- Commands ----

  const command = (id, name, description, run) => disposers.push(api.commands.registerCommand({ id, name, description, category: 'Read Aloud', run }))
  command('read-document', 'Read Document', 'Read the open document aloud', () => { void read('document') })
  command('read-selection', 'Read Selection', 'Read the selected text aloud', () => { void read('selection') })
  command('pause-resume', 'Pause / Resume', 'Pause or resume reading aloud', togglePause)
  command('stop', 'Stop Read Aloud', 'Stop reading aloud', stopReading)
  disposers.push(api.ui.registerSelectionAction({ id: 'read', label: 'Read aloud', title: 'Read the selection aloud', run: () => { void read('selection') } }))

  // ---- The document ----

  const leftDocument = () => {
    if (reading && api.editor.getActiveDocument()?.id !== reading.documentId) stopReading()
    else refresh()
  }
  disposers.push(api.hooks.addAction('document:open', leftDocument))
  disposers.push(api.hooks.addAction('document:close', () => { if (reading) stopReading(); else refresh() }))
  disposers.push(api.hooks.addAction('vault:close', () => { if (reading) stopReading() }))
  disposers.push(api.hooks.addAction('mode:change', leftDocument))
  disposers.push(api.hooks.addAction('document:change', () => {
    if (!reading || api.editor.getActiveDocument()?.id !== reading.documentId) return
    const now = api.editor.getContent()
    if (now === reading.content) return
    // The sentences keep their places as the writer edits around them.
    reading.sentences = shiftSentences(reading.sentences, reading.content, now)
    reading.content = now
    player.relocate(reading.sentences)
    paint()
  }))

  disposers.push(api.settings.onChange(applySettings))
  void api.settings.getAll().then(applySettings).catch(() => undefined)
  void loadStorage()

  teardown = () => {
    stopped = true
    ticket++
    download?.controller.abort()
    player.close()
    resetEngine()
    try { api.editor.clearDecorations() } catch { /* The API is already closed. */ }
    for (const dispose of disposers.splice(0).reverse()) {
      try { dispose() } catch { /* Edzet removes what is left. */ }
    }
    views.clear()
    reading = null
  }
}

export function deactivate() {
  teardown?.()
  teardown = null
}

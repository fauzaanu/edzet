// Phase 3 End-to-End Voice Input integration tests running three voice providers
// side-by-side through the real Plugin 3.0 runtime + VoiceController + audioCapture:
//   1. Bundled `whisper-voice` (local offline ONNX/WASM worker)
//   2. Third-party `cloud-stt` (batch WAV upload via audio.toWav() + api.net.request + api.secrets)
//   3. Third-party `stream-stt` (real-time streaming startSession + emitInterim + emitFinal)
//
// Verifies provider switching, voice:beforeInsert transform & cancel, Chat draft lock
// transcript recovery (Copy & Insert), mid-recording plugin disable abort + track
// release, and Safe Mode pausing third-party providers while keeping whisper-voice active.
// Run with: npm test
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { chatVoiceTarget } from './chatVoiceTarget.mjs'
import { documentRecord, manifest, startHarness } from './pluginHarness.mjs'

const whisperFolder = new URL('../../internal/plugins/bundled/whisper-voice/', import.meta.url)
const whisperDeclared = JSON.parse(readFileSync(new URL('edzet-plugin.json', whisperFolder), 'utf8'))
const whisperModels = await import(new URL('models.js', whisperFolder).href)
const openrouterVoiceFolder = new URL('../../internal/plugins/bundled/openrouter-voice/', import.meta.url)
const openrouterVoiceDeclared = JSON.parse(readFileSync(new URL('edzet-plugin.json', openrouterVoiceFolder), 'utf8'))

const turn = () => new Promise(resolve => setImmediate(resolve))
const until = async (cond, what = 'condition') => {
  for (let i = 0; i < 4000; i++) {
    if (await cond()) return
    await turn()
  }
  assert.fail(what + ' never happened')
}

// ---- Stand-in Web Worker for bundled whisper-voice ----

class FakeWhisperWorker {
  static instances = []
  static reply = 'Local offline Whisper transcript.'
  constructor(url, opts) {
    Object.assign(this, { url, opts, terminated: false, jobs: [] })
    FakeWhisperWorker.instances.push(this)
  }
  postMessage(msg) {
    if (msg.type === 'init') {
      setImmediate(() => this.onmessage?.({ data: { type: 'ready' } }))
    } else if (msg.type === 'transcribe') {
      this.jobs.push(msg)
      setImmediate(() => {
        if (this.terminated) return
        this.onmessage?.({
          data: {
            type: 'result',
            id: msg.id,
            result: { text: FakeWhisperWorker.reply, language: 'en' },
          },
        })
      })
    }
  }
  terminate() {
    this.terminated = true
  }
}

// ---- Stand-in Microphone + AudioContext (AudioWorkletNode) ----

function createMockMicEnv() {
  const state = {
    tracksStopped: 0,
    activeTracks: 0,
    workletPort: null,
    audioClosed: false,
  }
  const origNav = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const origAC = globalThis.AudioContext
  const origAWN = globalThis.AudioWorkletNode
  const origCreateURL = URL.createObjectURL
  const origRevokeURL = URL.revokeObjectURL
  const clipboard = []

  Object.defineProperty(globalThis, 'navigator', {
    configurable: true,
    value: {
      mediaDevices: {
        async getUserMedia() {
          state.activeTracks++
          let stopped = false
          const track = {
            kind: 'audio',
            readyState: 'live',
            stop() {
              if (stopped) return
              stopped = true
              this.readyState = 'ended'
              state.tracksStopped++
              state.activeTracks--
            },
          }
          return { getTracks: () => [track] }
        },
      },
      clipboard: {
        async writeText(text) {
          clipboard.push(text)
        },
      },
    },
  })

  globalThis.AudioContext = class {
    constructor() {
      this.sampleRate = 16000
      this.state = 'running'
      this.destination = {}
      this.audioWorklet = {
        async addModule() {},
      }
    }
    createMediaStreamSource() {
      return { connect() {}, disconnect() {} }
    }
    createGain() {
      return { gain: { value: 0 }, connect() {}, disconnect() {} }
    }
    async close() {
      state.audioClosed = true
      this.state = 'closed'
    }
  }

  globalThis.AudioWorkletNode = class {
    constructor() {
      this.port = { onmessage: null, close() {} }
      state.workletPort = this.port
    }
    connect() {}
    disconnect() {}
  }

  URL.createObjectURL = () => 'blob:mock-worklet'
  URL.revokeObjectURL = () => {}

  const origDateNow = Date.now
  let clockOffsetMs = 0
  Date.now = () => origDateNow() + clockOffsetMs

  const feedAudio = async (durationSec = 0.4, amplitude = 0.25) => {
    const samples = new Float32Array(Math.round(16000 * durationSec))
    for (let i = 0; i < samples.length; i++) samples[i] = amplitude * Math.sin((2 * Math.PI * 440 * i) / 16000)
    state.workletPort?.onmessage?.({ data: samples })
    clockOffsetMs += Math.max(180, Math.round(durationSec * 1000))
    await new Promise(resolve => setImmediate(resolve))
  }

  const restore = () => {
    Date.now = origDateNow
    if (origNav) Object.defineProperty(globalThis, 'navigator', origNav)
    else delete globalThis.navigator
    if (origAC !== undefined) globalThis.AudioContext = origAC
    else delete globalThis.AudioContext
    if (origAWN !== undefined) globalThis.AudioWorkletNode = origAWN
    else delete globalThis.AudioWorkletNode
    URL.createObjectURL = origCreateURL
    URL.revokeObjectURL = origRevokeURL
  }

  return { state, clipboard, feedAudio, restore }
}

// ---- Suite Setup ----

let h
let disconnect
let voice
let chat = chatVoiceTarget()
function resetDraft(value) {
  chat = chatVoiceTarget({ value, selectionStart: value.length, selectionEnd: value.length })
}
let mic
let realDigest
let netCalls
let downloads
let safeModeState = { active: false, reason: '' }

const openrouterVoiceManifest = (overrides = {}) =>
  manifest('openrouter-voice', {
    name: openrouterVoiceDeclared.name,
    version: openrouterVoiceDeclared.version,
    icon: openrouterVoiceDeclared.icon,
    styles: openrouterVoiceDeclared.styles,
    source: 'bundled',
    path: '',
    permissions: openrouterVoiceDeclared.permissions,
    settingsSchema: openrouterVoiceDeclared.settingsSchema,
    ...overrides,
  })

const whisperManifest = (overrides = {}) =>
  manifest('whisper-voice', {
    name: whisperDeclared.name,
    version: whisperDeclared.version,
    icon: whisperDeclared.icon,
    styles: whisperDeclared.styles,
    source: 'bundled',
    path: '',
    permissions: whisperDeclared.permissions,
    ...overrides,
  })

const cloudManifest = (overrides = {}) =>
  manifest('cloud-stt', {
    name: 'Cloud STT',
    source: 'github',
    permissions: ['voice:provider', 'network', 'storage'],
    ...overrides,
  })

const streamManifest = (overrides = {}) =>
  manifest('stream-stt', {
    name: 'Stream STT',
    source: 'local',
    permissions: ['voice:provider', 'network'],
    ...overrides,
  })

const hookManifest = (overrides = {}) =>
  manifest('voice-filter', {
    name: 'Voice Filter',
    source: 'local',
    permissions: [],
    ...overrides,
  })

before(async () => {
  mic = createMockMicEnv()
  globalThis.Worker = FakeWhisperWorker
  FakeWhisperWorker.instances.length = 0

  h = await startHarness('voice-e2e')
  h.backend.handlers['pluginservice.SyncProviders'] = () => undefined
  h.backend.handlers['pluginservice.GetSafeMode'] = () => safeModeState
  h.backend.handlers['pluginservice.SetSafeMode'] = active => {
    safeModeState = { active: !!active, reason: active ? 'manual' : '' }
    return safeModeState
  }

  // Seed secrets for cloud-stt and openrouter-voice
  h.backend.secrets['cloud-stt'] = { apiKey: 'sk-test-cloud-secret' }
  h.backend.secrets['openrouter-voice'] = { apiKey: 'sk-or-v1-e2e-voice-test' }

  // The open document must remain untouched by all providers.
  h.backend.documents.set('doc1', documentRecord('doc1', { title: 'Draft', body: 'Start.' }))

  // Load real bundled openrouter-voice and whisper-voice sources
  h.sources['openrouter-voice'] = Object.fromEntries(
    readdirSync(openrouterVoiceFolder)
      .filter(name => /\.(js|css)$/.test(name))
      .map(name => [
        name,
        readFileSync(new URL(name, openrouterVoiceFolder), 'utf8').replace(
          /from '\.\//g,
          "from '/edzet-plugins/openrouter-voice/",
        ),
      ]),
  )
  h.sources['whisper-voice'] = Object.fromEntries(
    readdirSync(whisperFolder)
      .filter(name => /\.(js|css)$/.test(name))
      .map(name => [
        name,
        readFileSync(new URL(name, whisperFolder), 'utf8').replace(
          /from '\.\//g,
          "from '/edzet-plugins/whisper-voice/",
        ),
      ]),
  )

  // Third-party cloud batch provider (uses audio.toWav() + api.secrets + api.net.request)
  h.sources['cloud-stt'] = {
    'index.js': `export function activate(api) {
      api.voice.registerProvider({
        id: 'cloud',
        name: 'Cloud Whisper API',
        local: false,
        defaultModel: 'whisper-large-v3',
        languages: [{ code: 'auto', label: 'Auto' }, { code: 'en', label: 'English' }, { code: 'dv', label: 'Dhivehi' }],
        async status() {
          const hasKey = await api.secrets.has('apiKey')
          return hasKey ? { ready: true, message: 'API key saved' } : { ready: false, needsSetup: true, message: 'Add API key' }
        },
        listModels() { return [{ id: 'whisper-large-v3', label: 'Whisper Large v3' }] },
        async transcribe(audio, options, ctx) {
          const key = await api.secrets.get('apiKey')
          const wav = audio.toWav()
          if (globalThis.__cloudDelay) {
            await new Promise(resolve => {
              globalThis.__resolveCloud = resolve
              ctx.signal.addEventListener('abort', () => resolve(), { once: true })
            })
          }
          const res = await api.net.request({
            url: 'https://stt.example/v1/transcribe',
            method: 'POST',
            headers: { Authorization: 'Bearer ' + key, 'X-Model': options.model || '', 'X-Wav-Bytes': String(wav.byteLength) },
            body: 'wav:' + wav.byteLength,
            responseType: 'json',
            signal: ctx.signal,
          })
          return { text: res.json.text, language: options.language || 'en' }
        },
      })
    }`,
  }

  // Third-party streaming provider (implements startSession + emitInterim + emitFinal + abort)
  h.sources['stream-stt'] = {
    'index.js': `export function activate(api) {
      globalThis.__streamLog = { pushed: 0, aborted: 0, finished: 0 }
      api.voice.registerProvider({
        id: 'live',
        name: 'Live Dhivehi Stream',
        local: false,
        defaultModel: 'dv-live-1',
        languages: [{ code: 'dv', label: 'Dhivehi (ދިވެހި)' }, { code: 'en', label: 'English' }],
        status: () => ({ ready: true, message: 'Connected' }),
        async startSession(options, ctx) {
          globalThis.__streamCtx = ctx
          return {
            pushAudio(chunk) {
              globalThis.__streamLog.pushed += chunk.length
              ctx.emitInterim('ދިވެހި ލިޔުން…')
            },
            async finish() {
              globalThis.__streamLog.finished++
              ctx.emitFinal('ދިވެހި ލިޔުން')
              return { text: 'ދިވެހި ލިޔުން ފުރިހަމަ', language: 'dv' }
            },
            abort() {
              globalThis.__streamLog.aborted++
            },
          }
        },
      })
    }`,
  }

  // Hook plugin for testing voice:beforeInsert transform & cancellation + voice:start/stop/transcript
  h.sources['voice-filter'] = {
    'index.js': `export function activate(api) {
      globalThis.__voiceEvents = []
      globalThis.__voiceFilterMode = 'pass'
      api.hooks.addAction('voice:start', payload => globalThis.__voiceEvents.push(['start', payload]))
      api.hooks.addAction('voice:stop', payload => globalThis.__voiceEvents.push(['stop', payload]))
      api.hooks.addAction('voice:transcript', payload => globalThis.__voiceEvents.push(['transcript', payload]))
      api.hooks.addFilter('voice:beforeInsert', payload => {
        if (globalThis.__voiceFilterMode === 'transform') {
          return { ...payload, text: payload.text.toUpperCase() + ' [EDITED]' }
        }
        if (globalThis.__voiceFilterMode === 'cancel') {
          return { cancel: true }
        }
        return payload
      })
    }`,
  }

  // SHA-256 stand-in for whisper-voice pinned files
  const pinned = whisperModels.ALL_PINNED_FILES
  realDigest = crypto.subtle.digest.bind(crypto.subtle)
  crypto.subtle.digest = async (algorithm, bytes) => {
    const view = new Uint8Array(bytes.buffer ?? bytes, bytes.byteOffset ?? 0, bytes.byteLength)
    const pin = view[0] === 0 && pinned[view[1] - 1]
    return pin && pin.size === view.length ? Uint8Array.from(Buffer.from(pin.sha256, 'hex')).buffer : realDigest(algorithm, bytes)
  }

  netCalls = []
  downloads = []
  h.backend.netFetch = async (url, init) => {
    if (url.endsWith('/net/cancel')) return new Response('{"ok":true}')
    const body = JSON.parse(init.body)
    if (url.endsWith('/edzet-plugin-io/net/download')) {
      downloads.push(body)
      const file = pinned.find(item => item.url === body.url)
      const standIn = Buffer.alloc(file.size)
      standIn[1] = pinned.indexOf(file) + 1
      ;(h.backend.data[body.scope]['whisper-voice'] ??= new Map()).set(body.path, standIn)
      const events = [
        { type: 'progress', received: 0, total: file.size },
        { type: 'done', received: file.size, total: file.size, status: 200, url: body.url, path: body.path, size: file.size, sha256: body.expectedSha256 },
      ]
      return new Response(events.map(e => JSON.stringify(e) + '\n').join(''))
    }
    if (url.endsWith('/edzet-plugin-io/net/request')) {
      netCalls.push(body)
      if (body.url.endsWith('/api/v1/models')) {
        return Response.json({
          status: 200,
          statusText: 'OK',
          url: body.url,
          headers: { 'content-type': 'application/json' },
          bodyText: JSON.stringify({
            data: [
              {
                id: 'google/gemini-3.8-flash',
                name: 'Google: Gemini 3.8 Flash',
                architecture: { input_modalities: ['text', 'audio'], output_modalities: ['text'] },
                supported_parameters: ['temperature', 'reasoning'],
                reasoning: { mandatory: true, supported_efforts: ['high', 'medium', 'low'] },
              },
            ],
          }),
        })
      }
      if (body.url.endsWith('/api/v1/audio/transcriptions/models')) {
        return Response.json({
          status: 200,
          statusText: 'OK',
          url: body.url,
          headers: { 'content-type': 'application/json' },
          bodyText: JSON.stringify({
            data: [{ id: 'google/gemini-3.5-transcribe', name: 'Google: Gemini 3.5 Transcribe' }],
          }),
        })
      }
      if (body.url.endsWith('/api/v1/chat/completions')) {
        return Response.json({
          status: 200,
          statusText: 'OK',
          url: body.url,
          headers: { 'content-type': 'application/json' },
          bodyText: JSON.stringify({
            choices: [{ message: { content: 'ދިވެހި ބަހުން ލިޔެވުނު ޖުމްލައެކެވެ.' } }],
          }),
        })
      }
      const payload = JSON.stringify({ text: 'Cloud WAV transcript.' })
      return Response.json({
        status: 200,
        statusText: 'OK',
        url: body.url,
        headers: { 'content-type': 'application/json' },
        bodyText: payload,
      })
    }
    throw new Error('unexpected netFetch url: ' + url)
  }

  disconnect = h.plugins.start()
  await h.flush()
  const vcMod = await h.load('/src/lib/voice/voiceController.svelte.ts')
  voice = vcMod.voice
  assert.equal(await h.editor.open('doc1'), true)
  resetDraft('Start.')
})

after(() => {
  disconnect?.()
  if (realDigest) crypto.subtle.digest = realDigest
  delete globalThis.Worker
  mic?.restore()
  return h?.server.close()
})

// ---- E2E Tests ----

test('all three voice providers run side-by-side and switch cleanly (Whisper, Cloud WAV, Live Stream)', async () => {
  await h.use(whisperManifest(), cloudManifest(), streamManifest(), hookManifest())
  assert.equal(h.plugins.voiceProviders.length, 3)
  assert.deepEqual(
    h.plugins.voiceProviders.map(p => p.key).sort(),
    ['cloud-stt:voice:cloud', 'stream-stt:voice:live', 'whisper-voice:voice:whisper'],
  )

  // 1) Switch to Cloud batch provider -> uses audio.toWav() + api.secrets + api.net.request
  voice.setProvider('cloud-stt:voice:cloud')
  await voice.start(chat)
  assert.equal(voice.phase, 'listening')
  await mic.feedAudio(0.4)
  await voice.stop('user')
  assert.equal(voice.phase, 'idle')
  assert.equal(mic.state.activeTracks, 0, 'mic track released synchronously')
  assert.equal(netCalls.length, 1)
  assert.equal(netCalls[0].headers.Authorization, 'Bearer sk-test-cloud-secret')
  assert.ok(Number(netCalls[0].headers['X-Wav-Bytes']) > 44, 'WAV header + PCM bytes sent')
  assert.equal(chat.element.value, 'Start. Cloud WAV transcript.')
  assert.equal(h.editor.draft.document.body, 'Start.')
  for (const event of ['start', 'transcript']) {
    assert.ok(globalThis.__voiceEvents.some(([kind, payload]) => kind === event && payload.target === 'chat'))
  }

  // 2) Switch to Streaming provider -> emits interim, emits live Dhivehi final, deduplicates finish()
  voice.setProvider('stream-stt:voice:live')
  await voice.start(chat)
  assert.equal(voice.phase, 'listening')
  await mic.feedAudio(0.3)
  assert.equal(voice.interimText, 'ދިވެހި ލިޔުން…')
  await voice.stop('user')
  assert.equal(voice.phase, 'idle')
  assert.equal(globalThis.__streamLog.finished, 1)
  assert.ok(globalThis.__streamLog.pushed > 0)
  // emitFinal inserted 'ދިވެހި ލިޔުން' and deduplicated finish() appended only 'ފުރިހަމަ'
  assert.equal(chat.element.value, 'Start. Cloud WAV transcript. ދިވެހި ލިޔުން ފުރިހަމަ')

  // 3) Switch to bundled Whisper Voice -> triggers prepare() confirmation, downloads pinned files, runs worker
  voice.setProvider('whisper-voice:voice:whisper')
  const startPromise = voice.start(chat)
  await until(() => h.plugins.activeConfirm, 'whisper model download confirmation')
  h.plugins.activeConfirm.resolve(true)
  await startPromise
  assert.equal(voice.phase, 'listening')
  assert.equal(downloads.length, 5)
  await mic.feedAudio(0.5)
  await voice.stop('user')
  assert.equal(voice.phase, 'idle')
  assert.equal(
    chat.element.value,
    'Start. Cloud WAV transcript. ދިވެހި ލިޔުން ފުރިހަމަ Local offline Whisper transcript.',
  )
})

test('voice:beforeInsert transforms and cancels transcripts cleanly', async () => {
  voice.setProvider('whisper-voice:voice:whisper')
  resetDraft('Doc:')

  // Transform filter
  globalThis.__voiceFilterMode = 'transform'
  globalThis.__voiceEvents.length = 0
  await voice.start(chat)
  await mic.feedAudio(0.3)
  await voice.stop('user')
  assert.equal(chat.element.value, 'Doc: LOCAL OFFLINE WHISPER TRANSCRIPT. [EDITED]')
  assert.ok(globalThis.__voiceEvents.some(([kind, p]) => kind === 'transcript' && p.inserted === true))

  // Cancel filter suppresses insertion
  globalThis.__voiceFilterMode = 'cancel'
  globalThis.__voiceEvents.length = 0
  const beforeBody = chat.element.value
  await voice.start(chat)
  await mic.feedAudio(0.3)
  await voice.stop('user')
  assert.equal(chat.element.value, beforeBody)
  assert.ok(globalThis.__voiceEvents.some(([kind, p]) => kind === 'transcript' && p.inserted === false))

  globalThis.__voiceFilterMode = 'pass'
})

test('Chat draft lock mid-transcription routes transcript to Recovery Bar with working Copy and Insert', async () => {
  voice.setProvider('cloud-stt:voice:cloud')
  resetDraft('Locked chat.')
  globalThis.__cloudDelay = true

  await voice.start(chat)
  await mic.feedAudio(0.4)
  const stopPromise = voice.stop('user')
  await until(() => voice.phase === 'transcribing' && typeof globalThis.__resolveCloud === 'function', 'transcribing in flight')

  // AI run locks the draft while cloud transcription is in flight!
  chat.element.readOnly = true
  const resolveCloud = globalThis.__resolveCloud
  globalThis.__resolveCloud = null
  resolveCloud()
  await stopPromise
  globalThis.__cloudDelay = false

  assert.equal(voice.phase, 'idle')
  assert.equal(chat.element.value, 'Locked chat.', 'locked draft untouched')
  assert.ok(voice.recovery, 'transcript saved to Recovery Bar')
  assert.equal(voice.recovery.text, 'Cloud WAV transcript.')
  assert.match(voice.recovery.reason, /busy/i)

  // Copy button copies recovery transcript to clipboard
  assert.equal(await voice.copyRecovery(), true)
  assert.equal(mic.clipboard.at(-1), 'Cloud WAV transcript.')
  assert.equal(voice.copiedRecovery, true)

  // Once AI finishes and unlocks the draft, Insert commits the recovered transcript cleanly
  chat.element.readOnly = false
  assert.equal(voice.retryInsertRecovery(chat), true)
  assert.equal(voice.recovery, null)
  assert.equal(chat.element.value, 'Locked chat. Cloud WAV transcript.')
})

test('switching chats keeps the transcript recoverable until explicit insertion into the new draft', async () => {
  resetDraft('Original')
  const old = chat
  old.canInsert = () => old === chat
  await voice.start({ kind: 'document' })
  assert.equal(mic.state.activeTracks, 0)
  await voice.start(old)
  await mic.feedAudio()
  resetDraft('New chat')
  await voice.stop()
  assert.equal(old.element.value, 'Original')
  assert.equal(chat.element.value, 'New chat')
  assert.equal(voice.recovery.text, 'Cloud WAV transcript.')
  await voice.start(chat)
  assert.equal(voice.phase, 'idle', 'a new recording cannot discard the saved transcript')
  assert.equal(voice.retryInsertRecovery(chat), true)
  assert.equal(chat.element.value, 'New chat Cloud WAV transcript.')
  assert.equal(h.editor.draft.document.body, 'Start.')
})

test('disabling active voice plugin mid-recording immediately aborts capture and releases tracks', async () => {
  voice.setProvider('stream-stt:voice:live')
  const prevAborts = globalThis.__streamLog.aborted
  const prevStopped = mic.state.tracksStopped
  globalThis.__voiceEvents.length = 0

  await voice.start(chat)
  assert.equal(voice.phase, 'listening')
  assert.equal(mic.state.activeTracks, 1)

  // Disable stream-stt while actively recording!
  await h.use(whisperManifest(), cloudManifest(), streamManifest({ enabled: false }), hookManifest())
  assert.equal(voice.phase, 'idle')
  assert.equal(mic.state.activeTracks, 0, 'all MediaStreamTracks stopped immediately')
  assert.equal(mic.state.tracksStopped, prevStopped + 1)
  assert.equal(globalThis.__streamLog.aborted, prevAborts + 1, 'streamSession.abort() invoked')
  assert.ok(globalThis.__voiceEvents.some(([kind, p]) => kind === 'stop' && p.reason === 'error'))
  assert.equal(h.plugins.voiceProviders.some(p => p.pluginId === 'stream-stt'), false)
})

test('Safe Mode pauses third-party voice providers while keeping bundled whisper-voice active', async () => {
  // Enter Safe Mode: Go pauses non-bundled plugins (enabled: false, safeModePaused: true)
  // while keeping bundled whisper-voice enabled.
  safeModeState = { active: true, reason: 'crash guard' }
  await h.use(
    whisperManifest({ enabled: true, safeModePaused: false }),
    cloudManifest({ enabled: false, safeModePaused: true }),
    streamManifest({ enabled: false, safeModePaused: true }),
  )
  assert.deepEqual(
    h.plugins.voiceProviders.map(p => p.pluginId),
    ['whisper-voice'],
    'only bundled whisper-voice remains active in Safe Mode',
  )

  // Bundled whisper-voice still dictates end-to-end during Safe Mode
  resetDraft('Safe:')
  await voice.start(chat)
  assert.equal(voice.phase, 'listening')
  assert.equal(voice.activeProvider?.pluginId, 'whisper-voice')
  await mic.feedAudio(0.4)
  await voice.stop('user')
  assert.equal(voice.phase, 'idle')
  assert.equal(chat.element.value, 'Safe: Local offline Whisper transcript.')

  // Exiting Safe Mode restores third-party providers
  safeModeState = { active: false, reason: '' }
  await h.use(whisperManifest(), cloudManifest(), streamManifest())
  assert.equal(h.plugins.voiceProviders.length, 3)
})

test('openrouter-voice runs side-by-side with whisper-voice: offline stays default, OpenRouter transcribes Dhivehi Thaana', async () => {
  // Cold-start alphabetical order: unload first so openrouter-voice activates BEFORE whisper-voice.
  await h.use()
  voice.setProvider('')
  await h.use(openrouterVoiceManifest(), whisperManifest())
  assert.deepEqual(
    h.plugins.voiceProviders.map(p => p.key),
    ['openrouter-voice:voice:openrouter', 'whisper-voice:voice:whisper'],
  )
  // With no explicit user provider preference, offline local Whisper stays the default!
  assert.equal(voice.activeProvider?.key, 'whisper-voice:voice:whisper')

  // Switching to OpenRouter Voice exposes its default model and transcribes Dhivehi Thaana via /chat/completions
  voice.setProvider('openrouter-voice:voice:openrouter')
  assert.equal(voice.selectedModel(), 'google/gemini-3.8-flash')
  voice.setLanguage('openrouter-voice:voice:openrouter', 'dv')
  assert.equal(voice.selectedLanguage(), 'dv')

  resetDraft('ދިވެހި:')
  netCalls.length = 0
  await voice.start(chat)
  assert.equal(voice.phase, 'listening')
  await mic.feedAudio(0.4)
  await voice.stop('user')
  assert.equal(voice.phase, 'idle')
  assert.equal(mic.state.activeTracks, 0)
  const completionCall = netCalls.find(c => c.url.endsWith('/api/v1/chat/completions'))
  assert.ok(completionCall, 'OpenRouter Voice posted to /api/v1/chat/completions')
  assert.equal(completionCall.headers.Authorization, 'Bearer sk-or-v1-e2e-voice-test')
  const parsed = JSON.parse(completionCall.bodyText)
  assert.equal(parsed.model, 'google/gemini-3.8-flash')
  assert.equal(parsed.messages[1].content[1].type, 'input_audio')
  assert.match(parsed.messages[1].content[0].text, /Dhivehi/)
  assert.equal(chat.element.value, 'ދިވެހި: ދިވެހި ބަހުން ލިޔެވުނު ޖުމްލައެކެވެ.')
})

// Headless Phase 1 checks for Plugin 3.0 Voice Input: "voice:provider"
// permission gate, api.voice.registerProvider & getState through the real
// runtime, voiceBridge validation/WAV encoding/streaming/batch calls,
// anti-aliased 16 kHz resampler, smart target spacing (Latin + Thaana),
// voice:beforeInsert filtering & cancellation, and plugin disable teardown.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { ALL, manifest, startHarness } from './pluginHarness.mjs'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

let h
let disconnect
let voiceBridge
let audioCapture
let targets
let permissions
let voiceControllerMod
let editorBridgeMod
let editorStoreMod

before(async () => {
  h = await startHarness('voice-bridge')
  h.backend.handlers['pluginservice.SyncProviders'] = () => undefined
  disconnect = h.plugins.start()
  await h.flush()
  voiceBridge = await h.load('/src/lib/plugins/voiceBridge.ts')
  audioCapture = await h.load('/src/lib/voice/audioCapture.ts')
  targets = await h.load('/src/lib/voice/targets.ts')
  permissions = await h.load('/src/lib/plugins/permissions.ts')
  voiceControllerMod = await h.load('/src/lib/voice/voiceController.svelte.ts')
  editorBridgeMod = await h.load('/src/lib/plugins/editorBridge.ts')
  editorStoreMod = await h.load('/src/lib/stores/editor.svelte.ts')
})
after(() => { disconnect?.(); return h?.server.close() })

// ---- Permission & Trust Modal ----

test('registerProvider requires "voice:provider", getState is ungated, and trust modal discloses it', async () => {
  assert.ok(permissions.CANONICAL_PERMISSIONS.includes('voice:provider'))
  assert.equal(permissions.METHOD_PERMISSIONS['voice.registerProvider'], 'voice:provider')
  assert.equal(permissions.METHOD_PERMISSIONS['voice.getState'], undefined)
  assert.match(permissions.VOICE_PROVIDER_TRUST, /Acts as a voice input provider\. Receives microphone audio only while you are actively dictating/)

  const modal = read('../src/lib/components/PluginTrustModal.svelte')
  assert.match(modal, /permissions\.includes\('voice:provider'\) \? \[VOICE_PROVIDER_TRUST\] : \[\]/)

  h.sources.novoice = {
    'index.js': `export function activate(api) {
      globalThis.__voiceState = api.voice.getState()
      try { api.voice.registerProvider({}) } catch (err) { globalThis.__voiceErr = err.message }
    }`,
  }
  await h.use(manifest('novoice', { permissions: ALL }))
  assert.deepEqual(globalThis.__voiceState, { active: false, phase: 'idle', providerKey: null })
  assert.match(globalThis.__voiceErr, /needs the "voice:provider" permission to use api\.voice\.registerProvider/)
  await h.use()
})

// ---- Registration, validation, sanitization & teardown ----

test('voice provider registration validates definitions, sanitizes SVG, caps at 4, and aborts on disable', async () => {
  const aborts = []
  h.plugins.attachVoiceHost({
    getState: () => ({ active: true, phase: 'listening', providerKey: 'mock-stt:voice:cloud' }),
    abortPlugin: (pluginId, reason) => aborts.push([pluginId, reason]),
  })

  h.sources['mock-stt'] = {
    'index.js': `export function activate(api) {
      globalThis.__vapi = api
      api.voice.registerProvider({
        id: 'cloud',
        name: 'Cloud STT',
        description: 'Mock cloud transcriber',
        icon: 'AudioLines',
        iconSvg: '<svg viewBox="0 0 24 24"><script>alert(1)</script><use href="#bad"/><path fill="#f00" stroke="none" style="fill:url(http://x)" d="M0 0h24v24H0z"/></svg>',
        monochrome: true,
        settingsTab: 'cloud-settings',
        local: false,
        defaultModel: 'stt-v1',
        defaultLanguage: 'dv',
        languages: [{ code: 'en', label: 'English' }, { code: 'dv', label: 'Dhivehi' }, { code: 'bad lang!!', label: 'Bad' }],
        status: () => ({ ready: true, message: 'API key saved' }),
        listModels: () => [{ id: 'stt-v1', label: 'STT v1', sizeLabel: 'Cloud' }, { id: 'bad id!' }],
        async transcribe(audio, opts) { return { text: 'hello ' + (opts.language || 'auto') + ' ' + audio.sampleRate } },
      })
    }`,
  }

  await h.use(manifest('mock-stt', { permissions: ['voice:provider'] }))
  assert.equal(h.plugins.voiceProviders.length, 1)
  const entry = h.plugins.voiceProviders[0]
  assert.equal(entry.key, 'mock-stt:voice:cloud')
  assert.equal(entry.name, 'Cloud STT')
  assert.equal(entry.local, false)
  assert.equal(entry.settingsTab, 'cloud-settings')
  assert.equal(entry.defaultModel, 'stt-v1')
  assert.equal(entry.defaultLanguage, 'dv')
  assert.deepEqual(entry.languages, [{ code: 'en', label: 'English' }, { code: 'dv', label: 'Dhivehi' }])
  assert.doesNotMatch(entry.iconSvg, /<script|<use|href=|style=|url\(/)
  assert.match(entry.iconSvg, /fill="currentColor"/)
  assert.match(entry.iconSvg, /stroke="none"/)

  // Plugin Inspector lists registered voice providers.
  const inspected = h.plugins.inspect('mock-stt')
  assert.equal(inspected.voiceProviders.length, 1)
  assert.equal(inspected.voiceProviders[0].id, 'cloud')

  // getState reflects host state.
  const api = globalThis.__vapi
  assert.deepEqual(api.voice.getState(), { active: true, phase: 'listening', providerKey: 'mock-stt:voice:cloud' })

  // Duplicate id, invalid id, invalid defaultLanguage, missing transcribe/startSession, and >4 cap are refused.
  const base = { name: 'P', status: () => ({ ready: true }), transcribe: async () => ({ text: '' }) }
  assert.throws(() => api.voice.registerProvider({ ...base, id: 'cloud' }), /already registered/)
  assert.throws(() => api.voice.registerProvider({ ...base, id: 'BadId' }), /lowercase letter/)
  assert.throws(() => api.voice.registerProvider({ ...base, id: 'bad-lang', defaultLanguage: 'bad lang!!' }), /defaultLanguage/)
  assert.throws(() => api.voice.registerProvider({ ...base, id: 'long-lang', defaultLanguage: 'a'.repeat(33) }), /defaultLanguage/)
  assert.throws(() => api.voice.registerProvider({ id: 'no-fn', name: 'No Fn', status: () => ({ ready: true }) }), /transcribe\(\) and\/or startSession\(\)/)
  const disposers = ['p2', 'p3', 'p4'].map(id => api.voice.registerProvider({ ...base, id }))
  assert.throws(() => api.voice.registerProvider({ ...base, id: 'p5' }), /at most 4 voice providers/)
  for (const d of disposers) d()
  assert.equal(h.plugins.voiceProviders.length, 1)

  // Disabling the plugin aborts any active dictation session and removes its providers.
  aborts.length = 0
  await h.use(manifest('mock-stt', { permissions: ['voice:provider'], enabled: false }))
  assert.equal(h.plugins.voiceProviders.length, 0)
  assert.ok(aborts.some(([pluginId]) => pluginId === 'mock-stt'), 'disabling aborts active voice session')
})

// ---- WAV Encoding ----

test('encodeWav16kMono writes valid 44-byte RIFF/WAVE 16 kHz mono 16-bit PCM and clamps samples', () => {
  const pcm = new Float32Array([0, 0.5, -0.5, 1.5, -2.0, Number.NaN])
  const wav = voiceBridge.encodeWav16kMono(pcm, 16000)
  assert.equal(wav.byteLength, 44 + pcm.length * 2)
  const view = new DataView(wav.buffer, wav.byteOffset, wav.byteLength)
  const ascii = (start, len) => String.fromCharCode(...wav.slice(start, start + len))
  assert.equal(ascii(0, 4), 'RIFF')
  assert.equal(view.getUint32(4, true), 36 + pcm.length * 2)
  assert.equal(ascii(8, 4), 'WAVE')
  assert.equal(ascii(12, 4), 'fmt ')
  assert.equal(view.getUint32(16, true), 16)
  assert.equal(view.getUint16(20, true), 1) // PCM
  assert.equal(view.getUint16(22, true), 1) // Mono
  assert.equal(view.getUint32(24, true), 16000) // SampleRate
  assert.equal(view.getUint32(28, true), 32000) // ByteRate
  assert.equal(view.getUint16(32, true), 2) // BlockAlign
  assert.equal(view.getUint16(34, true), 16) // BitsPerSample
  assert.equal(ascii(36, 4), 'data')
  assert.equal(view.getUint32(40, true), pcm.length * 2)

  // Sample values: 0, ~16384, ~-16384, clamped +32767, clamped -32768, NaN -> 0
  assert.equal(view.getInt16(44, true), 0)
  assert.ok(Math.abs(view.getInt16(46, true) - 16384) <= 1)
  assert.ok(Math.abs(view.getInt16(48, true) + 16384) <= 1)
  assert.equal(view.getInt16(50, true), 32767)
  assert.equal(view.getInt16(52, true), -32768)
  assert.equal(view.getInt16(54, true), 0)

  // Lazy caching on createVoiceAudioInput
  const input = voiceBridge.createVoiceAudioInput(pcm, 250)
  assert.equal(input.sampleRate, 16000)
  assert.equal(input.durationMs, 250)
  const wav1 = input.toWav()
  const wav2 = input.toWav()
  assert.equal(wav1, wav2, 'toWav() caches encoded buffer')
})

// ---- Anti-Aliased Resampler & Metering ----

test('resampleTo16kMono and StreamingResampler downsample 48 kHz & 44.1 kHz cleanly with anti-aliasing', () => {
  // 1) DC preservation at 48 kHz -> 16 kHz
  const dc48 = new Float32Array(4800).fill(0.42)
  const dc16 = audioCapture.resampleTo16kMono(dc48, 48000)
  assert.equal(dc16.length, 1600)
  for (let i = 10; i < dc16.length - 10; i++) {
    assert.ok(Math.abs(dc16[i] - 0.42) < 1e-4, 'DC value preserved at sample ' + i)
  }

  // 2) Pass-band 440 Hz sine preserved at 48 kHz -> 16 kHz
  const sine48 = new Float32Array(4800)
  for (let i = 0; i < sine48.length; i++) sine48[i] = Math.sin((2 * Math.PI * 440 * i) / 48000)
  const sine16 = audioCapture.resampleTo16kMono(sine48, 48000)
  const rms440 = audioCapture.computeRms(sine16.subarray(40, sine16.length - 40))
  assert.ok(rms440 > 0.65 && rms440 < 0.74, '440 Hz sine RMS preserved: ' + rms440)

  // 3) Stop-band 14 kHz tone (above 8 kHz Nyquist) attenuated strongly by anti-aliasing filter
  const high48 = new Float32Array(4800)
  for (let i = 0; i < high48.length; i++) high48[i] = Math.sin((2 * Math.PI * 14000 * i) / 48000)
  const high16 = audioCapture.resampleTo16kMono(high48, 48000)
  const rmsHigh = audioCapture.computeRms(high16.subarray(40, high16.length - 40))
  assert.ok(rmsHigh < 0.12, '14 kHz alias energy attenuated: ' + rmsHigh)

  // 4) StreamingResampler produces continuous output across chunk boundaries (44.1 kHz -> 16 kHz)
  const resampler = new audioCapture.StreamingResampler(44100, 16000)
  const chunks = []
  for (let c = 0; c < 10; c++) {
    const frame = new Float32Array(441).fill(0.25)
    chunks.push(resampler.push(frame))
  }
  chunks.push(resampler.flush())
  const merged = audioCapture.concatFloat32(chunks)
  assert.ok(Math.abs(merged.length - 1600) <= 20, 'streaming output length ~1600, got ' + merged.length)

  // 5) RMS meter levels are bounded in [0.16, 1]
  const quiet = audioCapture.rmsToMeterLevels(0)
  const loud = audioCapture.rmsToMeterLevels(0.5)
  assert.equal(quiet.length, 4)
  assert.ok(quiet.every(v => v >= 0.15 && v <= 0.2))
  assert.ok(loud.every(v => v > 0.5 && v <= 1))
})

// ---- Target Smart Spacing (English & Dhivehi/Thaana) ----

test('smartSpaceText adds natural spacing for English, punctuation, and Dhivehi/Thaana', () => {
  assert.equal(targets.smartSpaceText('', 'Hello world', ''), 'Hello world')
  assert.equal(targets.smartSpaceText('a', 'world', ''), ' world')
  assert.equal(targets.smartSpaceText(' ', 'world', ''), 'world')
  assert.equal(targets.smartSpaceText('(', 'hello', ')'), 'hello')
  assert.equal(targets.smartSpaceText('a', ', hello', 'b'), ', hello ')
  assert.equal(targets.smartSpaceText('a', 'hello', '.'), ' hello')
  assert.equal(targets.smartSpaceText('a', 'hello', 'b'), ' hello ')
  // Dhivehi/Thaana text & Arabic/Thaana comma (،) and question mark (؟)
  assert.equal(targets.smartSpaceText('ހ', 'ދިވެހި', ''), ' ދިވެހި')
  assert.equal(targets.smartSpaceText('ހ', '، ދިވެހި', '؟'), '، ދިވެހި')
  assert.equal(targets.smartSpaceText('ހ', '   ', 'ބ'), '')
})

// ---- Provider bridge calls (batch, streaming, timeout, abort) ----

test('batch transcribeWithProvider and streaming startVoiceStreamSession coordinate callbacks and aborts', async () => {
  const batchDef = voiceBridge.registeredVoiceProvider('demo', {
    id: 'batch',
    name: 'Batch',
    status: () => ({ ready: true }),
    async transcribe(audio, options, ctx) {
      ctx.progress?.('Decoding', 0.5)
      ctx.emitInterim?.('partial')
      return { text: 'final:' + (options.model || 'none') + ':' + audio.pcm.length, language: 'en' }
    },
  })
  const progress = []
  const interims = []
  const ac = new AbortController()
  const res = await voiceBridge.transcribeWithProvider(
    batchDef,
    voiceBridge.createVoiceAudioInput(new Float32Array(320)),
    { model: 'tiny', language: 'en' },
    {
      signal: ac.signal,
      progress: (m, f) => progress.push([m, f]),
      emitInterim: t => interims.push(t),
    },
  )
  assert.equal(res.text, 'final:tiny:320')
  assert.equal(res.language, 'en')
  assert.deepEqual(progress, [['Decoding', 0.5]])
  assert.deepEqual(interims, ['partial'])

  // Streaming session
  const pushed = []
  let aborted = false
  const streamDef = voiceBridge.registeredVoiceProvider('demo', {
    id: 'stream',
    name: 'Stream',
    status: () => ({ ready: true }),
    async startSession(_opts, ctx) {
      return {
        pushAudio(chunk) {
          pushed.push(chunk.length)
          ctx.emitInterim('heard ' + pushed.length)
        },
        async finish() {
          ctx.emitFinal('done')
          return { text: 'final stream' }
        },
        abort() { aborted = true },
      }
    },
  })
  const streamInterims = []
  const streamFinals = []
  const sac = new AbortController()
  const session = await voiceBridge.startVoiceStreamSession(
    streamDef,
    { language: 'auto' },
    {
      signal: sac.signal,
      emitInterim: t => streamInterims.push(t),
      emitFinal: t => streamFinals.push(t),
    },
  )
  await session.pushAudio(new Float32Array(1600))
  const fin = await session.finish()
  assert.deepEqual(pushed, [1600])
  assert.deepEqual(streamInterims, ['heard 1'])
  assert.deepEqual(streamFinals, ['done'])
  assert.equal(fin.text, 'final stream')

  // Abort path calls session.abort()
  const session2 = await voiceBridge.startVoiceStreamSession(
    streamDef,
    {},
    { signal: new AbortController().signal, emitInterim() {}, emitFinal() {} },
  )
  session2.abort()
  assert.equal(aborted, true)

  // Timeout guard on status()
  const slowDef = voiceBridge.registeredVoiceProvider('demo', {
    id: 'slow',
    name: 'Slow',
    status: () => new Promise(() => {}),
    transcribe: async () => ({ text: '' }),
  })
  await assert.rejects(() => voiceBridge.queryVoiceStatus(slowDef, undefined, 25), /did not answer in time/)
})

// ---- voice:beforeInsert hook filter & cancellation ----

test('applyVoiceBeforeInsert supports payload transform, string transform, and cancellation', async () => {
  const initial = {
    text: 'salam',
    language: 'dv',
    providerKey: 'p:voice:v',
    pluginId: 'p',
    providerId: 'v',
    target: 'document',
  }

  // Pass-through when no filter registered
  const plain = await voiceBridge.applyVoiceBeforeInsert(h.hooks, initial)
  assert.equal(plain.text, 'salam')

  // Object transform
  const off1 = h.hooks.addFilter('voice:beforeInsert', payload => ({ ...payload, text: payload.text + '!' }), 10, 'p1')
  const transformed = await voiceBridge.applyVoiceBeforeInsert(h.hooks, initial)
  assert.equal(transformed.text, 'salam!')
  off1()

  // String transform
  const off2 = h.hooks.addFilter('voice:beforeInsert', () => 'ސަލާމް', 10, 'p2')
  const strResult = await voiceBridge.applyVoiceBeforeInsert(h.hooks, initial)
  assert.equal(strResult.text, 'ސަލާމް')
  off2()

  // Cancellation variants: false, null, { cancel: true }
  for (const cancelFn of [() => false, () => null, p => ({ ...p, cancel: true })]) {
    const off = h.hooks.addFilter('voice:beforeInsert', cancelFn, 10, 'guard')
    assert.equal(await voiceBridge.applyVoiceBeforeInsert(h.hooks, initial), null)
    off()
  }
})

// ---- Host UI invariants (docs/UI.md) ----

test('host voice UI respects zero-dot rule, dir="auto", single-row chat footer, and provider gating', () => {
  const voiceBar = read('../src/lib/voice/VoiceBar.svelte')
  const voicePicker = read('../src/lib/voice/VoicePicker.svelte')
  const status = read('../src/lib/components/Status.svelte')
  const bottomChat = read('../src/lib/ai/BottomChat.svelte')
  const inlineSlip = read('../src/lib/editor/InlineSlip.svelte')

  // Zero coloured dots (no red/green status circle classes)
  for (const src of [voiceBar, voicePicker, status]) {
    assert.doesNotMatch(src, /recording-dot|status-dot|green-dot|red-dot/i)
  }
  // dir="auto" for interim & recovery transcripts
  assert.match(voiceBar, /class="vb-interim" dir="auto"/)
  assert.match(voiceBar, /class="vb-recovery-text" dir="auto"/)
  // WebKit safe non-grid scroll wrapper in VoicePicker
  assert.match(voicePicker, /\.vp-scroll\s*\{[^}]*display:\s*flex/)
  // All host controls gated on plugins.voiceProviders.length
  assert.match(status, /plugins\.voiceProviders\.length > 0/)
  assert.match(bottomChat, /plugins\.voiceProviders\.length > 0/)
  assert.match(inlineSlip, /plugins\.voiceProviders\.length > 0/)
  // Single-row flex-wrap: nowrap preserved in BottomChat footer
  assert.match(bottomChat, /\.composer-actions\s*\{[^}]*flex-wrap:\s*nowrap/)
  // Chat mic Stop button stays enabled while chat dictation is active
  assert.match(bottomChat, /disabled=\{!chatVoiceActive && \(conversation\.pending \|\| !!runId \|\| voice\.active\)\}/)
  // Recovery Bar Insert button preserves focus on destination field
  assert.match(voiceBar, /onpointerdown=\{e => e\.preventDefault\(\)\}\s+onclick=\{\(\) => voice\.retryInsertRecovery\(\)\}/)
  // VoiceBar and Status read sessionProvider so switching providers mid-session keeps active provider display
  assert.match(voiceBar, /voice\.sessionProvider/)
  assert.match(status, /voice\.sessionProvider/)
  // Command Palette Stop Dictation cancels when preparing/transcribing and stops when listening
  const appSvelte = read('../src/App.svelte')
  assert.match(appSvelte, /onvoicestop=\{[^}]*voice\.phase === 'listening' \? void voice\.stop\('user'\) : voice\.cancel\('cancel'\)/)
})

// ---- StreamingResampler phase continuity, fast path & constructor validation ----

test('StreamingResampler preserves phase continuity across push()+flush() at 44.1 kHz & 48 kHz, fast-paths 16 kHz, and validates rates', () => {
  // Invalid sample rates throw RangeError
  for (const [inRate, outRate] of [[0, 16000], [-48000, 16000], [Number.NaN, 16000], [Number.POSITIVE_INFINITY, 16000], [48000, 0], [48000, -16000]]) {
    assert.throws(() => new audioCapture.StreamingResampler(inRate, outRate), RangeError)
  }

  // 16 kHz -> 16 kHz fast path
  const fast = new audioCapture.StreamingResampler(16000, 16000)
  const src16 = new Float32Array([0.1, -0.2, 0.3, -0.4])
  const out16 = fast.push(src16)
  assert.deepEqual([...out16], [...src16])
  assert.notEqual(out16, src16)
  assert.equal(fast.flush().length, 0)

  // Phase continuity across push() + flush() compared against batch resampleTo16kMono
  for (const [sampleRate, totalSamples, chunkSize] of [[44100, 4410, 317], [48000, 4800, 389]]) {
    const sine = new Float32Array(totalSamples)
    for (let i = 0; i < totalSamples; i++) sine[i] = Math.sin((2 * Math.PI * 440 * i) / sampleRate)

    const batch = audioCapture.resampleTo16kMono(sine, sampleRate, 16000)
    const streaming = new audioCapture.StreamingResampler(sampleRate, 16000)
    const parts = []
    for (let offset = 0; offset < totalSamples; offset += chunkSize) {
      parts.push(streaming.push(sine.subarray(offset, Math.min(totalSamples, offset + chunkSize))))
    }
    const tail = streaming.flush()
    assert.ok(tail.length > 0, 'flush() should emit buffered tail samples at ' + sampleRate)
    parts.push(tail)
    const merged = audioCapture.concatFloat32(parts)

    assert.equal(merged.length, batch.length, 'exact length match at ' + sampleRate)
    let maxDiff = 0
    for (let i = 0; i < batch.length; i++) {
      maxDiff = Math.max(maxDiff, Math.abs(merged[i] - batch[i]))
    }
    assert.ok(maxDiff < 1e-5, `streaming vs batch maxDiff at ${sampleRate} Hz = ${maxDiff}`)
    // Second flush is empty
    assert.equal(streaming.flush().length, 0)
  }
})

// ---- startAudioCapture: abort, timeout, ScriptProcessor fallback, worklet options, one-shot VAD ----

function installMockAudioEnv({
  getUserMedia,
  sampleRate = 16000,
  initialState = 'running',
  resumeImpl = () => Promise.resolve(),
  addModuleImpl = () => Promise.resolve(),
  withWorklet = true,
} = {}) {
  const prevNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const prevAudioContext = globalThis.AudioContext
  const prevWorkletNode = globalThis.AudioWorkletNode
  const prevCreateObjectURL = URL.createObjectURL
  const prevRevokeObjectURL = URL.revokeObjectURL

  const state = {
    tracksStopped: 0,
    contextClosed: 0,
    revokedUrls: [],
    workletOptions: null,
    workletPort: null,
    scriptNode: null,
    gumCalls: 0,
  }

  const makeStream = () => ({
    getTracks: () => [{ stop: () => { state.tracksStopped++ } }],
  })

  Object.defineProperty(globalThis, 'navigator', {
    configurable: true,
    value: {
      mediaDevices: {
        getUserMedia: getUserMedia
          ? (...args) => { state.gumCalls++; return getUserMedia(...args, makeStream) }
          : async () => { state.gumCalls++; return makeStream() },
      },
    },
  })

  globalThis.AudioContext = class MockAudioContext {
    constructor() {
      this.sampleRate = sampleRate
      this.state = initialState
      this.destination = { connect() {}, disconnect() {} }
      this.audioWorklet = withWorklet ? { addModule: addModuleImpl } : undefined
    }
    resume() {
      return resumeImpl.call(this)
    }
    createMediaStreamSource() {
      return { connect() {}, disconnect() {} }
    }
    createGain() {
      return { gain: { value: 1 }, connect() {}, disconnect() {} }
    }
    createScriptProcessor() {
      const node = { onaudioprocess: null, connect() {}, disconnect() {} }
      state.scriptNode = node
      return node
    }
    async close() {
      this.state = 'closed'
      state.contextClosed++
    }
  }

  if (withWorklet) {
    globalThis.AudioWorkletNode = class MockAudioWorkletNode {
      constructor(_ctx, _name, options) {
        state.workletOptions = options
        this.port = { onmessage: null }
        state.workletPort = this.port
      }
      connect() {}
      disconnect() {}
    }
  } else {
    delete globalThis.AudioWorkletNode
  }

  URL.createObjectURL = () => 'blob:mock-worklet'
  URL.revokeObjectURL = url => { state.revokedUrls.push(url) }

  return {
    state,
    restore() {
      if (prevNavigator) Object.defineProperty(globalThis, 'navigator', prevNavigator)
      else delete globalThis.navigator
      if (prevAudioContext !== undefined) globalThis.AudioContext = prevAudioContext
      else delete globalThis.AudioContext
      if (prevWorkletNode !== undefined) globalThis.AudioWorkletNode = prevWorkletNode
      else delete globalThis.AudioWorkletNode
      URL.createObjectURL = prevCreateObjectURL
      URL.revokeObjectURL = prevRevokeObjectURL
    },
  }
}

test('startAudioCapture handles abort during getUserMedia, resume/addModule timeouts, ScriptProcessor fallback, worklet config, and one-shot silence VAD', async () => {
  // 1) Pre-aborted signal rejects without calling getUserMedia
  {
    const env = installMockAudioEnv()
    try {
      const ac = new AbortController()
      ac.abort()
      await assert.rejects(() => audioCapture.startAudioCapture({ signal: ac.signal }), /AbortError|cancelled/i)
      assert.equal(env.state.gumCalls, 0)
    } finally {
      env.restore()
    }
  }

  // 2) Abort while getUserMedia is pending stops tracks synchronously once getUserMedia resolves
  {
    let resolveGum
    const env = installMockAudioEnv({
      getUserMedia: (_constraints, makeStream) => new Promise(resolve => { resolveGum = () => resolve(makeStream()) }),
    })
    try {
      const ac = new AbortController()
      const promise = audioCapture.startAudioCapture({ signal: ac.signal })
      ac.abort()
      await assert.rejects(() => promise, /AbortError|cancelled/i)
      assert.equal(env.state.tracksStopped, 0)
      resolveGum()
      await new Promise(r => setTimeout(r, 10))
      assert.equal(env.state.tracksStopped, 1, 'late-resolving getUserMedia tracks stopped immediately')
    } finally {
      env.restore()
    }
  }

  // 3) AudioContext.resume() timeout cleans up tracks and closes context
  {
    const env = installMockAudioEnv({
      initialState: 'suspended',
      resumeImpl: () => new Promise(() => {}),
    })
    try {
      await assert.rejects(() => audioCapture.startAudioCapture({ setupTimeoutMs: 50 }), /timed out/i)
      assert.equal(env.state.tracksStopped, 1)
      assert.equal(env.state.contextClosed, 1)
    } finally {
      env.restore()
    }
  }

  // 4) audioWorklet.addModule() timeout revokes blobUrl, stops tracks, closes context
  {
    const env = installMockAudioEnv({
      addModuleImpl: () => new Promise(() => {}),
    })
    try {
      await assert.rejects(() => audioCapture.startAudioCapture({ setupTimeoutMs: 50 }), /timed out/i)
      assert.deepEqual(env.state.revokedUrls, ['blob:mock-worklet'])
      assert.equal(env.state.tracksStopped, 1)
      assert.equal(env.state.contextClosed, 1)
    } finally {
      env.restore()
    }
  }

  // 5) ScriptProcessorNode fallback when addModule fails + synchronous track stop on stop()
  {
    const env = installMockAudioEnv({
      addModuleImpl: () => Promise.reject(new Error('AudioWorklet unsupported')),
    })
    try {
      const chunks = []
      const session = await audioCapture.startAudioCapture({
        chunkDurationMs: 100,
        onChunk: chunk => chunks.push(chunk),
      })
      assert.ok(env.state.scriptNode && typeof env.state.scriptNode.onaudioprocess === 'function')
      assert.deepEqual(env.state.revokedUrls, ['blob:mock-worklet'])
      const frame = new Float32Array(1600).fill(0.25)
      env.state.scriptNode.onaudioprocess({ inputBuffer: { getChannelData: () => frame } })
      const res = session.stop()
      assert.equal(env.state.tracksStopped, 1, 'stop() releases tracks synchronously')
      assert.equal(res.pcm.length, 1600)
      assert.equal(chunks.length, 1)
      assert.equal(session.active, false)
    } finally {
      env.restore()
    }
  }

  // 6) AudioWorkletNode explicit mono downmix config & one-shot silence VAD guard
  {
    const env = installMockAudioEnv()
    try {
      const autoStops = []
      const session = await audioCapture.startAudioCapture({
        silenceTimeoutMs: 25,
        silenceThreshold: 0.05,
        onAutoStop: reason => autoStops.push(reason),
      })
      assert.equal(env.state.workletOptions.channelCount, 1)
      assert.equal(env.state.workletOptions.channelCountMode, 'explicit')
      assert.equal(env.state.workletOptions.channelInterpretation, 'speakers')

      const speech = new Float32Array(160).fill(0.3)
      const silence = new Float32Array(160).fill(0.0)
      env.state.workletPort.onmessage({ data: speech })
      env.state.workletPort.onmessage({ data: silence })
      await new Promise(r => setTimeout(r, 35))
      // Multiple consecutive silent frames must only trigger onAutoStop('silence') once
      env.state.workletPort.onmessage({ data: silence })
      env.state.workletPort.onmessage({ data: silence })
      env.state.workletPort.onmessage({ data: silence })
      assert.deepEqual(autoStops, ['silence'])
      session.abort()
      assert.equal(env.state.tracksStopped, 1)
    } finally {
      env.restore()
    }
  }
})

// ---- Streaming session.abort() while finish() is in flight ----

test('startVoiceStreamSession still invokes session.abort() while finish() is in flight or on finish() timeout', async () => {
  // 1) Explicit abort() while finish() is pending
  let abortCalls = 0
  let resolveFinish
  const def = voiceBridge.registeredVoiceProvider('demo', {
    id: 'inflight',
    name: 'Inflight',
    status: () => ({ ready: true }),
    async startSession() {
      return {
        pushAudio() {},
        finish: () => new Promise(resolve => { resolveFinish = resolve }),
        abort() { abortCalls++ },
      }
    },
  })
  const ac = new AbortController()
  const session = await voiceBridge.startVoiceStreamSession(
    def,
    {},
    { signal: ac.signal, emitInterim() {}, emitFinal() {} },
  )
  const finishPromise = session.finish()
  await Promise.resolve()
  session.abort()
  assert.equal(abortCalls, 1, 'abort() during in-flight finish() calls underlying session.abort()')
  resolveFinish({ text: 'late result' })
  const res = await finishPromise
  assert.equal(res.text, '', 'aborted finish() discards late transcript')

  // 2) Timeout during finish() also invokes underlying session.abort()
  let timeoutAborts = 0
  const slowFinishDef = voiceBridge.registeredVoiceProvider('demo', {
    id: 'slowfin',
    name: 'SlowFin',
    status: () => ({ ready: true }),
    async startSession() {
      return {
        pushAudio() {},
        finish: () => new Promise(() => {}),
        abort() { timeoutAborts++ },
      }
    },
  })
  const session2 = await voiceBridge.startVoiceStreamSession(
    slowFinishDef,
    {},
    { signal: new AbortController().signal, emitInterim() {}, emitFinal() {} },
    1000,
    30,
  )
  await assert.rejects(() => session2.finish(), /did not answer in time/)
  assert.equal(timeoutAborts, 1, 'finish() timeout calls underlying session.abort()')
})

// ---- Smart spacing curly quotes & Thaana, contenteditable consecutive insertions, target guards ----

test('smartSpaceText handles curly closing quotes (”, ’) and Thaana punctuation', () => {
  assert.equal(targets.smartSpaceText('“', 'hello', '”'), 'hello')
  assert.equal(targets.smartSpaceText('a', '”', 'b'), '” ')
  assert.equal(targets.smartSpaceText('a', '’s', 'b'), '’s ')
  assert.equal(targets.smartSpaceText('‘', 'word', '’'), 'word')
  assert.equal(targets.smartSpaceText('ދ', 'ދިވެހި', '”'), ' ދިވެހި')
  assert.equal(targets.smartSpaceText('ދ', '؛ ދިވެހި', '،'), '؛ ދިވެހި')
})

test('insertIntoVoiceTarget preserves smart spacing across consecutive contenteditable insertions', () => {
  const prevDoc = globalThis.document
  const prevWin = globalThis.window
  const prevNode = globalThis.Node

  try {
    globalThis.Node = { TEXT_NODE: 3, ELEMENT_NODE: 1 }
    const children = []
    const el = {
      nodeType: 1,
      isConnected: true,
      isContentEditable: true,
      childNodes: children,
      get textContent() { return children.map(c => c.textContent).join('') },
      contains(node) { return node === el || children.includes(node) },
      appendChild(node) { children.push(node) },
      dispatchEvent() { return true },
    }
    const makeRange = (container, offset) => ({
      startContainer: container,
      startOffset: offset,
      get commonAncestorContainer() { return this.startContainer },
      deleteContents() {},
      insertNode(node) {
        if (this.startContainer === el) {
          children.splice(this.startOffset, 0, node)
        }
      },
      setStartAfter(node) {
        this.startContainer = el
        this.startOffset = children.indexOf(node) + 1
      },
      collapse() {},
      cloneRange() { return makeRange(this.startContainer, this.startOffset) },
    })

    globalThis.document = {
      createTextNode: text => ({ nodeType: 3, textContent: text }),
    }
    globalThis.window = {
      getSelection: () => null,
    }

    const target = { kind: 'contenteditable', element: el, range: makeRange(el, 0) }
    assert.equal(targets.insertIntoVoiceTarget(target, 'Hello').inserted, true)
    assert.equal(targets.insertIntoVoiceTarget(target, 'world').inserted, true)
    assert.equal(targets.insertIntoVoiceTarget(target, '!').inserted, true)
    assert.equal(el.textContent, 'Hello world!')
  } finally {
    if (prevDoc !== undefined) globalThis.document = prevDoc
    else delete globalThis.document
    if (prevWin !== undefined) globalThis.window = prevWin
    else delete globalThis.window
    if (prevNode !== undefined) globalThis.Node = prevNode
    else delete globalThis.Node
  }
})

test('insertIntoVoiceTarget enforces IME, detached/disabled/busy, and document lock guards, and captureVoiceTarget narrows .writing-input & visibility', () => {
  // IME guard
  const imeRes = targets.insertIntoVoiceTarget({ kind: 'none' }, 'hello', { isComposing: true })
  assert.equal(imeRes.inserted, false)
  assert.match(imeRes.reason, /IME/i)

  // Detached, disabled, readOnly, and busy input guards
  const makeInput = (overrides = {}) => ({
    isConnected: true,
    disabled: false,
    readOnly: false,
    value: 'abc',
    selectionStart: 3,
    selectionEnd: 3,
    setSelectionRange(s, e) { this.selectionStart = s; this.selectionEnd = e },
    dispatchEvent() { return true },
    ...overrides,
  })

  assert.equal(targets.insertIntoVoiceTarget({ kind: 'input', element: makeInput({ isConnected: false }) }, 'hi').inserted, false)
  assert.equal(targets.insertIntoVoiceTarget({ kind: 'input', element: makeInput({ disabled: true }) }, 'hi').inserted, false)
  assert.equal(targets.insertIntoVoiceTarget({ kind: 'input', element: makeInput({ readOnly: true }) }, 'hi').inserted, false)
  assert.equal(targets.insertIntoVoiceTarget({ kind: 'input', element: makeInput(), canInsert: () => false }, 'hi').inserted, false)

  // Successful input insertion updates value and caret
  const goodInput = makeInput()
  const okRes = targets.insertIntoVoiceTarget({ kind: 'input', element: goodInput, selectionStart: 3, selectionEnd: 3 }, 'def')
  assert.equal(okRes.inserted, true)
  assert.equal(goodInput.value, 'abc def')

  // Document lock guards & captureVoiceTarget visibility checks
  const prevDraft = editorStoreMod.editor.draft
  const prevLocked = editorStoreMod.editor.locked
  const prevPaused = editorStoreMod.editor.inlinePaused
  const prevPages = editorStoreMod.editor.pagesView
  const prevDoc = globalThis.document
  const prevInputCtor = globalThis.HTMLInputElement
  let detachBridge = null
  try {
    editorStoreMod.editor.draft = { document: { id: 'doc-1', kind: 'document', body: 'Hello' } }
    editorStoreMod.editor.locked = true
    assert.equal(targets.insertIntoVoiceTarget({ kind: 'document', documentId: 'doc-1' }, 'world').inserted, false)
    editorStoreMod.editor.locked = false
    editorStoreMod.editor.inlinePaused = true
    assert.equal(targets.insertIntoVoiceTarget({ kind: 'document', documentId: 'doc-1' }, 'world').inserted, false)
    editorStoreMod.editor.inlinePaused = false
    assert.equal(targets.insertIntoVoiceTarget({ kind: 'document', documentId: 'other-doc' }, 'world').inserted, false)

    // Without an attached editorBridge, fallback capture must NOT default to document
    globalThis.document = { activeElement: null, querySelector: () => null }
    assert.equal(targets.captureVoiceTarget().kind, 'none')

    // With attached bridge, visible document defaults to document; pagesView or covered canvas returns 'none'
    detachBridge = editorBridgeMod.editorBridge.attach({
      documentId: 'doc-1',
      getSelection: () => ({ start: 5, end: 5, text: '' }),
      replaceRange: () => true,
    })
    assert.equal(targets.captureVoiceTarget().kind, 'document')
    editorStoreMod.editor.pagesView = true
    assert.equal(targets.captureVoiceTarget().kind, 'none')
    editorStoreMod.editor.pagesView = false
    targets.setDocumentCanvasCovered(true)
    assert.equal(targets.captureVoiceTarget().kind, 'none')
    targets.setDocumentCanvasCovered(false)

    // TableEditor input inside .sheet (outside .writing-input) is captured as 'input', not 'document'
    class FakeInput {
      constructor(selectorMatch) {
        this.type = 'text'
        this.disabled = false
        this.readOnly = false
        this.value = ''
        this.selectionStart = 0
        this.selectionEnd = 0
        this._match = selectorMatch
      }
      closest(sel) { return this._match(sel) ? this : null }
    }
    globalThis.HTMLInputElement = FakeInput
    globalThis.document = { activeElement: new FakeInput(sel => sel.includes('.sheet') && !sel.includes('.writing-input')), querySelector: () => null }
    assert.equal(targets.captureVoiceTarget().kind, 'input')
    globalThis.document = { activeElement: new FakeInput(sel => sel.includes('.writing-input')), querySelector: () => null }
    assert.equal(targets.captureVoiceTarget().kind, 'document')
  } finally {
    detachBridge?.()
    targets.setDocumentCanvasCovered(false)
    editorStoreMod.editor.draft = prevDraft
    editorStoreMod.editor.locked = prevLocked
    editorStoreMod.editor.inlinePaused = prevPaused
    editorStoreMod.editor.pagesView = prevPages
    if (prevDoc !== undefined) globalThis.document = prevDoc
    else delete globalThis.document
    if (prevInputCtor !== undefined) globalThis.HTMLInputElement = prevInputCtor
    else delete globalThis.HTMLInputElement
  }
})

// ---- VoiceController: commit ordering, post-cancel suppression, finish dedupe, recovery append, abortProvider isolation, sessionProvider ----

test('dedupeStreamFinishText removes duplicates and cumulative prefixes without false positives', () => {
  assert.equal(voiceControllerMod.dedupeStreamFinishText('Hello world', ['Hello', 'world']), '')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('Hello   world', ['Hello', 'world']), '')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('world', ['Hello', 'world']), '')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('Hello world today', ['Hello', 'world']), 'today')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('Hello, world!', ['Hello']), ', world!')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('category', ['cat']), 'category')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('ސަލާމް ދިވެހި', ['ސަލާމް']), 'ދިވެހި')
  assert.equal(voiceControllerMod.dedupeStreamFinishText('trailing', ['Hello']), 'trailing')
})

test('VoiceController sequences commits, suppresses post-cancel insertion, deduplicates finish(), appends recovery, isolates abortProvider, and tracks sessionProvider', async () => {
  const env = installMockAudioEnv()
  const controller = new voiceControllerMod.VoiceController(true)
  const makeTarget = (overrides = {}) => {
    const el = {
      isConnected: true,
      disabled: false,
      readOnly: false,
      value: '',
      selectionStart: 0,
      selectionEnd: 0,
      setSelectionRange(s, e) { this.selectionStart = s; this.selectionEnd = e },
      dispatchEvent() { return true },
      ...overrides,
    }
    return { kind: 'input', element: el }
  }

  let streamCtx = null
  let finishImpl = async () => ({ text: '' })
  let streamAborts = 0
  let disposeP1 = null
  let disposeP2 = null

  h.sources['dual-voice'] = {
    'index.js': `export function activate(api) {
      globalThis.__dualDisposers = [
        api.voice.registerProvider({
          id: 'p1',
          name: 'Provider One',
          status: () => ({ ready: true }),
          async startSession(_opts, ctx) {
            return globalThis.__makeStream(ctx)
          },
        }),
        api.voice.registerProvider({
          id: 'p2',
          name: 'Provider Two',
          status: () => ({ ready: true }),
          async transcribe() { return { text: 'p2' } },
        }),
      ]
    }`,
  }
  globalThis.__makeStream = ctx => {
    streamCtx = ctx
    return {
      pushAudio() {},
      finish: () => finishImpl(),
      abort() { streamAborts++ },
    }
  }

  try {
    await h.use(manifest('dual-voice', { permissions: ['voice:provider'] }))
    ;[disposeP1, disposeP2] = globalThis.__dualDisposers
    controller.setProvider('dual-voice:voice:p1')

    // 1) Sequential commit ordering + finish() cumulative dedupe + sessionProvider stability
    let releaseFirstFilter
    const filterOrder = []
    const offOrder = h.hooks.addFilter('voice:beforeInsert', async payload => {
      filterOrder.push('start:' + payload.text)
      if (payload.text === 'first') {
        await new Promise(resolve => { releaseFirstFilter = resolve })
      }
      filterOrder.push('end:' + payload.text)
      return payload
    }, 10, 'order-test')

    const t1 = makeTarget()
    finishImpl = async () => ({ text: 'first second third' })
    await controller.start(t1)
    assert.equal(controller.phase, 'listening')
    assert.equal(controller.sessionProvider?.key, 'dual-voice:voice:p1')

    // Switching preferred provider mid-session must NOT change sessionProvider
    controller.setProvider('dual-voice:voice:p2')
    assert.equal(controller.activeProvider?.key, 'dual-voice:voice:p2')
    assert.equal(controller.sessionProvider?.key, 'dual-voice:voice:p1')

    // Emit two finals while first filter is delayed
    streamCtx.emitFinal('first')
    streamCtx.emitFinal('second')
    await new Promise(r => setTimeout(r, 15))
    // Second filter must not even have started while first is queued
    assert.deepEqual(filterOrder, ['start:first'])

    const stopPromise = controller.stop('user')
    await new Promise(r => setTimeout(r, 15))
    // Still waiting for commitQueue before returning to idle
    assert.equal(controller.phase, 'transcribing')
    releaseFirstFilter()
    await stopPromise
    offOrder()

    assert.equal(controller.phase, 'idle')
    assert.equal(t1.element.value, 'first second third', 'ordered commits + stripped cumulative finish prefix')
    // When idle, sessionProvider falls back to newly picked activeProvider
    assert.equal(controller.sessionProvider?.key, 'dual-voice:voice:p2')

    // 2) Multi-utterance recovery append when target is locked/unavailable
    controller.setProvider('dual-voice:voice:p1')
    const lockedTarget = makeTarget({ readOnly: true })
    finishImpl = async () => ({ text: 'first part second part, third part' })
    await controller.start(lockedTarget)
    streamCtx.emitFinal('first part')
    streamCtx.emitFinal('second part')
    await controller.stop('user')
    assert.equal(controller.recovery?.text, 'first part second part, third part')
    controller.dismissRecovery()

    // 3) Post-cancel suppression during async voice:beforeInsert filter
    let releaseCancelFilter
    const transcripts = []
    const offTranscript = h.hooks.addAction('voice:transcript', payload => transcripts.push(payload), 10, 't-test')
    const offSlow = h.hooks.addFilter('voice:beforeInsert', async payload => {
      await new Promise(resolve => { releaseCancelFilter = resolve })
      return payload
    }, 10, 'cancel-test')

    const tCancel = makeTarget()
    await controller.start(tCancel)
    streamCtx.emitFinal('should never insert')
    await new Promise(r => setTimeout(r, 10))
    controller.cancel('cancel')
    releaseCancelFilter()
    await new Promise(r => setTimeout(r, 15))
    offSlow()
    offTranscript()
    assert.equal(tCancel.element.value, '', 'cancelled session must not insert after filter resolves')
    assert.equal(controller.recovery, null)
    assert.equal(transcripts.length, 0)

    // 4) Cancelling while streamSession.finish() is in flight invokes underlying session.abort()
    streamAborts = 0
    finishImpl = () => new Promise(() => {})
    await controller.start(makeTarget())
    const stuckStop = controller.stop('user')
    await new Promise(r => setTimeout(r, 10))
    assert.equal(controller.phase, 'transcribing')
    controller.cancel('cancel')
    await stuckStop
    assert.equal(streamAborts, 1, 'cleanupSession(true) aborts in-flight streamSession.finish()')

    // 5) Unregistering sibling provider p2 does NOT abort active session on p1; unregistering p1 DOES abort it
    finishImpl = async () => ({ text: '' })
    await controller.start(makeTarget())
    assert.equal(controller.phase, 'listening')
    disposeP2()
    assert.equal(controller.phase, 'listening', 'unregistering sibling provider must not abort p1')
    disposeP1()
    assert.equal(controller.phase, 'idle', 'unregistering active provider p1 aborts its session')
    assert.match(controller.error, /unregistered/i)
  } finally {
    delete globalThis.__makeStream
    delete globalThis.__dualDisposers
    await h.use()
    env.restore()
  }
})

test('VoiceController triggers prepare({ model }) for uninstalled models, snapshots activeModel at start(), and leaves unset VoicePicker overrides undefined', async () => {
  const env = installMockAudioEnv()
  const controller = new voiceControllerMod.VoiceController(true)
  const makeTarget = () => ({
    kind: 'input',
    element: {
      isConnected: true,
      disabled: false,
      readOnly: false,
      value: '',
      selectionStart: 0,
      selectionEnd: 0,
      setSelectionRange(s, e) { this.selectionStart = s; this.selectionEnd = e },
      dispatchEvent() { return true },
    },
  })

  const state = {
    installed: new Set(['tiny']),
    settingsModel: 'tiny',
    settingsLanguage: 'ar',
    prepareCalls: [],
    transcribeCalls: [],
  }
  globalThis.__modelTestState = state

  h.sources['model-voice'] = {
    'index.js': `export function activate(api) {
      api.voice.registerProvider({
        id: 'local',
        name: 'Local Test',
        local: true,
        defaultModel: 'tiny',
        defaultLanguage: 'ar',
        languages: [{ code: 'auto', label: 'Auto' }, { code: 'en', label: 'English' }, { code: 'ar', label: 'Arabic' }],
        status() {
          const s = globalThis.__modelTestState
          return { ready: s.installed.size > 0, message: 'Ready' }
        },
        listModels() {
          const s = globalThis.__modelTestState
          return [
            { id: 'tiny', label: 'Tiny', installed: s.installed.has('tiny') },
            { id: 'base', label: 'Base', installed: s.installed.has('base') },
          ]
        },
        async prepare(ctx) {
          const s = globalThis.__modelTestState
          s.prepareCalls.push(ctx.model)
          const target = ctx.model || s.settingsModel
          s.installed.add(target)
          return true
        },
        async transcribe(_audio, opts) {
          const s = globalThis.__modelTestState
          s.transcribeCalls.push({ model: opts.model, language: opts.language })
          return {
            text: (opts.model || s.settingsModel) + ':' + (opts.language || s.settingsLanguage),
            language: opts.language || s.settingsLanguage,
          }
        },
      })
    }`,
  }

  try {
    await h.use(manifest('model-voice', { permissions: ['voice:provider'] }))
    const key = 'model-voice:voice:local'
    controller.setProvider(key)
    controller.setModel(key, '')
    controller.setLanguage(key, '')

    // 1) No explicit VoicePicker overrides -> selectedLanguage reflects provider.defaultLanguage ('ar'),
    // while explicitLanguage() stays undefined so plugin settings win on transcribe().
    const provider = h.plugins.voiceProviders.find(p => p.key === key)
    assert.equal(controller.selectedLanguage(provider), 'ar')
    assert.equal(controller.explicitLanguage(provider), undefined)

    const t1 = makeTarget()
    await controller.start(t1)
    assert.equal(controller.phase, 'listening')
    assert.equal(state.prepareCalls.length, 0, 'installed default model does not trigger prepare()')
    env.state.workletPort.onmessage({ data: new Float32Array(4000).fill(0.2) })
    await new Promise(r => setTimeout(r, 180))
    await controller.stop('user')
    assert.deepEqual(state.transcribeCalls[0], { model: undefined, language: undefined })
    assert.equal(t1.element.value, 'tiny:ar')

    // 2) Switching VoicePicker to uninstalled 'base' triggers prepare({ model: 'base' }) even though status().ready is true!
    controller.setModel(key, 'base')
    controller.setLanguage(key, 'en')
    assert.equal(controller.selectedLanguage(provider), 'en')
    assert.equal(controller.explicitLanguage(provider), 'en')
    const t2 = makeTarget()
    await controller.start(t2)
    assert.equal(controller.phase, 'listening')
    assert.deepEqual(state.prepareCalls, ['base'], 'uninstalled selected model triggers prepare({ model }) before mic opens')

    // 3) Changing VoicePicker model mid-recording must NOT change the snapshotted activeModel passed to transcribe()!
    controller.setModel(key, 'tiny')
    env.state.workletPort.onmessage({ data: new Float32Array(4000).fill(0.2) })
    await new Promise(r => setTimeout(r, 180))
    await controller.stop('user')
    assert.deepEqual(state.transcribeCalls[1], { model: 'base', language: 'en' })
    assert.equal(t2.element.value, 'base:en')

    // Clearing explicit VoicePicker language reverts selectedLanguage() to provider.defaultLanguage without setting explicitLanguage()
    controller.setLanguage(key, '')
    assert.equal(controller.selectedLanguage(provider), 'ar')
    assert.equal(controller.explicitLanguage(provider), undefined)
  } finally {
    delete globalThis.__modelTestState
    await h.use()
    env.restore()
  }
})

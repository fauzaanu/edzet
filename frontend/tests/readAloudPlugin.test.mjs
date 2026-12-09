// The bundled Read Aloud plugin (internal/plugins/bundled/read-aloud).
// First its pure modules, loaded straight from the plugin folder: Markdown to
// sentences with document offsets, Thaana detection, Kokoro's vocabulary and
// tensors, the download and SHA-256 cache, the engine client and the player.
// Then the whole plugin through the real plugin runtime, with the worker and
// the audio device stood in for. Nothing is downloaded, no sound plays and no
// window opens. Run with: npm test
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import { after, before, describe, test } from 'node:test'
import { container, documentRecord, manifest, startHarness } from './pluginHarness.mjs'

const folder = new URL('../../internal/plugins/bundled/read-aloud/', import.meta.url)
const load = name => import(new URL(name, folder).href)
const text = await load('text.js')
const kokoro = await load('kokoro.js')
const { createStore, formatBytes } = await load('assets.js')
const { createPlayer } = await load('player.js')
const { startEngine } = await load('engine.js')
const declared = JSON.parse(readFileSync(new URL('edzet-plugin.json', folder), 'utf8'))

const turn = () => new Promise(resolve => setImmediate(resolve))
const settle = async (turns = 12) => { for (let i = 0; i < turns; i++) await turn() }
/** Lets in-process work finish: a bounded number of event-loop turns until the condition holds. */
const until = async (condition, what = 'the condition') => {
  for (let i = 0; i < 4000; i++) {
    if (await condition()) return
    await turn()
  }
  assert.fail(what + ' never happened')
}

// ---- Stand-ins for the audio device and the worker ----

class FakeAudioContext {
  static instances = []
  constructor() {
    this.state = 'running'
    this.destination = { name: 'speakers' }
    this.sources = []
    this.calls = []
    FakeAudioContext.instances.push(this)
  }
  async suspend() { this.calls.push('suspend'); this.state = 'suspended' }
  async resume() { this.calls.push('resume'); this.state = 'running' }
  async close() { this.calls.push('close'); this.state = 'closed' }
  createBuffer(channels, length, sampleRate) {
    const data = new Float32Array(length)
    return { numberOfChannels: channels, length, sampleRate, getChannelData: () => data }
  }
  createBufferSource() {
    const node = { buffer: null, onended: null, started: false, stopped: false, connected: null,
      connect(target) { node.connected = target }, disconnect() { node.connected = null },
      start() { node.started = true }, stop() { node.stopped = true },
      /** The sentence finished playing. */
      finish() { node.onended?.() } }
    this.sources.push(node)
    return node
  }
  get playing() { return this.sources.filter(node => node.started && !node.stopped) }
}

class FakeWorker {
  static instances = []
  /** When set, synth jobs wait for answer() instead of answering themselves. */
  static hold = false
  constructor(url, options) {
    Object.assign(this, { url, options, messages: [], synths: [], voices: [], cancels: [], terminated: false, init: null })
    FakeWorker.instances.push(this)
  }
  postMessage(message, transfer = []) {
    this.messages.push({ message, transfer })
    if (message.type === 'init') {
      this.init = message
      setImmediate(() => this.onmessage?.({ data: { type: 'ready' } }))
    } else if (message.type === 'voice') this.voices.push(message.id)
    else if (message.type === 'cancel') this.cancels.push(...message.ids)
    else if (message.type === 'synth') {
      this.synths.push(message)
      if (!FakeWorker.hold) setImmediate(() => this.answer(message.id))
    }
  }
  answer(id, samples = 2400) {
    if (!this.terminated) this.onmessage?.({ data: { type: 'audio', id, samples: new Float32Array(samples).fill(0.25).buffer } })
  }
  terminate() { this.terminated = true }
}

// ---- Markdown to sentences ----

describe('Markdown to sentences', () => {
  const markdown = [
    '---', 'title: Hidden', '---',
    '# Field *Notes* #', '',
    'This is **bold** and _soft_ with `inline_code` and a [link text](https://example.com/a "t"). Dr. Ali met J. K. Rowling at 3.5 pm, e.g. today!',
    'A second line continues? Yes.', '',
    '```js', 'const hidden = 1', '```', '',
    '- [ ] First item', '- Second [[Page#part|alias]] item ![alt text](a.png) see https://example.com/a.b.', '',
    '> [!NOTE]', '> Quoted text here.', '',
    '| Name | Value |', '|---|---|', '| one | two |', '',
    '<!-- hidden', 'still hidden --> Shown &amp; told.',
  ].join('\n')

  test('syntax is stripped and every sentence keeps its place in the source', () => {
    const { sentences, skipped, thaana } = text.prepare(markdown)
    assert.deepEqual(sentences.map(sentence => sentence.text), [
      'Field Notes',
      'This is bold and soft with inline code and a link text.',
      'Dr. Ali met J. K. Rowling at 3.5 pm, e.g. today!',
      'A second line continues?',
      'Yes.',
      'First item',
      'Second alias item alt text see.',
      'Quoted text here.',
      'Name', 'Value', 'one', 'two',
      'Shown & told.',
    ])
    assert.equal(skipped, 0)
    assert.equal(thaana, false)
    const source = sentence => markdown.slice(sentence.start, sentence.end)
    assert.equal(source(sentences[0]), 'Field *Notes')
    assert.equal(source(sentences[1]), 'This is **bold** and _soft_ with `inline_code` and a [link text](https://example.com/a "t").')
    assert.equal(source(sentences[2]), 'Dr. Ali met J. K. Rowling at 3.5 pm, e.g. today!')
    assert.equal(source(sentences[5]), 'First item')
    assert.equal(source(sentences[6]), 'Second [[Page#part|alias]] item ![alt text](a.png) see https://example.com/a.b.')
    assert.equal(source(sentences[7]), 'Quoted text here.')
    assert.equal(source(sentences.at(-1)), 'Shown &amp; told.')
    // In reading order, never overlapping, never inside the front matter or the code block.
    for (const [index, sentence] of sentences.entries()) {
      assert.ok(sentence.start < sentence.end && sentence.start >= markdown.indexOf('# Field'), sentence.text)
      if (index) assert.ok(sentence.start >= sentences[index - 1].end, sentence.text)
      assert.doesNotMatch(source(sentence), /const hidden|title: Hidden/)
    }
    assert.equal(text.plainText(markdown).text.includes('hidden'), false)
  })

  test('a selection reads only what is inside it', () => {
    const from = markdown.indexOf('bold')
    const to = markdown.indexOf(' with `inline')
    assert.deepEqual(text.prepare(markdown, { from, to }).sentences, [{ text: 'bold and soft', start: from, end: to - 1 }])
    assert.deepEqual(text.prepare(markdown, { from: 5, to: 5 }).sentences, [])
  })

  test('long sentences are cut for the model, at a clause where there is one', () => {
    const long = 'word '.repeat(50).trim() + ', ' + 'more '.repeat(60).trim() + '.'
    const parts = text.prepare(long).sentences
    assert.ok(parts.length >= 2)
    for (const part of parts) assert.ok(part.text.length <= text.MAX_SENTENCE, String(part.text.length))
    assert.ok(parts[0].text.endsWith('word,'))
    assert.equal(parts.map(part => long.slice(part.start, part.end)).join(' '), long)
  })

  test('Dhivehi (Thaana) and other scripts are told apart from English', () => {
    const dhivehi = text.prepare('# ދިވެހި\n\nމިއީ ދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުމެކެވެ. ދެވަނަ ޖުމްލަ.')
    assert.deepEqual(dhivehi.sentences, [])
    assert.equal(dhivehi.thaana, true)
    assert.equal(dhivehi.skipped, 3)

    const mixed = text.prepare('ދިވެހި ބަސް. The report ރިޕޯޓު is ready. 2024 😀')
    assert.deepEqual(mixed.sentences.map(sentence => sentence.text), ['The report is ready.', '2024'])
    assert.equal(mixed.thaana, true)
    assert.equal(mixed.skipped, 1)

    assert.equal(text.hasThaana('Edzet'), false)
    assert.equal(text.isReadable('ދިވެހި'), false)
    assert.equal(text.isReadable('Café 5'), true)
    assert.deepEqual(text.prepare('').sentences, [])
    assert.deepEqual(text.prepare('*** --- ```\n```').sentences, [])
  })

  test('sentences keep their places across an edit', () => {
    const before = 'One here. Two here. Three here.'
    const { sentences } = text.prepare(before)
    const afterText = 'One here. Two over there. Three here.'
    const moved = text.shiftSentences(sentences, before, afterText)
    assert.equal(afterText.slice(moved[0].start, moved[0].end), 'One here.')
    assert.deepEqual([moved[1].start, moved[1].end], [-1, -1], 'the edited sentence loses its mark')
    assert.equal(afterText.slice(moved[2].start, moved[2].end), 'Three here.')
    const typedBefore = text.shiftSentences(sentences, before, 'Zero! ' + before)
    assert.deepEqual(typedBefore.map(sentence => ('Zero! ' + before).slice(sentence.start, sentence.end)), ['One here.', 'Two here.', 'Three here.'])
    assert.equal(text.shiftSentences(sentences, before, before), sentences)
  })
})

// ---- Kokoro ----

describe('Kokoro v1.0', () => {
  test('the downloads are pinned to exact upstream files', () => {
    assert.deepEqual(kokoro.RUNTIME_FILES.map(file => file.id), ['ort', 'wasm', 'phonemizer', 'model'])
    for (const file of [...kokoro.RUNTIME_FILES, ...kokoro.VOICES]) {
      assert.match(file.url, /^https:\/\/(huggingface\.co\/onnx-community\/Kokoro-82M-v1\.0-ONNX\/resolve\/[0-9a-f]{40}\/|cdn\.jsdelivr\.net\/npm\/(onnxruntime-web|phonemizer)@\d+\.\d+\.\d+\/dist\/)/, file.id)
      assert.match(file.sha256, /^[0-9a-f]{64}$/, file.id)
      assert.match(file.path, /^(runtime|models|voices)\/[\w.-]+$/, file.id)
      assert.ok(Number.isInteger(file.size) && file.size > 0, file.id)
    }
    assert.match(kokoro.RUNTIME_FILES.find(file => file.id === 'model').url, /onnx\/model_quantized\.onnx$/)
    assert.equal(new Set([...kokoro.RUNTIME_FILES, ...kokoro.VOICES].map(file => file.sha256)).size, 13)
    assert.deepEqual(kokoro.VOICES.map(voice => voice.id),
      ['af_bella', 'af_heart', 'af_sarah', 'am_adam', 'am_michael', 'bf_emma', 'bf_isabella', 'bm_george', 'bm_fable'])
    for (const voice of kokoro.VOICES) assert.equal(voice.size, 510 * 256 * 4, voice.id)
    assert.equal(kokoro.DEFAULT_VOICE, 'af_bella')
    assert.equal(kokoro.voiceById('nobody').id, 'af_bella')
    assert.equal(kokoro.voiceLanguage('bf_emma'), 'b')
    assert.equal(kokoro.voiceLanguage('am_adam'), 'a')
    assert.deepEqual(kokoro.SPEEDS, [0.75, 1, 1.25, 1.5])
    assert.deepEqual([0.1, 0.75, 1.2, 9, 'x'].map(kokoro.clampSpeed), [0.75, 0.75, 1.2, 1.5, 1])
  })

  test('phonemes become ids over the 114-symbol vocabulary, padded with 0', () => {
    assert.equal(Object.keys(kokoro.VOCAB).length, 114)
    assert.equal(new Set(Object.values(kokoro.VOCAB)).size, 114)
    assert.ok(Object.values(kokoro.VOCAB).every(id => Number.isInteger(id) && id > 0 && id < 178))
    assert.deepEqual([kokoro.VOCAB[' '], kokoro.VOCAB['ə'], kokoro.VOCAB['ˈ'], kokoro.VOCAB['ɹ'], kokoro.VOCAB['.']], [16, 83, 156, 123, 4])
    // "həlˈoʊ." with a symbol the model does not know in the middle.
    assert.deepEqual(kokoro.tokenize('həl§ˈoʊ.'), [0, 50, 83, 54, 156, 57, 135, 4, 0])
    assert.deepEqual(kokoro.tokenize(''), [0, 0])
    const long = kokoro.tokenize('a'.repeat(900))
    assert.equal(long.length, 512)
    assert.deepEqual([long[0], long[1], long[510], long[511]], [0, 43, 43, 0])
  })

  test('the style vector is the row of the voice table for the phoneme count', () => {
    const table = new Float32Array(510 * 256)
    for (let row = 0; row < 510; row++) table.fill(row, row * 256, (row + 1) * 256)
    for (const [count, row] of [[0, 0], [7, 7], [509, 509], [510, 509], [9000, 509], [-3, 0]]) {
      const style = kokoro.styleVector(table, count)
      assert.equal(style.length, 256)
      assert.ok(style.every(value => value === row), 'count ' + count)
    }
    assert.throws(() => kokoro.styleVector(new Float32Array(256), 1), /not a Kokoro voice/)
  })

  test('text is normalised and punctuation survives phonemization', async () => {
    assert.equal(kokoro.normalizeText('Dr. Smith paid $5.50 in 1999 at 3:05.'), 'Doctor Smith paid 5 dollars and 50 cents in 19 99 at 3 oh 5.')
    assert.equal(kokoro.normalizeText('“Quoted”  (aside)'), '"Quoted" «aside»')
    const calls = []
    const espeak = async (words, language) => { calls.push([words, language]); return ['r' + words.length] }
    assert.equal(await kokoro.phonemize(espeak, 'Hello, world!', 'a'), 'ɹ5, ɹ5!')
    assert.deepEqual(calls, [['Hello', 'en-us'], ['world', 'en-us']])
    calls.length = 0
    await kokoro.phonemize(espeak, 'Colour', 'b')
    assert.deepEqual(calls, [['Colour', 'en']])
  })

  test('the model is called with input_ids, style and speed, and answers with a waveform', async () => {
    class Tensor { constructor(type, data, dims) { Object.assign(this, { type, data, dims }) } }
    const runs = []
    const session = { run: async feeds => { runs.push(feeds); return { waveform: { data: new Float32Array([0.1, -0.2, 0.3]), dims: [1, 3] } } } }
    const table = new Float32Array(510 * 256)
    for (let row = 0; row < 510; row++) table.fill(row, row * 256, (row + 1) * 256)
    const synthesize = kokoro.createSynthesizer({ ort: { Tensor }, session, espeak: async () => ['həlˈoʊ'] })

    const result = await synthesize({ text: 'Hello.', language: 'a', style: table, speed: 1.25 })
    assert.equal(result.phonemes, 'həlˈoʊ.')
    assert.deepEqual([...result.samples], [...new Float32Array([0.1, -0.2, 0.3])])
    assert.deepEqual(Object.keys(runs[0]), ['input_ids', 'style', 'speed'])
    const { input_ids: ids, style, speed } = runs[0]
    assert.equal(ids.type, 'int64')
    assert.ok(ids.data instanceof BigInt64Array)
    assert.deepEqual([...ids.data], [0n, 50n, 83n, 54n, 156n, 57n, 135n, 4n, 0n])
    assert.deepEqual(ids.dims, [1, 9])
    assert.equal(style.type, 'float32')
    assert.deepEqual(style.dims, [1, 256])
    assert.ok(style.data.every(value => value === 7), 'seven phonemes pick row 7')
    assert.equal(speed.type, 'float32')
    assert.deepEqual([[...speed.data], speed.dims], [[1.25], [1]])
    assert.equal(kokoro.SAMPLE_RATE, 24000)

    // Nothing to say: the model is not called.
    const silent = kokoro.createSynthesizer({ ort: { Tensor }, session, espeak: async () => ['§'] })
    assert.equal((await silent({ text: 'x', style: table })).samples.length, 0)
    assert.equal(runs.length, 1)
  })
})

// ---- The files in api.data ----

describe('the download and SHA-256 cache', () => {
  const sha = bytes => createHash('sha256').update(bytes).digest('hex')
  const content = { 'runtime/ort.mjs': Buffer.from('export const env = {}'), 'runtime/ort.wasm': Buffer.alloc(4096, 7),
    'models/kokoro.onnx': Buffer.alloc(9000, 3), 'voices/af_bella.bin': Buffer.alloc(2048, 1), 'voices/bf_emma.bin': Buffer.alloc(2048, 2) }
  const file = (id, path) => ({ id, label: id, path, url: 'https://files.example/' + path, size: content[path].length, sha256: sha(content[path]) })
  const runtime = [file('ort', 'runtime/ort.mjs'), file('wasm', 'runtime/ort.wasm'), file('model', 'models/kokoro.onnx')]
  const voices = [file('af_bella', 'voices/af_bella.bin'), file('bf_emma', 'voices/bf_emma.bin')]

  /** Stands in for Go: files in the plugin's folder, and a download that keeps nothing with a wrong checksum. */
  const fakeApi = () => {
    const files = new Map()
    const downloads = []
    const api = { files, downloads, offline: false,
      data: {
        stat: async path => files.has(path) ? { path, isDir: false, size: files.get(path).length, modifiedAt: '' } : null,
        readBytes: async path => { if (!files.has(path)) throw new Error('the file does not exist'); return new Uint8Array(files.get(path)) },
        delete: async (path, options) => {
          for (const name of [...files.keys()]) if (name === path || options?.recursive && name.startsWith(path + '/')) files.delete(name)
        },
      },
      net: { downloadToData: async options => {
        if (api.offline) throw new Error('no network')
        if (options.signal?.aborted) throw new DOMException('aborted', 'AbortError')
        downloads.push(options)
        const bytes = api.served?.[options.path] ?? content[options.path]
        options.onProgress?.({ received: 0, total: bytes.length })
        options.onProgress?.({ received: bytes.length, total: bytes.length })
        if (sha(bytes) !== options.expectedSha256) throw new Error('the checksum does not match')
        files.set(options.path, bytes)
        return { path: options.path, scope: 'global', size: bytes.length, sha256: sha(bytes), status: 200, url: options.url }
      } } }
    return api
  }

  test('missing files download once, with checksums, and are then read offline', async () => {
    const api = fakeApi()
    const store = createStore(api, { runtime, voices })
    assert.deepEqual(await store.status(), { ready: false, voices: [], bytes: 0, files: 0, downloadBytes: 21 + 4096 + 9000 + 2048 })
    const missing = await store.missing('af_bella')
    assert.deepEqual(missing.map(item => item.id), ['ort', 'wasm', 'model', 'af_bella'])

    const steps = []
    await store.download(missing, { progress: step => steps.push(step) })
    assert.deepEqual(api.downloads.map(item => [item.url, item.path, item.scope, item.expectedSha256]),
      missing.map(item => [item.url, item.path, 'global', item.sha256]))
    assert.equal(steps[0].fraction, 0)
    assert.deepEqual(steps.at(-1), { label: '', fraction: 1 })
    for (const [index, step] of steps.entries()) if (index) assert.ok(step.fraction >= steps[index - 1].fraction, 'progress never goes back')
    assert.ok(steps.some(step => step.label === 'model' && step.fraction > 0 && step.fraction < 1))

    assert.deepEqual(await store.missing('af_bella'), [])
    assert.deepEqual((await store.missing('bf_emma')).map(item => item.id), ['bf_emma'])
    const status = await store.status()
    assert.deepEqual([status.ready, status.voices, status.files, status.bytes], [true, ['af_bella'], 4, 21 + 4096 + 9000 + 2048])

    // Offline now: everything comes from disk, checked against its SHA-256.
    api.offline = true
    const bytes = await store.read(runtime[2])
    assert.ok(bytes instanceof ArrayBuffer)
    assert.equal(sha(Buffer.from(bytes)), runtime[2].sha256)
    assert.equal(api.downloads.length, 4)
  })

  test('a damaged file is never used: it is removed and reported', async () => {
    const api = fakeApi()
    const store = createStore(api, { runtime, voices })
    await store.download(await store.missing('af_bella'))
    const damaged = Buffer.from(content['runtime/ort.wasm'])
    damaged[10] ^= 0xff
    api.files.set('runtime/ort.wasm', damaged)
    await assert.rejects(store.read(runtime[1]), /wasm is damaged and was removed/)
    assert.equal(api.files.has('runtime/ort.wasm'), false)

    api.files.set('models/kokoro.onnx', Buffer.alloc(9000, 9))
    assert.deepEqual(await store.verify(), { checked: 3, removed: ['model'] })
    assert.deepEqual([...api.files.keys()].sort(), ['runtime/ort.mjs', 'voices/af_bella.bin'])
    assert.deepEqual(await store.verify(), { checked: 2, removed: [] })

    // A download whose bytes do not match the pin leaves nothing.
    api.served = { 'runtime/ort.wasm': damaged }
    await assert.rejects(store.download([runtime[1]]), /checksum/)
    assert.equal(api.files.has('runtime/ort.wasm'), false)
  })

  test('a cancelled download stops, and delete removes everything', async () => {
    const api = fakeApi()
    const store = createStore(api, { runtime, voices })
    const controller = new AbortController()
    controller.abort()
    await assert.rejects(store.download(runtime, { signal: controller.signal }), { name: 'AbortError' })
    assert.equal(api.downloads.length, 0)
    await store.download([...runtime, ...voices])
    assert.equal(api.files.size, 5)
    await store.remove()
    assert.equal(api.files.size, 0)
    assert.equal((await store.status()).ready, false)
    assert.equal(formatBytes(92361116), '88.1 MB')
    assert.equal(formatBytes(522240), '510 KB')
  })
})

// ---- The engine client ----

describe('the engine', () => {
  const files = () => ({ ort: new ArrayBuffer(4), wasm: new ArrayBuffer(8), phonemizer: new ArrayBuffer(2), model: new ArrayBuffer(16) })

  test('Kokoro runs in a module worker that is handed the runtime files', async () => {
    FakeWorker.instances.length = 0
    FakeWorker.hold = true
    let reads = 0
    const engine = await startEngine(async () => { reads++; return files() }, { workerUrl: '/edzet-plugins/read-aloud/worker.js', WorkerClass: FakeWorker })
    const worker = FakeWorker.instances[0]
    assert.equal(engine.kind, 'worker')
    assert.equal(reads, 1)
    assert.deepEqual([worker.url, worker.options.type], ['/edzet-plugins/read-aloud/worker.js', 'module'])
    assert.deepEqual(Object.keys(worker.init.files), ['ort', 'wasm', 'phonemizer', 'model'])
    assert.equal(worker.messages[0].transfer.length, 4, 'the files move to the worker, they are not copied')

    const table = new ArrayBuffer(32)
    engine.setVoice('af_bella', table)
    assert.deepEqual(worker.messages[1], { message: { type: 'voice', id: 'af_bella', table }, transfer: [table] })

    const first = engine.synth({ text: 'One.', voice: 'af_bella', speed: 1 })
    const controller = new AbortController()
    const second = engine.synth({ text: 'Two.', voice: 'af_bella', speed: 1.5 }, { signal: controller.signal })
    assert.deepEqual(worker.synths.map(job => [job.text, job.voice, job.speed]), [['One.', 'af_bella', 1], ['Two.', 'af_bella', 1.5]])
    controller.abort()
    await assert.rejects(second, error => error.cancelled === true)
    assert.deepEqual(worker.cancels, [worker.synths[1].id])
    worker.answer(worker.synths[0].id, 480)
    const samples = await first
    assert.ok(samples instanceof Float32Array)
    assert.equal(samples.length, 480)

    const pending = engine.synth({ text: 'Three.', voice: 'af_bella', speed: 1 })
    engine.dispose()
    await assert.rejects(pending, error => error.cancelled === true)
    assert.equal(worker.terminated, true)
    await assert.rejects(engine.synth({ text: 'Four.', voice: 'af_bella', speed: 1 }), /has stopped/)
    FakeWorker.hold = false
  })

  test('a worker that cannot start gives way to the engine in the page', async () => {
    class BrokenWorker extends FakeWorker {
      postMessage() { setImmediate(() => this.onerror?.({ message: 'worker script blocked', preventDefault() {} })) }
    }
    const reasons = []
    let reads = 0
    // Node cannot import a blob: module, so the page engine stops at its first import here.
    await assert.rejects(startEngine(async () => { reads++; return files() },
      { workerUrl: '/w.js', WorkerClass: BrokenWorker, onFallback: reason => reasons.push(reason) }))
    assert.deepEqual(reasons, ['worker script blocked'])
    assert.equal(reads, 2, 'the files are read again: the first set went to the worker')
  })
})

// ---- The player ----

describe('the player', () => {
  const sentences = ['One.', 'Two.', 'Three.', 'Four.'].map((words, index) => ({ text: words, start: index * 10, end: index * 10 + 5 }))
  const setup = () => {
    const log = { states: [], errors: [], jobs: [] }
    let context
    const player = createPlayer({
      createContext: () => (context = new FakeAudioContext()),
      synth: (sentence, signal) => new Promise((resolve, reject) => {
        const job = { text: sentence.text, signal, resolve: (samples = 240) => resolve(new Float32Array(samples).fill(0.5)), reject }
        signal.addEventListener('abort', () => reject(Object.assign(new Error('Cancelled.'), { cancelled: true })))
        log.jobs.push(job)
      }),
      onState: state => log.states.push(state),
      onError: error => log.errors.push(error.message),
    })
    return { player, log, context: () => context, job: words => log.jobs.findLast(item => item.text === words) }
  }

  test('sentences play in order with the next one synthesized ahead', async () => {
    const { player, log, context, job } = setup()
    player.load(sentences)
    assert.deepEqual(log.jobs.map(item => item.text), ['One.', 'Two.'], 'the sentence to play and one ahead, no more')
    assert.deepEqual(player.state(), { status: 'playing', buffering: true, index: 0, total: 4 })

    job('One.').resolve(240)
    await settle()
    const first = context().sources[0]
    assert.equal(first.started, true)
    assert.equal(first.connected, context().destination)
    assert.deepEqual([first.buffer.sampleRate, first.buffer.numberOfChannels, first.buffer.length], [24000, 1, 240])
    assert.equal(first.buffer.getChannelData(0)[0], 0.5)
    assert.deepEqual(player.state(), { status: 'playing', buffering: false, index: 0, total: 4 })
    assert.equal(player.current().text, 'One.')

    // Two is ready before One ends, so it starts the moment One does.
    job('Two.').resolve()
    await settle()
    assert.equal(context().sources.length, 1)
    first.finish()
    await settle()
    assert.equal(context().sources[1].started, true)
    assert.equal(player.state().index, 1)
    assert.deepEqual(log.jobs.map(item => item.text), ['One.', 'Two.', 'Three.'])

    // Three is not ready when Two ends: the player waits, then plays it.
    context().sources[1].finish()
    await settle()
    assert.deepEqual(player.state(), { status: 'playing', buffering: true, index: 2, total: 4 })
    job('Three.').resolve()
    await settle()
    assert.equal(player.state().buffering, false)
    job('Four.').resolve(0)
    context().sources[2].finish()
    await settle()
    // Four had nothing to say, and it was the last: reading ends.
    assert.deepEqual(player.state(), { status: 'idle', buffering: false, index: -1, total: 0 })
    assert.equal(context().state, 'suspended')
    assert.deepEqual(log.errors, [])
  })

  test('pause, resume, next, previous and stop', async () => {
    const { player, log, context, job } = setup()
    player.load(sentences)
    job('One.').resolve()
    await settle()
    player.pause()
    assert.equal(player.state().status, 'paused')
    assert.equal(context().calls.at(-1), 'suspend')
    player.pause()
    player.resume()
    assert.equal(player.state().status, 'playing')
    assert.equal(context().calls.at(-1), 'resume')
    player.toggle()
    assert.equal(player.state().status, 'paused')
    player.toggle()

    player.next()
    assert.equal(context().sources[0].stopped, true)
    assert.equal(player.state().index, 1)
    job('Two.').resolve()
    await settle()
    assert.equal(context().playing.length, 1)
    player.next()
    player.next()
    assert.equal(player.state().index, 3)
    assert.equal(job('Three.').signal.aborted, false, 'the sentence before stays for Prev')
    player.next()
    assert.equal(player.state().index, 3, 'there is nothing after the last sentence')
    player.previous()
    player.previous()
    player.previous()
    player.previous()
    assert.equal(player.state().index, 0)
    assert.equal(job('Four.').signal.aborted, true, 'audio that is no longer near is dropped')

    // A late answer of a sentence that was skipped is ignored.
    const before = context().sources.length
    job('Three.').resolve()
    await settle()
    assert.equal(context().sources.length, before)

    const waiting = log.jobs.filter(item => !item.signal.aborted)
    player.stop()
    assert.ok(waiting.every(item => item.signal.aborted))
    assert.deepEqual(player.state(), { status: 'idle', buffering: false, index: -1, total: 0 })
    assert.equal(player.current(), null)
    player.next()
    player.resume()
    assert.equal(player.state().status, 'idle')
  })

  test('a new voice or speed applies from the next sentence', async () => {
    const { player, log, context, job } = setup()
    player.load(sentences)
    job('One.').resolve()
    await settle()
    const ahead = job('Two.')
    player.invalidate()
    assert.equal(ahead.signal.aborted, true)
    assert.notEqual(job('Two.'), ahead, 'the sentence ahead is made again')
    assert.equal(context().sources[0].stopped, false, 'the sentence in play finishes as it is')
    job('Two.').resolve()
    context().sources[0].finish()
    await settle()
    assert.equal(player.state().index, 1)
    void log
    player.close()
  })

  test('a failure ends reading and is reported, and close releases the audio device', async () => {
    const { player, log, context, job } = setup()
    player.load(sentences)
    job('One.').reject(new Error('The voice is not loaded.'))
    await settle()
    assert.deepEqual(log.errors, ['The voice is not loaded.'])
    assert.equal(player.state().status, 'idle')

    player.load(sentences)
    job('One.').resolve()
    await settle()
    const playing = context().playing[0]
    player.close()
    assert.equal(playing.stopped, true)
    assert.equal(context().state, 'closed')
    assert.equal(log.errors.length, 1, 'stopping is not an error')
  })
})

// ---- The whole plugin, through the plugin runtime ----

describe('Read Aloud in Edzet', () => {
  const ID = 'read-aloud'
  const english = '# Notes\n\nFirst sentence here. Second one follows!\n\n```js\ncode()\n```\n\nThird and last.'
  const pinned = [...kokoro.RUNTIME_FILES, ...kokoro.VOICES]
  let h, bridge, downloads, stall, online, selection, realDigest
  const readAloud = (revision = 1) => manifest(ID, { name: declared.name, version: declared.version, styles: declared.styles,
    source: 'bundled', path: '', permissions: declared.permissions, revision })
  const stored = () => h.backend.data.global[ID] ?? new Map()
  const toasts = () => h.plugins.toasts.map(toast => toast.message)
  const run = id => h.plugins.runCommand(h.plugins.commands.find(command => command.pluginId === ID && command.id === id).key)
  const statusItem = () => h.plugins.statusItems.find(item => item.pluginId === ID)
  const marks = () => h.plugins.decorations.filter(entry => entry.pluginId === ID).flatMap(entry => entry.decorations)
  const marked = () => marks().map(mark => h.editor.draft.document.body.slice(mark.start, mark.end))
  const worker = () => FakeWorker.instances.at(-1)
  const audio = () => FakeAudioContext.instances.at(-1)
  const find = (node, test) => test(node) ? node : node.children.map(child => find(child, test)).find(Boolean)
  const byClass = (root, name) => find(root, node => String(node.className ?? '').split(' ').includes(name))
  const button = (root, label) => find(root, node => node.tagName === 'button' && node.textContent === label)
  const select = (root, label) => find(root, node => node.tagName === 'select' && node.attributes?.['aria-label'] === label)

  before(async () => {
    h = await startHarness('read-aloud')
    bridge = (await h.load('/src/lib/plugins/editorBridge.ts')).editorBridge
    // The plugin draws ordinary DOM: give the harness elements listeners, attributes and form state.
    const Base = container().constructor
    class Element extends Base {
      constructor(tag) { super(tag); Object.assign(this, { listeners: {}, attributes: {}, className: '', hidden: false, disabled: false, value: '', checked: false }) }
      addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener) }
      setAttribute(name, value) { this.attributes[name] = String(value) }
      fire(type) { for (const listener of this.listeners[type] ?? []) listener({ target: this }) }
      click() { if (!this.disabled) this.fire('click') }
      choose(value) { if (typeof value === 'boolean') this.checked = value; else this.value = value; this.fire('change') }
    }
    globalThis.document.createElement = tag => new Element(tag)
    globalThis.Worker = FakeWorker
    globalThis.AudioContext = FakeAudioContext
    FakeWorker.instances.length = 0
    FakeAudioContext.instances.length = 0

    // The plugin's own files, with the imports between them pointed at the plugin's asset route.
    h.sources[ID] = Object.fromEntries(readdirSync(folder).filter(name => /\.(js|css)$/.test(name)).map(name =>
      [name, readFileSync(new URL(name, folder), 'utf8').replace(/from '\.\//g, "from '/edzet-plugins/" + ID + '/')]))

    h.backend.documents.set('en', documentRecord('en', { title: 'Notes', body: english }))
    h.backend.documents.set('dv', documentRecord('dv', { title: 'ނޯޓު', body: '# ނޯޓު\n\nމިއީ ދިވެހި ލިޔުމެކެވެ.' }))
    h.backend.documents.set('other', documentRecord('other', { title: 'Other', body: 'Another document.' }))

    // Stand-in files have the pinned sizes but not the pinned bytes. An untouched one starts with a zero
    // and the number of the file it stands for, and its checksum is taken as that file's pin.
    realDigest = crypto.subtle.digest.bind(crypto.subtle)
    crypto.subtle.digest = async (algorithm, bytes) => {
      const view = new Uint8Array(bytes.buffer ?? bytes, bytes.byteOffset ?? 0, bytes.byteLength)
      const pin = view[0] === 0 && pinned[view[1] - 1]
      return pin && pin.size === view.length ? Uint8Array.from(Buffer.from(pin.sha256, 'hex')).buffer : realDigest(algorithm, bytes)
    }

    // Go's download endpoint: straight into the plugin's own data, with progress.
    downloads = []
    stall = false
    online = true
    h.backend.netFetch = async (url, init) => {
      if (url.endsWith('/net/cancel')) return new Response('{"ok":true}')
      assert.ok(url.endsWith('/edzet-plugin-io/net/download'), url)
      const body = JSON.parse(init.body)
      const lines = events => new Response(events.map(event => JSON.stringify(event) + '\n').join(''))
      if (!online) return lines([{ type: 'error', code: 'network', message: 'no route to host' }])
      downloads.push({ id: h.backend.sessions.get(init.headers['X-Edzet-Plugin-Session']), ...body,
        status: statusItem()?.text, jobs: h.plugins.runningJobs(ID).map(job => job.label) })
      if (stall) return new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))))
      const file = pinned.find(item => item.url === body.url)
      const standIn = Buffer.alloc(file.size)
      standIn[1] = pinned.indexOf(file) + 1
      ;(h.backend.data[body.scope][ID] ??= new Map()).set(body.path, standIn)
      return lines([{ type: 'progress', total: file.size }, { type: 'progress', received: Math.floor(file.size / 2), total: file.size },
        { type: 'done', received: file.size, total: file.size, status: 200, url: body.url, path: body.path, size: file.size, sha256: body.expectedSha256 }])
    }
    selection = null
    bridge.attach({ documentId: 'en', getSelection: () => selection, replaceRange: () => false })
  })
  after(() => {
    if (realDigest) crypto.subtle.digest = realDigest
    delete globalThis.Worker
    delete globalThis.AudioContext
    return h?.server.close()
  })

  test('the manifest asks for what it uses and ships no model', () => {
    assert.equal(declared.id, ID)
    assert.equal(declared.icon, 'Volume2')
    assert.deepEqual(declared.permissions, ['editor:read', 'editor:write', 'ui:css', 'ui:chrome', 'storage', 'network'])
    assert.equal(declared.settingsSchema, undefined, 'its settings page is its own')
    const files = readdirSync(folder, { recursive: true }).map(String)
    assert.deepEqual(files.sort(), ['assets.js', 'edzet-plugin.json', 'engine.js', 'index.js', 'kokoro.js', 'player.js', 'styles.css', 'text.js', 'worker.js'])
    for (const name of files) {
      const source = readFileSync(new URL(name, folder), 'utf8')
      assert.ok(source.length < 40_000, name + ' stays a small text file')
      assert.doesNotMatch(source, /\beval\(|new Function|document\.write|innerHTML|child_process|setInterval/, name)
    }
  })

  test('it adds a status item, commands, a panel and a settings page, and nothing else', async () => {
    await h.use(readAloud())
    assert.deepEqual(h.plugins.status[ID], { state: 'active', error: '' })
    const item = statusItem()
    assert.deepEqual([item.text, item.icon, item.align], ['Read aloud', 'Volume2', 'right'])
    assert.ok(item.text.split(' ').length <= 3)
    assert.deepEqual(h.plugins.commands.filter(command => command.pluginId === ID).map(command => command.name),
      ['Read Document', 'Read Selection', 'Pause / Resume', 'Stop Read Aloud'])
    assert.deepEqual(h.plugins.panels.map(panel => panel.dockId), ['plugin:read-aloud:player'])
    assert.deepEqual(h.plugins.settingsTabs.map(tab => [tab.pluginId, tab.title, tab.icon]), [[ID, 'Read Aloud', 'Volume2']])
    assert.deepEqual(h.plugins.selectionActions.map(action => action.label), ['Read aloud'])
    assert.deepEqual([h.plugins.workspaceTabs.length, h.plugins.aiTools.length, h.plugins.slashCommands.length, h.plugins.mastheadButtons.length], [0, 0, 0, 0])
    assert.ok(h.head.children.some(node => node.dataset.pluginId === ID), 'its stylesheet is loaded')
    assert.equal(downloads.length, 0, 'enabling downloads nothing')
    assert.equal(FakeWorker.instances.length + FakeAudioContext.instances.length, 0)
  })

  test('with nothing open, or nothing English, it says so and downloads nothing', async () => {
    run('read-document')
    await h.flush()
    assert.match(toasts().at(-1), /Open a document/)
    run('pause-resume')
    assert.match(toasts().at(-1), /Nothing is being read/)

    assert.equal(await h.editor.open('dv'), true)
    run('read-document')
    await h.flush()
    assert.match(toasts().at(-1), /Dhivehi \(Thaana\).*reads English only/)
    assert.equal(h.plugins.activeConfirm, null)
    assert.equal(downloads.length, 0)
    assert.deepEqual(marks(), [])

    assert.equal(await h.editor.open('en'), true)
    run('read-selection')
    await h.flush()
    assert.match(toasts().at(-1), /Select some text/)
  })

  test('the first read asks, downloads the pinned files inside a job, and then reads', async () => {
    run('read-document')
    await until(() => h.plugins.activeConfirm, 'the download question')
    assert.equal(h.plugins.activeConfirm.title, 'Download the voice model?')
    assert.match(h.plugins.activeConfirm.message, /one-time download of 104\.\d MB.*works offline.*reads English/)
    assert.equal(downloads.length, 0, 'nothing is fetched before the answer')
    h.plugins.activeConfirm.resolve(false)
    await h.flush()
    assert.equal(downloads.length, 0)
    assert.equal(statusItem().text, 'Read aloud')

    run('read-document')
    await until(() => h.plugins.activeConfirm, 'the download question')
    h.plugins.activeConfirm.resolve(true)
    await until(() => worker()?.synths.length >= 2, 'the first two sentences')
    // Every request was made from inside one tracked job, with the status item showing how far it is.
    assert.deepEqual(downloads.map(item => item.jobs), Array(5).fill(['Download Kokoro']))
    assert.ok(downloads.every(item => /^Downloading \d+%$/.test(item.status)), downloads.map(item => item.status).join())
    assert.equal(downloads[0].status, 'Downloading 0%')
    assert.equal(downloads[4].status, 'Downloading 100%')
    assert.deepEqual(h.plugins.runningJobs(ID), [])

    const wanted = [...kokoro.RUNTIME_FILES, kokoro.voiceById('af_bella')]
    assert.deepEqual(downloads.map(item => [item.id, item.url, item.scope, item.path, item.expectedSha256]),
      wanted.map(file => [ID, file.url, 'global', file.path, file.sha256]))
    assert.deepEqual([...stored().keys()].sort(), wanted.map(file => file.path).sort())
    assert.equal(h.backend.data.vault[ID], undefined, 'nothing goes into the vault')

    // The engine got the runtime files as bytes, then the voice, then one sentence and the one after it.
    assert.equal(FakeWorker.instances.length, 1)
    assert.equal(worker().url, '/edzet-plugins/read-aloud/worker.js')
    assert.deepEqual(Object.entries(worker().init.files).map(([key, bytes]) => [key, bytes.byteLength]),
      kokoro.RUNTIME_FILES.map(file => [file.id, file.size]))
    assert.deepEqual(worker().voices, ['af_bella'])
    assert.equal(worker().messages.find(item => item.message.type === 'voice').message.table.byteLength, 510 * 256 * 4)
    await until(() => audio()?.playing.length === 1, 'the first sentence playing')
    assert.deepEqual(worker().synths.map(job => [job.text, job.voice, job.speed]), [['Notes', 'af_bella', 1], ['First sentence here.', 'af_bella', 1]])
    assert.equal(audio().sources[0].buffer.sampleRate, 24000)

    // The sentence in play is marked on the page, in document offsets.
    assert.deepEqual(marked(), ['Notes'])
    assert.equal(statusItem().text, 'Reading 1/4')
    assert.ok(statusItem().text.split(' ').length <= 3)
  })

  test('the mark follows the sentence and clears on pause', async () => {
    audio().sources[0].finish()
    await until(() => marked()[0] === 'First sentence here.', 'the second sentence')
    assert.deepEqual(worker().synths.map(job => job.text), ['Notes', 'First sentence here.', 'Second one follows!'])
    assert.equal(statusItem().text, 'Reading 2/4')

    run('pause-resume')
    assert.deepEqual(marks(), [], 'pausing clears the mark at once')
    assert.equal(statusItem().text, 'Paused 2/4')
    assert.equal(audio().state, 'suspended')
    run('pause-resume')
    assert.deepEqual(marked(), ['First sentence here.'])
    assert.equal(audio().state, 'running')

    // Typing before the sentence moves its mark with it.
    h.editor.editDocument({ body: 'New. ' + english })
    await h.flush()
    assert.deepEqual(marked(), ['First sentence here.'])
    assert.equal(marks()[0].start, english.indexOf('First') + 5)
    h.editor.editDocument({ body: english })
    await h.flush()
  })

  test('the player panel controls reading, the voice and the speed', async () => {
    const root = container()
    const cleanup = h.plugins.renderPanel(h.plugins.panels[0], root)
    const now = byClass(root, 'read-aloud-now')
    assert.equal(now.textContent, 'First sentence here.')
    assert.equal(now.dir, 'auto')
    assert.deepEqual(['Prev', 'Pause', 'Stop', 'Next'].map(label => !!button(root, label)), [true, true, true, true])
    assert.deepEqual(select(root, 'Voice').children.map(option => option.value), kokoro.VOICES.map(voice => voice.id))
    assert.deepEqual(select(root, 'Speed').children.map(option => option.textContent), ['0.75x', '1x', '1.25x', '1.5x'])
    assert.equal(select(root, 'Voice').value, 'af_bella')
    assert.equal(byClass(root, 'read-aloud-download').hidden, true)
    assert.match(byClass(root, 'read-aloud-note').textContent, /reads English text/)

    button(root, 'Next').click()
    await until(() => marked()[0] === 'Second one follows!', 'the third sentence')
    assert.equal(now.textContent, 'Second one follows!')
    button(root, 'Prev').click()
    await until(() => marked()[0] === 'First sentence here.', 'the second sentence again')
    button(root, 'Pause').click()
    assert.ok(button(root, 'Resume'))
    assert.deepEqual(marks(), [])
    button(root, 'Resume').click()
    assert.deepEqual(marked(), ['First sentence here.'])

    // Another voice: its file downloads without a question, and the sentence ahead is made again with it.
    const before = downloads.length
    select(root, 'Voice').choose('bf_emma')
    await until(() => worker().voices.includes('bf_emma'), 'the new voice')
    assert.deepEqual(downloads.slice(before).map(item => item.path), ['voices/bf_emma.bin'])
    assert.equal(h.plugins.activeConfirm, null)
    assert.equal(h.backend.global[ID].voice, 'bf_emma')
    await until(() => worker().synths.at(-1).voice === 'bf_emma', 'a sentence in the new voice')
    assert.equal(worker().synths.at(-1).text, 'Second one follows!')

    select(root, 'Speed').choose('1.5')
    await until(() => worker().synths.at(-1).speed === 1.5, 'a sentence at the new speed')
    assert.equal(h.backend.global[ID].speed, 1.5)
    assert.equal(audio().playing.length, 1, 'the sentence in play was not cut off')

    button(root, 'Stop').click()
    assert.deepEqual(marks(), [])
    assert.equal(audio().playing.length, 0)
    assert.equal(statusItem().text, 'Read aloud')
    assert.ok(button(root, 'Read'))
    assert.equal(button(root, 'Stop').disabled, true)
    cleanup?.()
  })

  test('a selection is read alone, and leaving the document stops reading', async () => {
    const from = english.indexOf('Second')
    selection = { start: from, end: from + 'Second one follows!'.length, text: 'Second one follows!' }
    const before = downloads.length
    online = false
    run('read-selection')
    await until(() => audio().playing.length === 1, 'the selection playing')
    assert.equal(downloads.length, before, 'everything came from disk: no request was made')
    assert.equal(h.plugins.activeConfirm, null)
    assert.equal(worker().synths.at(-1).text, 'Second one follows!')
    assert.deepEqual(marked(), ['Second one follows!'])
    assert.equal(statusItem().text, 'Reading 1/1')
    assert.equal(FakeWorker.instances.length, 1, 'the engine is started once')

    assert.equal(await h.editor.open('other'), true)
    await h.flush()
    assert.deepEqual(h.plugins.decorations.filter(entry => entry.pluginId === ID), [])
    assert.equal(audio().playing.length, 0)
    assert.equal(statusItem().text, 'Read aloud')
    assert.equal(await h.editor.open('en'), true)
    online = true
    selection = null
  })

  test('the settings page sets the voice, speed and highlight and manages the files', async () => {
    const root = container()
    const unmount = h.plugins.mountSettingsTab(h.plugins.settingsTabs[0], root)
    const state = () => find(root, node => node.tagName === 'section').children[1].textContent
    await until(() => state().startsWith('Installed'), 'the storage status')
    assert.equal(state(), 'Installed · 104.6 MB · 2 voices')
    assert.equal(select(root, 'Voice').value, 'bf_emma')
    assert.equal(select(root, 'Speed').value, '1.5')
    assert.equal(button(root, 'Download').disabled, true)
    assert.deepEqual(byClass(root, 'read-aloud-storage').children
      .filter(node => node.className === 'read-aloud-note').map(node => /reads English text|works offline/.test(node.textContent)), [true, true])

    select(root, 'Voice').choose('af_bella')
    select(root, 'Speed').choose('1')
    const highlight = find(root, node => node.tagName === 'input' && node.type === 'checkbox')
    assert.equal(highlight.checked, true)
    highlight.choose(false)
    await h.flush()
    assert.deepEqual(h.backend.global[ID], { voice: 'af_bella', speed: 1, highlight: false })

    // With the highlight off, reading marks nothing.
    run('read-document')
    await until(() => audio().playing.length === 1, 'reading')
    assert.equal(statusItem().text, 'Reading 1/4')
    assert.deepEqual(marks(), [])
    highlight.choose(true)
    await h.flush()
    assert.deepEqual(marked(), ['Notes'])
    run('stop')
    assert.deepEqual(marks(), [])

    button(root, 'Verify').click()
    await until(() => /files match/.test(toasts().at(-1)), 'the check')
    assert.match(toasts().at(-1), /All 6 files match their checksums/)

    // One file damaged on disk: Verify removes it and the page offers the download again.
    const damaged = Buffer.alloc(kokoro.RUNTIME_FILES[2].size, 1)
    stored().set(kokoro.RUNTIME_FILES[2].path, damaged)
    button(root, 'Verify').click()
    await until(() => /damaged/.test(toasts().at(-1)), 'the damaged file')
    assert.match(toasts().at(-1), /Removed 1 damaged file: English phonemizer/)
    assert.equal(stored().has(kokoro.RUNTIME_FILES[2].path), false)
    await until(() => state().startsWith('Incomplete'), 'the incomplete status')
    assert.equal(button(root, 'Download').disabled, false)
    const before = downloads.length
    button(root, 'Download').click()
    await until(() => state().startsWith('Installed'), 'the repair')
    assert.deepEqual(downloads.slice(before).map(item => item.path), [kokoro.RUNTIME_FILES[2].path])
    assert.equal(h.plugins.activeConfirm, null, 'the Download button is the answer')

    button(root, 'Delete').click()
    await until(() => h.plugins.activeConfirm, 'the delete question')
    assert.equal(h.plugins.activeConfirm.danger, true)
    h.plugins.activeConfirm.resolve(true)
    await until(() => state().startsWith('Not downloaded'), 'the deletion')
    assert.equal(stored().size, 0)
    assert.equal(state(), 'Not downloaded · about 104.1 MB')
    assert.equal(worker().terminated, true, 'the engine went with its files')
    assert.equal(button(root, 'Verify').disabled, true)
    unmount()
  })

  test('a failed download is reported and nothing plays', async () => {
    online = false
    run('read-document')
    await until(() => h.plugins.activeConfirm, 'the download question')
    h.plugins.activeConfirm.resolve(true)
    await until(() => /could not download/.test(toasts().at(-1)), 'the failure')
    assert.match(toasts().at(-1), /Read Aloud could not download its files: no route to host/)
    assert.equal(audio().playing.length, 0)
    assert.equal(statusItem().text, 'Read aloud')
    online = true
  })

  test('disabling stops the sound, the engine, the download and every trace', async () => {
    // Reading, with a mark on the page.
    run('read-document')
    await until(() => h.plugins.activeConfirm, 'the download question')
    h.plugins.activeConfirm.resolve(true)
    await until(() => audio().playing.length === 1, 'reading')
    assert.deepEqual(marked(), ['Notes'])
    const context = audio()
    const engine = worker()
    assert.equal(engine.terminated, false)

    await h.use()
    assert.equal(h.plugins.status[ID], undefined)
    assert.equal(context.playing.length, 0)
    assert.equal(context.state, 'closed')
    assert.equal(engine.terminated, true)
    assert.deepEqual(h.plugins.decorations, [])
    assert.deepEqual([h.plugins.statusItems.length, h.plugins.panels.length, h.plugins.commands.length, h.plugins.settingsTabs.length,
      h.plugins.selectionActions.length], [0, 0, 0, 0, 0])
    assert.equal(h.head.children.some(node => node.dataset.pluginId === ID), false)
    assert.equal([...h.backend.sessions.values()].includes(ID), false)
    assert.equal(stored().size, 5, 'the downloaded files stay for next time')

    // Enabled again and disabled in the middle of a download: the job ends with the plugin.
    stored().clear()
    await h.use(readAloud(2))
    stall = true
    const contexts = FakeAudioContext.instances.length
    run('read-document')
    await until(() => h.plugins.activeConfirm, 'the download question')
    h.plugins.activeConfirm.resolve(true)
    const started = downloads.length
    await until(() => downloads.length > started, 'the stalled download')
    assert.match(statusItem().text, /^Downloading \d+%$/)
    const toastCount = h.plugins.toasts.length
    await h.use()
    await h.flush()
    assert.equal(h.plugins.status[ID], undefined)
    assert.equal(h.plugins.statusItems.length, 0)
    assert.equal(FakeAudioContext.instances.at(-1).state, 'closed')
    assert.ok(FakeAudioContext.instances.length > contexts)
    assert.equal(stored().size, 0)
    assert.equal(h.plugins.toasts.length, toastCount, 'a cancelled download is not an error')
    stall = false
  })
})

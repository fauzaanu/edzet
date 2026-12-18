// Phase 2 unit & runtime tests for the bundled Whisper Voice plugin
// (internal/plugins/bundled/whisper-voice). Tests pure modules (models, mel,
// tokenizer, whisper KV-cached decoder, assets, engine) and full plugin
// activation/prepare/transcribe/settings/teardown through pluginHarness.mjs.
// Run with: npm test
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import { after, before, describe, test } from 'node:test'
import { container, manifest, startHarness } from './pluginHarness.mjs'

const folder = new URL('../../internal/plugins/bundled/whisper-voice/', import.meta.url)
const load = name => import(new URL(name, folder).href)
const models = await load('models.js')
const mel = await load('mel.js')
const tok = await load('tokenizer.js')
const whisper = await load('whisper.js')
const { createStore, formatBytes } = await load('assets.js')
const { startEngine } = await load('engine.js')
const declared = JSON.parse(readFileSync(new URL('edzet-plugin.json', folder), 'utf8'))

const turn = () => new Promise(resolve => setImmediate(resolve))
const tick = () => new Promise(resolve => setTimeout(resolve, 5))
const until = async (condition, what = 'condition', timeoutMs = 10_000) => {
  const deadline = Date.now() + timeoutMs
  for (let i = 0; ; i++) {
    if (await condition()) return
    if (Date.now() >= deadline) break
    await (i < 50 ? turn() : tick())
  }
  assert.fail(what + ' never happened')
}

// ---- Models & Languages ----

describe('whisper-voice models.js', () => {
  test('runtime, tokenizers and models are pinned to exact commit SHAs, sizes and SHA-256 digests', () => {
    assert.deepEqual(models.RUNTIME_FILES.map(f => f.id), ['ort', 'wasm'])
    assert.deepEqual(Object.keys(models.TOKENIZERS).sort(), ['tok-en', 'tok-multi'])
    assert.deepEqual(models.MODELS.map(m => m.id), ['tiny', 'tiny.en', 'base', 'small'])
    assert.equal(models.DEFAULT_MODEL, 'tiny')
    assert.equal(models.modelById('unknown').id, 'tiny')

    for (const file of models.ALL_PINNED_FILES) {
      assert.match(file.sha256, /^[0-9a-f]{64}$/, file.id)
      assert.match(file.path, /^(runtime|tokenizers|models)\/[\w.-]+$/, file.id)
      assert.ok(Number.isInteger(file.size) && file.size > 0, file.id)
      assert.match(
        file.url,
        /^https:\/\/(cdn\.jsdelivr\.net\/npm\/onnxruntime-web@1\.31\.1\/dist\/|huggingface\.co\/onnx-community\/whisper-[a-z.]+\/resolve\/[0-9a-f]{40}\/)/,
        file.id,
      )
    }
    assert.equal(new Set(models.ALL_PINNED_FILES.map(f => f.sha256)).size, 12)
    assert.equal(models.filesForModel('tiny').length, 5)
    assert.equal(models.filesForModel('tiny.en').length, 5)
  })

  test('language tables cover all 99 OpenAI Whisper languages (50259..50357) and special tokens', () => {
    assert.equal(models.WHISPER_LANG_ORDER.length, 99)
    assert.equal(models.LANG_TOKEN_START, 50259)
    assert.equal(models.LANG_TOKEN_END, 50357)
    assert.equal(models.LANGUAGE_TO_TOKEN.en, 50259)
    assert.equal(models.LANGUAGE_TO_TOKEN.ar, 50272)
    assert.equal(models.LANGUAGE_TO_TOKEN.hi, 50276)
    assert.equal(models.LANGUAGE_TO_TOKEN.ur, 50290)
    assert.equal(models.LANGUAGE_TO_TOKEN.si, 50322)
    assert.equal(models.LANGUAGE_TO_TOKEN.su, 50357)
    assert.equal(models.LANGUAGE_TO_TOKEN.dv, undefined)
    assert.equal(models.TOKEN_TO_LANGUAGE[50259], 'en')
    assert.equal(models.TOKEN_TO_LANGUAGE[50357], 'su')

    assert.equal(models.UI_LANGUAGES.length, 100) // auto + 99 Whisper languages
    assert.equal(models.UI_LANGUAGES[0].code, 'auto')
    assert.equal(models.normalizeLanguage('en-US'), 'en')
    assert.equal(models.normalizeLanguage('AR'), 'ar')
    assert.equal(models.normalizeLanguage('dv'), 'auto')

    const multi = models.specialTokens(true)
    assert.deepEqual([multi.eot, multi.sot, multi.transcribe, multi.noTimestamps, multi.timestampBegin], [50257, 50258, 50359, 50363, 50364])
    const enOnly = models.specialTokens(false)
    assert.deepEqual([enOnly.eot, enOnly.sot, enOnly.noTimestamps, enOnly.timestampBegin], [50256, 50257, 50362, 50363])
  })
})

// ---- Mel Spectrogram & Chunker ----

describe('whisper-voice mel.js', () => {
  test('Bluestein 400-point DFT power spectrum matches exact naive 400-point DFT to <1e-10', () => {
    const frame = new Float64Array(mel.N_FFT)
    for (let n = 0; n < mel.N_FFT; n++) {
      frame[n] = (Math.sin(0.17 * n) + 0.4 * Math.cos(0.63 * n) - 0.25 * Math.sin(1.41 * n)) * mel.HANN_WINDOW[n]
    }
    const fast = mel.dft400Power(frame)
    assert.equal(fast.length, 201)
    let maxErr = 0
    for (let k = 0; k < 201; k++) {
      let re = 0
      let im = 0
      const w = (-2 * Math.PI * k) / 400
      for (let n = 0; n < 400; n++) {
        re += frame[n] * Math.cos(w * n)
        im += frame[n] * Math.sin(w * n)
      }
      const exact = re * re + im * im
      const err = Math.abs(fast[k] - exact)
      if (err > maxErr) maxErr = err
    }
    assert.ok(maxErr < 1e-10, 'max DFT power error was ' + maxErr)
  })

  test('periodic Hann window and Slaney 80-bin Mel filterbank satisfy Whisper invariants', () => {
    assert.equal(mel.HANN_WINDOW.length, 400)
    assert.ok(Math.abs(mel.HANN_WINDOW[0]) < 1e-15)
    assert.ok(Math.abs(mel.HANN_WINDOW[200] - 1) < 1e-15)
    assert.ok(Math.abs(mel.HANN_WINDOW[1] - mel.HANN_WINDOW[399]) < 1e-15)

    const bank = mel.buildMelFilterbank()
    assert.equal(bank.length, 80 * 201)
    let prevPeak = -1
    for (let m = 0; m < 80; m++) {
      let rowSum = 0
      let peakBin = -1
      let peakVal = 0
      for (let k = 0; k < 201; k++) {
        const v = bank[m * 201 + k]
        assert.ok(v >= 0, 'negative filter weight')
        rowSum += v
        if (v > peakVal) {
          peakVal = v
          peakBin = k
        }
      }
      assert.ok(rowSum > 0, 'empty mel filter row ' + m)
      assert.ok(peakBin >= prevPeak, 'non-monotonic mel peak at row ' + m)
      prevPeak = peakBin
    }
  })

  test('extractLogMelFeatures outputs [1, 80, 3000] with expected silence floor and sine peak', () => {
    // 1) Pure silence -> all values equal (-10 + 4) / 4 = -1.5
    const silence = mel.extractLogMelFeatures(new Float32Array(16000))
    assert.ok(silence instanceof Float32Array)
    assert.equal(silence.length, 80 * 3000)
    for (let i = 0; i < silence.length; i += 97) {
      assert.ok(Math.abs(silence[i] - -1.5) < 1e-5, 'silence value ' + silence[i])
    }

    // 2) 1 second of 1000 Hz sine wave -> sharp energy peak near 1000 Hz Mel bin in active frames, floor in padded frames
    const sine = new Float32Array(16000)
    for (let i = 0; i < sine.length; i++) sine[i] = 0.5 * Math.sin((2 * Math.PI * 1000 * i) / 16000)
    const feat = mel.extractLogMelFeatures(sine)
    assert.equal(feat.length, 80 * 3000)

    let bestMel = -1
    let bestVal = -Infinity
    const activeFrame = 50 // 0.5 s into the 1 s tone
    for (let m = 0; m < 80; m++) {
      const v = feat[m * 3000 + activeFrame]
      assert.ok(Number.isFinite(v))
      if (v > bestVal) {
        bestVal = v
        bestMel = m
      }
    }
    // Expected Slaney mel index for 1000 Hz out of [0..8000 Hz] across 80 bins
    const expectedMel = Math.round((mel.hzToMelSlaney(1000) / mel.hzToMelSlaney(8000)) * 81) - 1
    assert.ok(Math.abs(bestMel - expectedMel) <= 2, `1 kHz peak bin=${bestMel}, expected ~${expectedMel}`)
    assert.ok(bestVal > 0.5, 'active tone peak normalized above 0.5: ' + bestVal)
    const quietFrame = 1500 // 15 s (zero-padded region)
    assert.ok(feat[bestMel * 3000 + quietFrame] < bestVal - 1.5, 'zero-padded frame stays near clamped floor')
  })

  test('30 s overlapping chunking and boundary word deduplication', () => {
    const short = new Float32Array(16000 * 5)
    assert.equal(mel.chunkAudio(short).length, 1)

    const long = new Float32Array(16000 * 65) // 65 s -> [0..30], [28..58], [56..65]
    const chunks = mel.chunkAudio(long)
    assert.equal(chunks.length, 3)
    assert.deepEqual(
      chunks.map(c => [c.startSample, c.endSample]),
      [
        [0, 480000],
        [448000, 928000],
        [896000, 1040000],
      ],
    )

    assert.equal(
      mel.mergeChunkTranscripts([
        'The quick brown fox jumps over the lazy dog.',
        'the lazy dog and runs into the forest',
        'into the forest quickly!',
      ]),
      'The quick brown fox jumps over the lazy dog. and runs into the forest quickly!',
    )
    assert.equal(mel.mergeChunkTranscripts(['', '  Hello world  ', '']), 'Hello world')
  })
})

// ---- GPT-2 Byte-Level BPE Tokenizer ----

describe('whisper-voice tokenizer.js', () => {
  const b2u = tok.buildBytesToUnicode()
  const encodePiece = str => Array.from(new TextEncoder().encode(str), b => b2u.get(b)).join('')

  test('decodes ASCII, punctuation, multi-byte UTF-8 (Arabic, accented, emoji) and skips special tokens', () => {
    assert.equal(b2u.size, 256)
    assert.equal(new Set(b2u.values()).size, 256)

    const mockJson = {
      model: {
        vocab: {
          [encodePiece('Hello')]: 10,
          [encodePiece(', ')]: 11,
          [encodePiece('café')]: 12,
          [encodePiece(' مرحبا ')]: 13,
          [encodePiece('🎙️!')]: 14,
          [encodePiece(' world')]: 15,
        },
      },
      added_tokens: [
        { id: 50257, content: '<|endoftext|>', special: true },
        { id: 50258, content: '<|startoftranscript|>', special: true },
        { id: 50259, content: '<|en|>', special: true },
        { id: 50363, content: '<|notimestamps|>', special: true },
        { id: 50364, content: '<|0.00|>', special: true },
      ],
    }

    const buf = new TextEncoder().encode(JSON.stringify(mockJson)).buffer
    const decoder = tok.createWhisperTokenizer(buf)
    assert.equal(decoder.isSpecial(50257), true)
    assert.equal(decoder.isSpecial(50258), true)
    assert.equal(decoder.isSpecial(10), false)

    const out = decoder.decode([50258, 50259, 50363, 10, 11, 12, 13, 14, 50364, 50257])
    assert.equal(out, 'Hello, café مرحبا 🎙️!')
    assert.equal(decoder.decode([10, 15]), 'Hello world')
  })

  test('preserves multilingual BPE token 50256 and decodes multi-byte UTF-8 split across consecutive tokens', () => {
    const pieceFromBytes = bytes => Array.from(bytes, b => b2u.get(b)).join('')
    // 2-byte Thaana letter 'ދ' (0xDE, 0x8B) split 1+1
    const thaanaBytes = new TextEncoder().encode('ދ')
    // 3-byte Euro sign '€' (0xE2, 0x82, 0xAC) split 2+1
    const euroBytes = new TextEncoder().encode('€')
    // 4-byte microphone emoji '🎙' (0xF0, 0x9F, 0x8E, 0x99) split 2+2
    const micBytes = new TextEncoder().encode('🎙')

    const multiJson = {
      model: {
        vocab: {
          [encodePiece(' ')]: 220,
          [pieceFromBytes(thaanaBytes.slice(0, 1))]: 1001,
          [pieceFromBytes(thaanaBytes.slice(1))]: 1002,
          [pieceFromBytes(euroBytes.slice(0, 2))]: 1003,
          [pieceFromBytes(euroBytes.slice(2))]: 1004,
          [pieceFromBytes(micBytes.slice(0, 2))]: 1005,
          [pieceFromBytes(micBytes.slice(2))]: 1006,
          // Multilingual Whisper has normal BPE token 50256; <|endoftext|> starts at 50257
          [encodePiece('OK')]: 50256,
        },
      },
      added_tokens: [
        { id: 50257, content: '<|endoftext|>', special: true },
        { id: 50258, content: '<|startoftranscript|>', special: true },
      ],
    }

    const multiDecoder = tok.createWhisperTokenizer(multiJson)
    assert.equal(multiDecoder.isSpecial(50256), false)
    assert.equal(multiDecoder.isSpecial(50257), true)
    assert.equal(multiDecoder.decode([50258, 50256, 220, 1001, 1002, 220, 1003, 1004, 220, 1005, 1006, 50257]), 'OK ދ € 🎙')
    assert.ok(!multiDecoder.decode([1001, 1002, 1003, 1004, 1005, 1006]).includes('\uFFFD'))

    // English-only Whisper still marks 50256 as special via added_tokens
    const enDecoder = tok.createWhisperTokenizer({
      model: { vocab: { [encodePiece('Hi')]: 1 } },
      added_tokens: [{ id: 50256, content: '<|endoftext|>', special: true }],
    })
    assert.equal(enDecoder.isSpecial(50256), true)
    assert.equal(enDecoder.decode([1, 50256]), 'Hi')
  })
})

// ---- Whisper KV-Cached Decoder with Mock ONNX Sessions ----

describe('whisper-voice whisper.js', () => {
  function makeTrackedOrt() {
    const created = []
    class Tensor {
      constructor(type, data, dims, tag = '') {
        this.type = type
        this.data = data
        this.dims = dims
        this.tag = tag
        this.disposed = false
        created.push(this)
      }
      dispose() {
        this.disposed = true
      }
    }
    return { ort: { Tensor }, created }
  }

  function makeMockTokenizer(words) {
    const map = new Map(words.map((w, i) => [100 + i, w]))
    return {
      decode(ids) {
        return ids.map(id => map.get(id) ?? '').join('').trim()
      },
    }
  }

  function makeMergedSessions({ ort, model, langDetectToken, stepTokens, onStep }) {
    const pastNames = []
    for (let i = 0; i < model.decoderLayers; i++) {
      pastNames.push(
        `past_key_values.${i}.decoder.key`,
        `past_key_values.${i}.decoder.value`,
        `past_key_values.${i}.encoder.key`,
        `past_key_values.${i}.encoder.value`,
      )
    }
    const calls = []
    let decodeIdx = 0

    const encoderSession = {
      inputNames: ['input_features'],
      released: false,
      async run(feeds) {
        assert.deepEqual(feeds.input_features.dims, [1, 80, 3000])
        return {
          last_hidden_state: new ort.Tensor('float32', new Float32Array(8), [1, 1500, model.dModel], 'enc-hidden'),
        }
      },
      async release() { this.released = true },
    }

    const decoderSession = {
      inputNames: ['input_ids', 'encoder_hidden_states', 'use_cache_branch', ...pastNames],
      released: false,
      async run(feeds) {
        const ids = Array.from(feeds.input_ids.data, Number)
        const useCache = feeds.use_cache_branch.data[0]
        const encoderPastRefs = {}
        for (const name of pastNames) {
          if (name.includes('.encoder.')) encoderPastRefs[name] = feeds[name]
        }
        calls.push({ ids, useCache, encoderPastRefs, feeds })
        await onStep?.(calls.length, feeds)

        const seqLen = ids.length
        const logits = new Float32Array(seqLen * model.vocabSize).fill(-10)
        const lastOffset = (seqLen - 1) * model.vocabSize

        // Language detection pass: [50258] only
        if (ids.length === 1 && ids[0] === 50258 && !useCache) {
          logits[lastOffset + langDetectToken] = 12
        } else {
          const spec = stepTokens[decodeIdx++] ?? { win: model.multilingual ? 50257 : 50256 }
          if (spec.alsoHigh) {
            for (const id of spec.alsoHigh) logits[lastOffset + id] = 99
          }
          logits[lastOffset + spec.win] = 15
        }

        const outputs = {
          logits: new ort.Tensor('float32', logits, [1, seqLen, model.vocabSize], 'logits'),
        }
        for (const pastName of pastNames) {
          const presentName = pastName.replace(/^past_key_values\./, 'present.')
          const isEnc = pastName.includes('.encoder.')
          const tag = `${presentName}@call${calls.length}`
          outputs[presentName] = new ort.Tensor(
            'float32',
            new Float32Array(4),
            [1, model.decoderHeads, isEnc && useCache ? 0 : calls.length, model.headDim],
            tag,
          )
        }
        return outputs
      },
      async release() { this.released = true },
    }

    return { encoderSession, decoderSession, calls, pastNames }
  }

  test('auto-language detection, KV-cache encoder preservation, logit suppression and zero leaked tensors', async () => {
    const { ort, created } = makeTrackedOrt()
    const model = models.modelById('tiny')
    const tokenizer = makeMockTokenizer(['Bonjour', ' le', ' monde'])
    // Step 0 tries to emit 220 (begin_suppress), 50257 (eot begin_suppress), and 50365 (timestamp)
    // with higher logits, verifying they are suppressed and token 100 wins!
    const { encoderSession, decoderSession, calls } = makeMergedSessions({
      ort,
      model,
      langDetectToken: models.LANGUAGE_TO_TOKEN.fr, // 50265
      stepTokens: [
        { win: 100, alsoHigh: [220, 50257, 50365] },
        { win: 101, alsoHigh: [50364, 50400] },
        { win: 102 },
        { win: 50257 }, // EOT
      ],
    })

    const transcriber = whisper.createTranscriber({ ort, encoderSession, decoderSession, tokenizer, model })
    const res = await transcriber.transcribe({ pcm: new Float32Array(16000), language: 'auto' })

    assert.equal(res.text, 'Bonjour le monde')
    assert.equal(res.language, 'fr')
    assert.equal(calls.length, 5) // 1 lang-detect + 4 decode steps
    assert.deepEqual(calls[0].ids, [50258])
    assert.equal(calls[0].useCache, false)
    assert.deepEqual(calls[1].ids, [50258, 50265, 50359, 50363])
    assert.equal(calls[1].useCache, false)
    assert.deepEqual(calls[2].ids, [100])
    assert.equal(calls[2].useCache, true)
    assert.deepEqual(calls[3].ids, [101])
    assert.equal(calls[3].useCache, true)

    // Verify step 0's present.*.encoder.* tensors were preserved verbatim across cached steps 2, 3, 4!
    const encKeyStep2 = calls[2].encoderPastRefs['past_key_values.0.encoder.key']
    const encKeyStep3 = calls[3].encoderPastRefs['past_key_values.0.encoder.key']
    const encKeyStep4 = calls[4].encoderPastRefs['past_key_values.0.encoder.key']
    assert.equal(encKeyStep2.tag, 'present.0.encoder.key@call2')
    assert.equal(encKeyStep3, encKeyStep2)
    assert.equal(encKeyStep4, encKeyStep2)

    // Every single ORT tensor created during transcription must be disposed!
    const leaked = created.filter(t => !t.disposed)
    assert.equal(leaked.length, 0, 'leaked tensors: ' + leaked.map(t => t.tag).join(', '))

    await transcriber.dispose()
    assert.equal(encoderSession.released, true)
    assert.equal(decoderSession.released, true)
  })

  test('explicit language skips detection pass; tiny.en uses English-only prompt [50257, 50362]', async () => {
    // Explicit Arabic on multilingual tiny
    {
      const { ort, created } = makeTrackedOrt()
      const model = models.modelById('tiny')
      const tokenizer = makeMockTokenizer(['مرحبا'])
      const { encoderSession, decoderSession, calls } = makeMergedSessions({
        ort,
        model,
        langDetectToken: 50259,
        stepTokens: [{ win: 100 }, { win: 50257 }],
      })
      const transcriber = whisper.createTranscriber({ ort, encoderSession, decoderSession, tokenizer, model })
      const res = await transcriber.transcribe({ pcm: new Float32Array(8000), language: 'ar' })
      assert.equal(res.text, 'مرحبا')
      assert.equal(res.language, 'ar')
      assert.equal(calls.length, 2)
      assert.deepEqual(calls[0].ids, [50258, models.LANGUAGE_TO_TOKEN.ar, 50359, 50363])
      assert.equal(created.filter(t => !t.disposed).length, 0)
    }

    // English-only tiny.en
    {
      const { ort, created } = makeTrackedOrt()
      const model = models.modelById('tiny.en')
      const tokenizer = makeMockTokenizer(['Hello', ' Edzet'])
      const { encoderSession, decoderSession, calls } = makeMergedSessions({
        ort,
        model,
        langDetectToken: 50259,
        stepTokens: [{ win: 100, alsoHigh: [50363] }, { win: 101 }, { win: 50256 }],
      })
      const transcriber = whisper.createTranscriber({ ort, encoderSession, decoderSession, tokenizer, model })
      const res = await transcriber.transcribe({ pcm: new Float32Array(8000), language: 'auto' })
      assert.equal(res.text, 'Hello Edzet')
      assert.equal(res.language, 'en')
      assert.deepEqual(calls[0].ids, [50257, 50362])
      assert.equal(created.filter(t => !t.disposed).length, 0)
    }
  })

  test('repetition loop guard halts hallucination loops and abort signal stops mid-decoding', async () => {
    // 1) Repetition guard
    assert.deepEqual(whisper.detectRepetitionLoop([1, 2, 3, 2, 3, 2, 3]), { repeated: true, trimTo: 3 })
    assert.deepEqual(whisper.detectRepetitionLoop([7, 7, 7, 7, 7, 7]), { repeated: true, trimTo: 1 })
    assert.deepEqual(whisper.detectRepetitionLoop([1, 2, 3, 4]), { repeated: false, trimTo: 4 })

    const { ort, created } = makeTrackedOrt()
    const model = models.modelById('tiny')
    const tokenizer = makeMockTokenizer(['Hello', ' uh', ' huh'])
    // Emits 'Hello', then repeats (' uh', ' huh') forever -> guard breaks at 3 repeats and trims
    const loopTokens = [{ win: 100 }, ...Array.from({ length: 30 }, (_, i) => ({ win: i % 2 === 0 ? 101 : 102 }))]
    const { encoderSession, decoderSession, calls } = makeMergedSessions({
      ort,
      model,
      langDetectToken: 50259,
      stepTokens: loopTokens,
    })
    const transcriber = whisper.createTranscriber({ ort, encoderSession, decoderSession, tokenizer, model })
    const res = await transcriber.transcribe({ pcm: new Float32Array(8000), language: 'en' })
    assert.equal(res.text, 'Hello uh huh')
    assert.equal(calls.length, 7) // 1 ('Hello') + 6 (3x2-gram) -> halted early, never hit 224!
    assert.equal(created.filter(t => !t.disposed).length, 0)

    // 2) Abort mid-decode
    const ac = new AbortController()
    const { ort: ort2, created: created2 } = makeTrackedOrt()
    const { encoderSession: enc2, decoderSession: dec2 } = makeMergedSessions({
      ort: ort2,
      model,
      langDetectToken: 50259,
      stepTokens: [{ win: 100 }, { win: 101 }, { win: 102 }],
      onStep(stepNum) {
        if (stepNum === 2) ac.abort()
      },
    })
    const transcriber2 = whisper.createTranscriber({ ort: ort2, encoderSession: enc2, decoderSession: dec2, tokenizer, model })
    await assert.rejects(
      transcriber2.transcribe({ pcm: new Float32Array(8000), language: 'en' }, { signal: ac.signal }),
      { name: 'AbortError' },
    )
    assert.equal(created2.filter(t => !t.disposed).length, 0, 'abort cleans up all tensors')
  })
})

// ---- Assets Store (SHA-256 verification, corruption recovery, per-model delete) ----

describe('whisper-voice assets.js', () => {
  const sha = bytes => createHash('sha256').update(bytes).digest('hex')
  const blobs = {
    'runtime/ort.mjs': Buffer.from('export const env = {}'),
    'runtime/ort.wasm': Buffer.alloc(1024, 5),
    'tokenizers/multi.json': Buffer.from('{"model":{"vocab":{"a":0}}}'),
    'models/tiny-enc.onnx': Buffer.alloc(2048, 1),
    'models/tiny-dec.onnx': Buffer.alloc(3072, 2),
    'models/base-enc.onnx': Buffer.alloc(2560, 3),
    'models/base-dec.onnx': Buffer.alloc(4096, 4),
  }
  const f = (id, path) => ({ id, label: id, path, url: 'https://files.example/' + path, size: blobs[path].length, sha256: sha(blobs[path]) })
  const runtime = [f('ort', 'runtime/ort.mjs'), f('wasm', 'runtime/ort.wasm')]
  const tokenizers = { 'tok-multi': f('tok-multi', 'tokenizers/multi.json') }
  const testModels = [
    { id: 'tiny', label: 'Tiny', tokenizerId: 'tok-multi', encoder: f('tiny-enc', 'models/tiny-enc.onnx'), decoder: f('tiny-dec', 'models/tiny-dec.onnx') },
    { id: 'base', label: 'Base', tokenizerId: 'tok-multi', encoder: f('base-enc', 'models/base-enc.onnx'), decoder: f('base-dec', 'models/base-dec.onnx') },
  ]

  function fakeApi() {
    const files = new Map()
    const downloads = []
    return {
      files,
      downloads,
      data: {
        stat: async path => (files.has(path) ? { path, isDir: false, size: files.get(path).length } : null),
        readBytes: async path => {
          if (!files.has(path)) throw new Error('missing: ' + path)
          return new Uint8Array(files.get(path))
        },
        delete: async (path, opts) => {
          for (const key of [...files.keys()]) {
            if (key === path || (opts?.recursive && key.startsWith(path + '/'))) files.delete(key)
          }
        },
      },
      net: {
        downloadToData: async opts => {
          if (opts.signal?.aborted) throw new DOMException('aborted', 'AbortError')
          downloads.push(opts)
          const bytes = blobs[opts.path]
          opts.onProgress?.({ received: 0, total: bytes.length })
          opts.onProgress?.({ received: bytes.length, total: bytes.length })
          if (sha(bytes) !== opts.expectedSha256) throw new Error('checksum mismatch')
          files.set(opts.path, bytes)
          return { path: opts.path, scope: 'global', size: bytes.length, sha256: sha(bytes), status: 200 }
        },
      },
    }
  }

  test('downloads missing files, detects & deletes corruption, supports per-model removal and removeAll', async () => {
    const api = fakeApi()
    const store = createStore(api, { runtime, tokenizers, models: testModels })

    assert.equal((await store.status()).ready, false)
    const missingTiny = await store.missing('tiny')
    assert.equal(missingTiny.length, 5)
    await store.download(missingTiny)
    assert.deepEqual((await store.status()).installedModels, ['tiny'])

    // Downloading base reuses runtime + tokenizer -> only 2 model files fetched
    const missingBase = await store.missing('base')
    assert.deepEqual(missingBase.map(x => x.id), ['base-enc', 'base-dec'])
    await store.download(missingBase)
    assert.deepEqual((await store.status()).installedModels, ['tiny', 'base'])

    // Corrupt tiny encoder -> read() throws and removes damaged file; verify() catches another damaged file
    const bad = Buffer.from(blobs['models/tiny-enc.onnx'])
    bad[0] ^= 0xff
    api.files.set('models/tiny-enc.onnx', bad)
    await assert.rejects(store.read(testModels[0].encoder), /damaged and was removed/)
    assert.equal(api.files.has('models/tiny-enc.onnx'), false)

    const badDec = Buffer.from(blobs['models/base-dec.onnx'])
    badDec[5] ^= 0xff
    api.files.set('models/base-dec.onnx', badDec)
    assert.deepEqual(await store.verify(), { checked: 6, removed: ['base-dec'] })

    // Per-model removal deletes only that model's weights, keeping runtime & tokenizer
    await store.removeModel('tiny')
    assert.equal(api.files.has('models/tiny-dec.onnx'), false)
    assert.equal(api.files.has('runtime/ort.wasm'), true)
    assert.equal(api.files.has('tokenizers/multi.json'), true)

    await store.removeAll()
    assert.equal(api.files.size, 0)
    assert.equal(formatBytes(58_300_000), '55.6 MB')
  })
})

// ---- Engine Client (Worker & Fallback) ----

class FakeWhisperWorker {
  static instances = []
  static nextResult = { text: 'Hello from Whisper worker.', language: 'en', segments: [{ start: 0, end: 1, text: 'Hello from Whisper worker.' }] }
  static initGate = null
  constructor(url, options) {
    Object.assign(this, { url, options, messages: [], jobs: [], cancels: [], terminated: false, init: null })
    FakeWhisperWorker.instances.push(this)
  }
  postMessage(message, transfer = []) {
    this.messages.push({ message, transfer })
    if (message.type === 'init') {
      this.init = message
      const sendReady = () => {
        if (!this.terminated) this.onmessage?.({ data: { type: 'ready' } })
      }
      if (FakeWhisperWorker.initGate) {
        FakeWhisperWorker.initGate(this, sendReady)
      } else {
        setImmediate(sendReady)
      }
    } else if (message.type === 'transcribe') {
      this.jobs.push(message)
      setImmediate(() => {
        if (this.terminated || this.cancels.includes(message.id)) return
        this.onmessage?.({ data: { type: 'progress', id: message.id, message: 'Transcribing…', fraction: 0.5 } })
        this.onmessage?.({ data: { type: 'interim', id: message.id, text: FakeWhisperWorker.nextResult.text } })
        this.onmessage?.({ data: { type: 'result', id: message.id, result: FakeWhisperWorker.nextResult } })
      })
    } else if (message.type === 'cancel') {
      this.cancels.push(message.id)
    }
  }
  terminate() {
    this.terminated = true
  }
}

describe('whisper-voice engine.js', () => {
  const bundle = () => ({
    modelId: 'tiny',
    ort: new ArrayBuffer(4),
    wasm: new ArrayBuffer(8),
    tokenizer: new ArrayBuffer(16),
    encoder: new ArrayBuffer(32),
    decoder: new ArrayBuffer(64),
  })

  test('transfers model buffers to worker, runs transcribe with progress/interim, and terminates cleanly', async () => {
    FakeWhisperWorker.instances.length = 0
    const engine = await startEngine(async () => bundle(), {
      workerUrl: '/edzet-plugins/whisper-voice/worker.js',
      WorkerClass: FakeWhisperWorker,
    })
    assert.equal(engine.kind, 'worker')
    const worker = FakeWhisperWorker.instances[0]
    assert.equal(worker.messages[0].transfer.length, 5)

    const progress = []
    const interims = []
    const res = await engine.transcribe(
      { pcm: new Float32Array(320), language: 'en' },
      { progress: (m, f) => progress.push([m, f]), onChunk: t => interims.push(t) },
    )
    assert.equal(res.text, 'Hello from Whisper worker.')
    assert.deepEqual(progress, [['Transcribing…', 0.5]])
    assert.deepEqual(interims, ['Hello from Whisper worker.'])

    engine.dispose()
    assert.equal(worker.terminated, true)
    await assert.rejects(engine.transcribe({ pcm: new Float32Array(320) }), /has stopped/)
  })

  test('startEngine propagates readFiles() corruption errors without calling onFallback or pageEngine', async () => {
    FakeWhisperWorker.instances.length = 0
    let readCalls = 0
    const fallbacks = []
    await assert.rejects(
      startEngine(
        async () => {
          readCalls++
          throw new Error('Whisper Tiny encoder is damaged and was removed. Download it again.')
        },
        {
          workerUrl: '/edzet-plugins/whisper-voice/worker.js',
          WorkerClass: FakeWhisperWorker,
          onFallback: reason => fallbacks.push(reason),
        },
      ),
      /damaged and was removed/,
    )
    assert.equal(readCalls, 1)
    assert.equal(fallbacks.length, 0)
    assert.equal(FakeWhisperWorker.instances.length, 0)
  })

  test('worker transcribe() removes its abort listener when the job settles normally', async () => {
    FakeWhisperWorker.instances.length = 0
    const engine = await startEngine(async () => bundle(), {
      workerUrl: '/edzet-plugins/whisper-voice/worker.js',
      WorkerClass: FakeWhisperWorker,
    })
    let added = 0
    let removed = 0
    const trackedSignal = {
      aborted: false,
      addEventListener(type, fn) {
        if (type === 'abort' && typeof fn === 'function') added++
      },
      removeEventListener(type, fn) {
        if (type === 'abort' && typeof fn === 'function') removed++
      },
    }
    const res = await engine.transcribe({ pcm: new Float32Array(320), language: 'en' }, { signal: trackedSignal })
    assert.equal(res.text, 'Hello from Whisper worker.')
    assert.equal(added, 1)
    assert.equal(removed, 1)
    engine.dispose()
  })
})

// ---- Full Plugin in Real Plugin Runtime (pluginHarness.mjs) ----

describe('whisper-voice plugin in Edzet runtime', () => {
  const ID = 'whisper-voice'
  let h, downloads, realDigest
  const pinned = models.ALL_PINNED_FILES
  const whisperManifest = (revision = 1) =>
    manifest(ID, {
      name: declared.name,
      version: declared.version,
      icon: declared.icon,
      styles: declared.styles,
      source: 'bundled',
      path: '',
      permissions: declared.permissions,
      revision,
    })

  const find = (node, pred) => (pred(node) ? node : node.children.map(child => find(child, pred)).find(Boolean))
  const button = (root, label) => find(root, n => n.tagName === 'button' && n.textContent === label)

  before(async () => {
    h = await startHarness('whisper-voice-plugin')
    h.backend.handlers['pluginservice.SyncProviders'] = () => undefined
    const Base = container().constructor
    class Element extends Base {
      constructor(tag) {
        super(tag)
        Object.assign(this, { listeners: {}, attributes: {}, className: '', hidden: false, disabled: false, value: '', checked: false })
      }
      addEventListener(type, fn) { (this.listeners[type] ??= []).push(fn) }
      setAttribute(name, val) { this.attributes[name] = String(val) }
      fire(type) { for (const fn of this.listeners[type] ?? []) fn({ target: this }) }
      click() { if (!this.disabled) this.fire('click') }
      choose(val) { this.value = val; this.fire('change') }
    }
    globalThis.document.createElement = tag => new Element(tag)
    globalThis.Worker = FakeWhisperWorker
    FakeWhisperWorker.instances.length = 0

    h.sources[ID] = Object.fromEntries(
      readdirSync(folder)
        .filter(name => /\.(js|css)$/.test(name))
        .map(name => [
          name,
          readFileSync(new URL(name, folder), 'utf8').replace(/from '\.\//g, "from '/edzet-plugins/" + ID + '/'),
        ]),
    )

    // Stand-in files carry a 2-byte tag matching their pinned entry for SHA-256 check
    realDigest = crypto.subtle.digest.bind(crypto.subtle)
    crypto.subtle.digest = async (algorithm, bytes) => {
      const view = new Uint8Array(bytes.buffer ?? bytes, bytes.byteOffset ?? 0, bytes.byteLength)
      const pin = view[0] === 0 && pinned[view[1] - 1]
      return pin && pin.size === view.length ? Uint8Array.from(Buffer.from(pin.sha256, 'hex')).buffer : realDigest(algorithm, bytes)
    }

    downloads = []
    h.backend.netFetch = async (url, init) => {
      if (url.endsWith('/net/cancel')) return new Response('{"ok":true}')
      assert.ok(url.endsWith('/edzet-plugin-io/net/download'), url)
      const body = JSON.parse(init.body)
      const lines = events => new Response(events.map(e => JSON.stringify(e) + '\n').join(''))
      downloads.push({ id: h.backend.sessions.get(init.headers['X-Edzet-Plugin-Session']), ...body, jobs: h.plugins.runningJobs(ID).map(j => j.label) })
      const file = pinned.find(item => item.url === body.url)
      const standIn = Buffer.alloc(file.size)
      standIn[1] = pinned.indexOf(file) + 1
      ;(h.backend.data[body.scope][ID] ??= new Map()).set(body.path, standIn)
      return lines([
        { type: 'progress', received: 0, total: file.size },
        { type: 'done', received: file.size, total: file.size, status: 200, url: body.url, path: body.path, size: file.size, sha256: body.expectedSha256 },
      ])
    }
  })

  after(() => {
    if (realDigest) crypto.subtle.digest = realDigest
    delete globalThis.Worker
    return h?.server.close()
  })

  test('manifest & files obey size and security caps', () => {
    assert.equal(declared.id, ID)
    assert.equal(declared.icon, 'Mic')
    assert.deepEqual(declared.permissions, ['voice:provider', 'ui:chrome', 'ui:css', 'storage', 'network'])
    const files = readdirSync(folder).sort()
    assert.deepEqual(files, [
      'assets.js', 'edzet-plugin.json', 'engine.js', 'index.js', 'mel.js',
      'models.js', 'styles.css', 'tokenizer.js', 'whisper.js', 'worker.js',
    ])
    for (const name of files) {
      const src = readFileSync(new URL(name, folder), 'utf8')
      assert.ok(src.length < 65536, name + ' under 64 KiB')
      assert.doesNotMatch(src, /\beval\(|new Function|document\.write|innerHTML|child_process|setInterval/, name)
    }
  })

  test('registers voice provider and settings tab with zero network traffic on enable', async () => {
    await h.use(whisperManifest())
    assert.deepEqual(h.plugins.status[ID], { state: 'active', error: '' })
    assert.equal(h.plugins.voiceProviders.length, 1)
    const provider = h.plugins.voiceProviders[0]
    assert.equal(provider.key, 'whisper-voice:voice:whisper')
    assert.equal(provider.name, 'Whisper (Local)')
    assert.equal(provider.local, true)
    assert.equal(provider.defaultModel, 'tiny')
    assert.equal(provider.defaultLanguage, 'auto')
    assert.equal(provider.settingsTab, 'settings')
    assert.equal(provider.languages.length, 100)
    assert.deepEqual(h.plugins.settingsTabs.map(t => [t.pluginId, t.id, t.title]), [[ID, 'settings', 'Whisper Voice']])
    assert.equal(downloads.length, 0)
    assert.equal(FakeWhisperWorker.instances.length, 0)

    const initialStatus = await provider.definition.status()
    assert.equal(initialStatus.ready, false)
    assert.equal(initialStatus.needsSetup, true)
    assert.match(initialStatus.message, /Model download needed/)

    const listed = await provider.definition.listModels()
    assert.deepEqual(listed.map(m => [m.id, m.installed]), [
      ['tiny', false],
      ['tiny.en', false],
      ['base', false],
      ['small', false],
    ])
  })

  test('prepare() confirms download, runs inside api.jobs.run, and transcribe() runs in worker + hot-swaps models', async () => {
    const provider = h.plugins.voiceProviders[0]
    const ac = new AbortController()

    // 1) Declining confirmation downloads nothing and returns false
    const declinedPromise = provider.definition.prepare({ signal: ac.signal, progress: () => {} })
    await until(() => h.plugins.activeConfirm, 'confirm dialog')
    assert.match(h.plugins.activeConfirm.title, /Download Whisper/)
    h.plugins.activeConfirm.resolve(false)
    assert.equal(await declinedPromise, false)
    assert.equal(downloads.length, 0)

    // 2) Accepting downloads the 5 pinned files inside a tracked job into global api.data
    const progressCalls = []
    const acceptedPromise = provider.definition.prepare({
      signal: ac.signal,
      progress: (m, f) => progressCalls.push([m, f]),
    })
    await until(() => h.plugins.activeConfirm, 'confirm dialog 2')
    h.plugins.activeConfirm.resolve(true)
    assert.equal(await acceptedPromise, true)
    assert.equal(downloads.length, 5)
    assert.ok(downloads.every(d => d.scope === 'global' && d.jobs.length === 1))
    assert.equal(h.backend.data.vault[ID], undefined)
    assert.ok(progressCalls.length > 0)

    const readyStatus = await provider.definition.status()
    assert.equal(readyStatus.ready, true)
    assert.match(readyStatus.message, /Offline ready/)

    // 3) Transcribe with tiny
    const result = await provider.definition.transcribe(
      { pcm: new Float32Array(16000), sampleRate: 16000, durationMs: 1000, toWav: () => new Uint8Array(0) },
      { model: 'tiny', language: 'en' },
      { signal: ac.signal, progress: () => {}, emitInterim: () => {} },
    )
    assert.equal(result.text, 'Hello from Whisper worker.')
    assert.equal(FakeWhisperWorker.instances.length, 1)
    assert.equal(FakeWhisperWorker.instances[0].init.files.modelId, 'tiny')

    // 4) Switching to tiny.en downloads only tok-en + tiny.en weights and hot-swaps worker
    const prevWorker = FakeWhisperWorker.instances[0]
    await provider.definition.transcribe(
      { pcm: new Float32Array(16000), sampleRate: 16000, durationMs: 1000, toWav: () => new Uint8Array(0) },
      { model: 'tiny.en', language: 'en' },
      { signal: ac.signal, progress: () => {}, emitInterim: () => {} },
    )
    assert.equal(prevWorker.terminated, true, 'previous model worker terminated on model switch')
    assert.equal(FakeWhisperWorker.instances.length, 2)
    assert.equal(FakeWhisperWorker.instances[1].init.files.modelId, 'tiny.en')
  })

  test('settings tab renders storage controls & notes, and disabling plugin cleans up completely', async () => {
    const tab = h.plugins.settingsTabs.find(t => t.pluginId === ID)
    const root = container()
    const disposeTab = tab.render(root)
    await until(() => find(root, n => n.className === 'whisper-state' && /Installed/.test(n.textContent)), 'installed storage text')
    assert.ok(find(root, n => n.className === 'whisper-note' && /do not include Dhivehi/.test(n.textContent)))
    assert.ok(button(root, 'Verify'))
    assert.ok(button(root, 'Delete all'))

    // Verify button checks checksums and notifies
    button(root, 'Verify').click()
    await until(() => h.plugins.toasts.some(t => /match their SHA-256/.test(t.message)), 'verify toast')

    // Changing Settings tab model & language updates defaultModel and applies when transcribe/prepare omit overrides
    const selects = []
    const collect = node => {
      if (node.tagName === 'select') selects.push(node)
      for (const child of node.children) collect(child)
    }
    collect(root)
    assert.equal(selects.length, 2)
    selects[0].choose('base')
    selects[1].choose('ar')
    await until(
      () => h.plugins.voiceProviders[0]?.defaultModel === 'base' && h.plugins.voiceProviders[0]?.defaultLanguage === 'ar',
      'provider defaultModel and defaultLanguage synced',
    )

    // prepare() without ctx.model uses settings.model ('base'), confirming download of Base
    const prepBase = h.plugins.voiceProviders[0].definition.prepare({ signal: new AbortController().signal, progress: () => {} })
    await until(() => h.plugins.activeConfirm, 'confirm dialog for base model')
    assert.match(h.plugins.activeConfirm.message, /Whisper Base/)
    h.plugins.activeConfirm.resolve(true)
    assert.equal(await prepBase, true)

    // transcribe() with omitted model/language honors settings.model ('base') and settings.language ('ar')
    const baseRes = await h.plugins.voiceProviders[0].definition.transcribe(
      { pcm: new Float32Array(16000), sampleRate: 16000, durationMs: 1000, toWav: () => new Uint8Array(0) },
      {},
      { signal: new AbortController().signal, progress: () => {}, emitInterim: () => {} },
    )
    assert.equal(baseRes.text, 'Hello from Whisper worker.')
    assert.equal(FakeWhisperWorker.instances.at(-1).init.files.modelId, 'base')
    assert.equal(FakeWhisperWorker.instances.at(-1).jobs.at(-1).language, 'ar')

    // Same-model concurrent resetEngine() + ensureEngine() disposes the superseded worker instead of leaking it
    const pendingInits = []
    FakeWhisperWorker.initGate = (worker, sendReady) => { pendingInits.push({ worker, sendReady }) }
    try {
      // Corrupt tiny.en encoder so Verify triggers resetEngine() while tiny worker #1 is initializing
      const tinyEnEnc = models.modelById('tiny.en').encoder
      const badBytes = Buffer.alloc(tinyEnEnc.size, 9)
      h.backend.data.global[ID].set(tinyEnEnc.path, badBytes)

      const t1 = h.plugins.voiceProviders[0].definition.transcribe(
        { pcm: new Float32Array(16000), sampleRate: 16000, durationMs: 1000, toWav: () => new Uint8Array(0) },
        { model: 'tiny', language: 'en' },
        { signal: new AbortController().signal, progress: () => {}, emitInterim: () => {} },
      )
      await until(() => pendingInits.length === 1, 'first tiny worker init started')
      const firstInit = pendingInits[0]

      // Trigger resetEngine() via Verify removing the damaged tiny.en file
      button(root, 'Verify').click()
      await until(() => !h.backend.data.global[ID].has(tinyEnEnc.path), 'verify removed damaged file and reset engine')

      // Start second transcribe for the SAME model ('tiny') before worker #1 finishes init
      const t2 = h.plugins.voiceProviders[0].definition.transcribe(
        { pcm: new Float32Array(16000), sampleRate: 16000, durationMs: 1000, toWav: () => new Uint8Array(0) },
        { model: 'tiny', language: 'en' },
        { signal: new AbortController().signal, progress: () => {}, emitInterim: () => {} },
      )
      await until(() => pendingInits.length === 2, 'second tiny worker init started')
      const secondInit = pendingInits[1]

      // Resolve superseded worker #1 first -> must be disposed and reject as cancelled
      firstInit.sendReady()
      await assert.rejects(t1, /Cancelled/)
      assert.equal(firstInit.worker.terminated, true, 'superseded same-model worker must be disposed')

      // Resolve worker #2 -> succeeds and remains alive
      secondInit.sendReady()
      const res2 = await t2
      assert.equal(res2.text, 'Hello from Whisper worker.')
      assert.equal(secondInit.worker.terminated, false, 'winning same-model worker remains active')
    } finally {
      FakeWhisperWorker.initGate = null
    }

    // Delete all while an in-flight download is running aborts and awaits download settlement before removeAll()
    const origNetFetch = h.backend.netFetch
    const timeline = []
    let releaseAbortedDownload
    let downloadCancelled = false
    h.backend.netFetch = async (url, init) => {
      if (url.endsWith('/net/cancel')) {
        downloadCancelled = true
        timeline.push('download-cancel-requested')
        setTimeout(() => {
          timeline.push('download-settled')
          releaseAbortedDownload?.()
        }, 20)
        return new Response('{"ok":true}')
      }
      if (url.endsWith('/edzet-plugin-io/net/download')) {
        await new Promise(resolve => { releaseAbortedDownload = resolve })
        return new Response(JSON.stringify({ type: 'error', message: 'cancelled' }) + '\n')
      }
      return origNetFetch(url, init)
    }
    const origDelete = h.backend.data.global[ID].delete.bind(h.backend.data.global[ID])
    h.backend.data.global[ID].delete = key => {
      if (!timeline.includes('removeAll-delete')) timeline.push('removeAll-delete')
      return origDelete(key)
    }
    try {
      await until(() => !button(root, 'Delete all').disabled, 'deleteAllBtn enabled')
      const bgPrep = h.plugins.voiceProviders[0].definition.prepare({
        signal: new AbortController().signal,
        model: 'small',
        progress: () => {},
      }).catch(() => undefined)
      await until(() => h.plugins.activeConfirm, 'confirm small prepare')
      h.plugins.activeConfirm.resolve(true)
      await until(() => typeof releaseAbortedDownload === 'function', 'bg prepare download in flight')

      button(root, 'Delete all').click()
      await until(() => h.plugins.activeConfirm, 'confirm delete all')
      h.plugins.activeConfirm.resolve(true)

      await until(() => h.backend.data.global[ID].size === 0, 'all plugin files deleted')
      await bgPrep
      assert.equal(downloadCancelled, true)
      assert.ok(
        timeline.indexOf('download-settled') !== -1 &&
        timeline.indexOf('removeAll-delete') !== -1 &&
        timeline.indexOf('download-settled') < timeline.indexOf('removeAll-delete'),
        'Delete all waited for aborted download to settle before removing files: ' + JSON.stringify(timeline),
      )
    } finally {
      h.backend.netFetch = origNetFetch
      h.backend.data.global[ID].delete = origDelete
    }

    // Deferred defaultModel/defaultLanguage re-registration flushes on voice:stop once idle
    let voiceState = { active: true, phase: 'listening', providerKey: 'whisper-voice:voice:whisper' }
    h.plugins.attachVoiceHost({
      getState: () => voiceState,
      abortPlugin() {},
      abortProvider() {},
    })
    const providerBefore = h.plugins.voiceProviders[0]
    selects[0].choose('small')
    selects[1].choose('fr')
    await turn()
    await turn()
    assert.equal(h.plugins.voiceProviders[0], providerBefore, 'whisper provider not re-registered mid-dictation')
    assert.equal(h.plugins.voiceProviders[0].defaultModel, 'base')
    assert.equal(h.plugins.voiceProviders[0].defaultLanguage, 'ar')

    voiceState = { active: false, phase: 'idle', providerKey: null }
    await h.hooks.doAction('voice:stop', {
      providerKey: 'whisper-voice:voice:whisper',
      pluginId: ID,
      providerId: 'whisper',
      durationMs: 400,
      reason: 'user',
    })
    assert.equal(h.plugins.voiceProviders[0].defaultModel, 'small')
    assert.equal(h.plugins.voiceProviders[0].defaultLanguage, 'fr')
    h.plugins.attachVoiceHost({
      getState: () => ({ active: false, phase: 'idle', providerKey: null }),
      abortPlugin() {},
      abortProvider() {},
    })

    disposeTab?.()

    // Disabling terminates the worker and unregisters provider + settings tab
    await h.use()
    assert.equal(h.plugins.voiceProviders.length, 0)
    assert.equal(h.plugins.settingsTabs.length, 0)
  })
})

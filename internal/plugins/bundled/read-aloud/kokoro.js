// Kokoro-82M v1.0 for Read Aloud: the files it downloads, its vocabulary,
// text to phonemes, and the ONNX call. Nothing here touches the page or the
// plugin API, so the page, the worker and the Node tests share it.
//
// The model's contract, checked against the ONNX file's own metadata:
//   input_ids  int64   [1, N]    phoneme ids, with the pad id 0 at both ends
//   style      float32 [1, 256]  one row of the voice table, picked by phoneme count
//   speed      float32 [1]
//   waveform   float32 [1, samples] at 24000 Hz
//
// Text normalisation and phoneme post-processing follow kokoro.js
// (https://github.com/hexgrad/kokoro, Apache-2.0).

export const SAMPLE_RATE = 24000
export const STYLE_DIM = 256
/** Rows of a voice table: one style per phoneme count, 0 to 509. */
export const STYLE_ROWS = 510
/** The model reads 512 ids: 510 phonemes between the two pads. */
export const MAX_PHONEMES = 510

const MODEL_REPO = 'https://huggingface.co/onnx-community/Kokoro-82M-v1.0-ONNX/resolve/1939ad2a8e416c0acfeecc08a694d14ef25f2231/'
const ORT = 'https://cdn.jsdelivr.net/npm/onnxruntime-web@1.31.1/dist/'

/**
 * Every file the engine needs, pinned to one upstream version by SHA-256.
 * `path` is where it lives in the plugin's own data (api.data, global scope).
 */
export const RUNTIME_FILES = [
  { id: 'ort', label: 'ONNX Runtime', path: 'runtime/ort-1.31.1.wasm.bundle.min.mjs', url: ORT + 'ort.wasm.bundle.min.mjs',
    size: 77024, sha256: '51bd7168175767324ab0acfcfc4ca94a096a3826e3ebac9ccc4f195eb865f8dd' },
  { id: 'wasm', label: 'ONNX Runtime WebAssembly', path: 'runtime/ort-1.31.1-wasm-simd-threaded.wasm', url: ORT + 'ort-wasm-simd-threaded.wasm',
    size: 14848852, sha256: '4b884c203b0fa48d057be3332c65513ff85aa3c5bddd6946acc0fab7ecda001d' },
  { id: 'phonemizer', label: 'English phonemizer', path: 'runtime/phonemizer-1.2.1.js',
    url: 'https://cdn.jsdelivr.net/npm/phonemizer@1.2.1/dist/phonemizer.js',
    size: 1322380, sha256: '193481f474f7c1ea81df3195d18b45df8ef7254dbdccb3f193d60215c4897bec' },
  { id: 'model', label: 'Kokoro-82M v1.0 (8-bit)', path: 'models/kokoro-82m-v1.0-q8.onnx', url: MODEL_REPO + 'onnx/model_quantized.onnx',
    size: 92361116, sha256: 'fbae9257e1e05ffc727e951ef9b9c98418e6d79f1c9b6b13bd59f5c9028a1478' },
]

const voice = (id, name, accent, sha256) => ({ id, name, accent, label: name + ' (' + accent + ')',
  path: 'voices/' + id + '.bin', url: MODEL_REPO + 'voices/' + id + '.bin', size: STYLE_ROWS * STYLE_DIM * 4, sha256 })

/** The voices offered. A voice file is a float32 table of shape [510, 1, 256]. */
export const VOICES = [
  voice('af_bella', 'Bella', 'US', 'f69d836209b78eb8c66e75e3cda491e26ea838a3674257e9d4e5703cbaf55c8b'),
  voice('af_heart', 'Heart', 'US', 'd583ccff3cdca2f7fae535cb998ac07e9fcb90f09737b9a41fa2734ec44a8f0b'),
  voice('af_sarah', 'Sarah', 'US', '4409fbc125afabacc615d94db5398d847006a737b0247d6892b7a9a0007a2f0a'),
  voice('am_adam', 'Adam', 'US', '162b035ed91cfc48b6046982184c645f72edcdd1b82843347f605d7bf7b15716'),
  voice('am_michael', 'Michael', 'US', '1d1f21dd8da39c30705cd4c75d039d265e9bc4a2a93ed09bc9e1b1225eb95ba1'),
  voice('bf_emma', 'Emma', 'UK', '669fe0647f9dd04fcab92f1439a40eeb4c8b4ab1f82e4996fe3d918ce4a63b73'),
  voice('bf_isabella', 'Isabella', 'UK', '3754352c4aaa46d17f27654ab7518d65b62ad6163a0f55a5f4330c2da2c4e94f'),
  voice('bm_george', 'George', 'UK', 'c4b235a4c1f2cd3b939fed08b899ce9385638b763f7b73a59616c4fc9bd6c9bc'),
  voice('bm_fable', 'Fable', 'UK', 'f889083196807b4adb15e9204252165f503b8d33d3982e681c52443c49d798f1'),
]
export const DEFAULT_VOICE = 'af_bella'
export const SPEEDS = [0.75, 1, 1.25, 1.5]

export const voiceById = id => VOICES.find(item => item.id === id) ?? VOICES.find(item => item.id === DEFAULT_VOICE)
/** A voice id starts with its accent: `a` is American, `b` is British. */
export const voiceLanguage = id => String(id).startsWith('b') ? 'b' : 'a'
export const clampSpeed = value => {
  const speed = Number(value)
  return Number.isFinite(speed) ? Math.min(1.5, Math.max(0.75, speed)) : 1
}

/** Kokoro's 114 phoneme symbols and their ids, from the model's tokenizer.json. Id 0 is the pad. */
export const VOCAB = Object.freeze({
  ";": 1, ":": 2, ",": 3, ".": 4, "!": 5, "?": 6, "—": 9, "…": 10, "\"": 11, "(": 12, ")": 13,
  "“": 14, "”": 15, " ": 16, "̃": 17, "ʣ": 18, "ʥ": 19, "ʦ": 20, "ʨ": 21,
  "ᵝ": 22, "ꭧ": 23, "A": 24, "I": 25, "O": 31, "Q": 33, "S": 35, "T": 36, "W": 39, "Y": 41, "ᵊ": 42,
  "a": 43, "b": 44, "c": 45, "d": 46, "e": 47, "f": 48, "h": 50, "i": 51, "j": 52, "k": 53, "l": 54, "m": 55,
  "n": 56, "o": 57, "p": 58, "q": 59, "r": 60, "s": 61, "t": 62, "u": 63, "v": 64, "w": 65, "x": 66, "y": 67,
  "z": 68, "ɑ": 69, "ɐ": 70, "ɒ": 71, "æ": 72, "β": 75, "ɔ": 76, "ɕ": 77,
  "ç": 78, "ɖ": 80, "ð": 81, "ʤ": 82, "ə": 83, "ɚ": 85, "ɛ": 86, "ɜ": 87,
  "ɟ": 90, "ɡ": 92, "ɥ": 99, "ɨ": 101, "ɪ": 102, "ʝ": 103, "ɯ": 110,
  "ɰ": 111, "ŋ": 112, "ɳ": 113, "ɲ": 114, "ɴ": 115, "ø": 116, "ɸ": 118,
  "θ": 119, "œ": 120, "ɹ": 123, "ɾ": 125, "ɻ": 126, "ʁ": 128, "ɽ": 129,
  "ʂ": 130, "ʃ": 131, "ʈ": 132, "ʧ": 133, "ʊ": 135, "ʋ": 136, "ʌ": 138,
  "ɣ": 139, "ɤ": 140, "χ": 142, "ʎ": 143, "ʒ": 147, "ʔ": 148, "ˈ": 156,
  "ˌ": 157, "ː": 158, "ʰ": 162, "ʲ": 164, "↓": 169, "→": 171, "↗": 172,
  "↘": 173, "ᵻ": 177,
})

/**
 * Phonemes to model ids: symbols outside the vocabulary are dropped, at most
 * 510 are kept, and the pad id 0 goes at both ends.
 */
export function tokenize(phonemes) {
  const ids = [0]
  for (const symbol of String(phonemes)) {
    const id = VOCAB[symbol]
    if (id === undefined) continue
    if (ids.length > MAX_PHONEMES) break
    ids.push(id)
  }
  ids.push(0)
  return ids
}

/** The style row of a voice table for a phoneme count (the ids without the two pads). */
export function styleVector(table, phonemeCount) {
  if (!(table instanceof Float32Array) || table.length !== STYLE_ROWS * STYLE_DIM) {
    throw new Error('The voice file is not a Kokoro voice (expected ' + STYLE_ROWS + ' rows of ' + STYLE_DIM + ' values).')
  }
  const row = Math.min(Math.max(Math.trunc(phonemeCount) || 0, 0), STYLE_ROWS - 1)
  return table.slice(row * STYLE_DIM, (row + 1) * STYLE_DIM)
}

// ---- Text to phonemes ----

function splitNumber(match) {
  if (match.includes('.')) return match
  if (match.includes(':')) {
    const [hours, minutes] = match.split(':').map(Number)
    if (minutes === 0) return hours + " o'clock"
    if (minutes < 10) return hours + ' oh ' + minutes
    return hours + ' ' + minutes
  }
  const year = parseInt(match.slice(0, 4), 10)
  if (year < 1100 || year % 1000 < 10) return match
  const left = match.slice(0, 2)
  const right = parseInt(match.slice(2, 4), 10)
  const suffix = match.endsWith('s') ? 's' : ''
  if (year % 1000 >= 100 && year % 1000 <= 999) {
    if (right === 0) return left + ' hundred' + suffix
    if (right < 10) return left + ' oh ' + right + suffix
  }
  return left + ' ' + right + suffix
}

function flipMoney(match) {
  const bill = match[0] === '$' ? 'dollar' : 'pound'
  const amount = match.slice(1)
  if (Number.isNaN(Number(amount))) return amount + ' ' + bill + 's'
  if (!match.includes('.')) return amount + ' ' + bill + (amount === '1' ? '' : 's')
  const [whole, fraction] = amount.split('.')
  const part = parseInt(fraction.padEnd(2, '0'), 10)
  const coins = match[0] === '$' ? (part === 1 ? 'cent' : 'cents') : part === 1 ? 'penny' : 'pence'
  return whole + ' ' + bill + (whole === '1' ? '' : 's') + ' and ' + part + ' ' + coins
}

function pointNumber(match) {
  const [whole, fraction] = match.split('.')
  return whole + ' point ' + fraction.split('').join(' ')
}

/** Spells out what eSpeak reads badly: quotes, titles, years, times, money and decimals. */
export function normalizeText(text) {
  return String(text)
    .replace(/[‘’]/g, "'")
    .replace(/«/g, '“')
    .replace(/»/g, '”')
    .replace(/[“”]/g, '"')
    .replace(/\(/g, '«')
    .replace(/\)/g, '»')
    .replace(/、/g, ', ')
    .replace(/。/g, '. ')
    .replace(/！/g, '! ')
    .replace(/，/g, ', ')
    .replace(/：/g, ': ')
    .replace(/；/g, '; ')
    .replace(/？/g, '? ')
    .replace(/[^\S \n]/g, ' ')
    .replace(/ {2,}/g, ' ')
    .replace(/(?<=\n) +(?=\n)/g, '')
    .replace(/\bD[Rr]\.(?= [A-Z])/g, 'Doctor')
    .replace(/\b(?:Mr\.|MR\.(?= [A-Z]))/g, 'Mister')
    .replace(/\b(?:Ms\.|MS\.(?= [A-Z]))/g, 'Miss')
    .replace(/\b(?:Mrs\.|MRS\.(?= [A-Z]))/g, 'Mrs')
    .replace(/\betc\.(?! [A-Z])/gi, 'etc')
    .replace(/\b(y)eah?\b/gi, "$1e'a")
    .replace(/\d*\.\d+|\b\d{4}s?\b|(?<!:)\b(?:[1-9]|1[0-2]):[0-5]\d\b(?!:)/g, splitNumber)
    .replace(/(?<=\d),(?=\d)/g, '')
    .replace(/[$£]\d+(?:\.\d+)?(?: hundred| thousand| (?:[bm]|tr)illion)*\b|[$£]\d+\.\d\d?\b/gi, flipMoney)
    .replace(/\d*\.\d+/g, pointNumber)
    .replace(/(?<=\d)-(?=\d)/g, ' to ')
    .replace(/(?<=\d)S/g, ' S')
    .replace(/(?<=[BCDFGHJ-NP-TV-Z])'?s\b/g, "'S")
    .replace(/(?<=X')S\b/g, 's')
    .replace(/(?:[A-Za-z]\.){2,} [a-z]/g, match => match.replace(/\./g, '-'))
    .replace(/(?<=[A-Z])\.(?=[A-Z])/gi, '-')
    .trim()
}

const PUNCTUATION = /(\s*[;:,.!?¡¿—…"«»“”(){}[\]]+\s*)+/g

/** Text cut at punctuation, which eSpeak would drop: the model wants it kept. */
function sections(text) {
  const parts = []
  let last = 0
  for (const match of text.matchAll(PUNCTUATION)) {
    if (last < match.index) parts.push({ punctuation: false, text: text.slice(last, match.index) })
    if (match[0].length) parts.push({ punctuation: true, text: match[0] })
    last = match.index + match[0].length
  }
  if (last < text.length) parts.push({ punctuation: false, text: text.slice(last) })
  return parts
}

/**
 * English text to the IPA string Kokoro was trained on. `espeak(text, language)`
 * is the phonemizer package's phonemize: it resolves to one IPA string per clause.
 * @param {(text: string, language: string) => Promise<string[]>} espeak
 * @param {'a' | 'b'} language American or British.
 */
export async function phonemize(espeak, text, language = 'a') {
  const voiceName = language === 'b' ? 'en' : 'en-us'
  let phonemes = ''
  for (const part of sections(normalizeText(text))) {
    phonemes += part.punctuation ? part.text : (await espeak(part.text, voiceName)).join(' ')
  }
  let processed = phonemes
    .replace(/kəkˈoːɹoʊ/g, 'kˈoʊkəɹoʊ')
    .replace(/kəkˈɔːɹəʊ/g, 'kˈəʊkəɹəʊ')
    .replace(/ʲ/g, 'j')
    .replace(/r/g, 'ɹ')
    .replace(/x/g, 'k')
    .replace(/ɬ/g, 'l')
    .replace(/(?<=[a-zɹː])(?=hˈʌndɹɪd)/g, ' ')
    .replace(/ z(?=[;:,.!?¡¿—…"«»“” ]|$)/g, 'z')
  if (language !== 'b') processed = processed.replace(/(?<=nˈaɪn)ti(?!ː)/g, 'di')
  return processed.trim()
}

// ---- The engine ----

/**
 * One synthesis call over a loaded ONNX session.
 * @param {{ ort: any, session: any, espeak: (text: string, language: string) => Promise<string[]> }} runtime
 * @returns {(job: { text: string, language?: 'a' | 'b', style: Float32Array, speed?: number }) => Promise<{ samples: Float32Array, phonemes: string }>}
 */
export function createSynthesizer({ ort, session, espeak }) {
  return async function synthesize({ text, language = 'a', style, speed = 1 }) {
    const phonemes = await phonemize(espeak, text, language)
    const ids = tokenize(phonemes)
    // Nothing the model can say, such as a line of symbols.
    if (ids.length <= 2) return { samples: new Float32Array(0), phonemes }
    const feeds = {
      input_ids: new ort.Tensor('int64', BigInt64Array.from(ids, id => BigInt(id)), [1, ids.length]),
      style: new ort.Tensor('float32', styleVector(style, ids.length - 2), [1, STYLE_DIM]),
      speed: new ort.Tensor('float32', Float32Array.of(clampSpeed(speed)), [1]),
    }
    const { waveform } = await session.run(feeds)
    if (!waveform?.data) throw new Error('Kokoro returned no audio.')
    return { samples: waveform.data instanceof Float32Array ? waveform.data : Float32Array.from(waveform.data), phonemes }
  }
}

/** Imports an ES module held in memory. The page's CSP allows blob: scripts, and nothing is evaluated as a string. */
async function importBytes(bytes) {
  const url = URL.createObjectURL(new Blob([bytes], { type: 'text/javascript' }))
  try {
    return await import(/* @vite-ignore */ url)
  } finally {
    URL.revokeObjectURL(url)
  }
}

/**
 * Starts ONNX Runtime Web and the phonemizer from the downloaded files and
 * loads the model. One thread, so no SharedArrayBuffer and no cross-origin
 * isolation is needed, and the WebAssembly binary is handed over directly, so
 * the runtime fetches nothing.
 * @param {{ ort: ArrayBuffer, wasm: ArrayBuffer, phonemizer: ArrayBuffer, model: ArrayBuffer }} files
 */
export async function loadRuntime(files) {
  const ort = await importBytes(files.ort)
  ort.env.wasm.numThreads = 1
  ort.env.wasm.proxy = false
  ort.env.wasm.wasmBinary = files.wasm
  const session = await ort.InferenceSession.create(new Uint8Array(files.model), { executionProviders: ['wasm'] })
  for (const name of ['input_ids', 'style', 'speed']) {
    if (!session.inputNames.includes(name)) throw new Error('The model file is not Kokoro v1.0 (no "' + name + '" input).')
  }
  const phonemizer = await importBytes(files.phonemizer)
  return createSynthesizer({ ort, session, espeak: phonemizer.phonemize })
}

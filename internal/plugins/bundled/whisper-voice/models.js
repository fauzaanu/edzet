// Pinned upstream files, model metadata and Whisper language token tables for
// Whisper Voice. Pure data + helpers with zero DOM or plugin API dependencies
// so the worker, the page and Node tests share this module directly.

const ORT = 'https://cdn.jsdelivr.net/npm/onnxruntime-web@1.31.1/dist/'
const HF = 'https://huggingface.co/onnx-community/'

/** Shared ONNX Runtime Web files (single-threaded WASM SIMD, no SharedArrayBuffer). */
export const RUNTIME_FILES = Object.freeze([
  Object.freeze({
    id: 'ort',
    label: 'ONNX Runtime',
    path: 'runtime/ort-1.31.1.wasm.bundle.min.mjs',
    url: ORT + 'ort.wasm.bundle.min.mjs',
    size: 77024,
    sha256: '51bd7168175767324ab0acfcfc4ca94a096a3826e3ebac9ccc4f195eb865f8dd',
  }),
  Object.freeze({
    id: 'wasm',
    label: 'ONNX Runtime WebAssembly',
    path: 'runtime/ort-1.31.1-wasm-simd-threaded.wasm',
    url: ORT + 'ort-wasm-simd-threaded.wasm',
    size: 14848852,
    sha256: '4b884c203b0fa48d057be3332c65513ff85aa3c5bddd6946acc0fab7ecda001d',
  }),
])

/** Shared Whisper GPT-2 byte-level BPE tokenizers (multilingual + English-only). */
export const TOKENIZERS = Object.freeze({
  'tok-multi': Object.freeze({
    id: 'tok-multi',
    label: 'Whisper multilingual tokenizer',
    path: 'tokenizers/whisper-multilingual-tokenizer.json',
    url: HF + 'whisper-tiny/resolve/ff4177021cc41f7db950912b73ea4fdf7d01d8e7/tokenizer.json',
    size: 2480466,
    sha256: '27fc476bfe7f17299480be2273fc0608e4d5a99aba2ab5dec5374b4482d1a566',
  }),
  'tok-en': Object.freeze({
    id: 'tok-en',
    label: 'Whisper English tokenizer',
    path: 'tokenizers/whisper-en-tokenizer.json',
    url: HF + 'whisper-tiny.en/resolve/794207fec2761281fe63a23a94b7e9f53a4efbc1/tokenizer.json',
    size: 2405679,
    sha256: '5eb60cec1e77aeeb6869a2bb5a8e01a84c3fe5d072d75369343021fe6f5310d0',
  }),
})

export const DEFAULT_MODEL = 'tiny'

/** Pinned quantized Whisper ONNX checkpoints (all share 80 Mel bins, 3000 frames, head_dim 64). */
export const MODELS = Object.freeze([
  Object.freeze({
    id: 'tiny',
    label: 'Whisper Tiny',
    description: 'Multilingual, fastest (99 languages, ~58 MB first download)',
    sizeLabel: '~41 MB',
    multilingual: true,
    tokenizerId: 'tok-multi',
    commit: 'ff4177021cc41f7db950912b73ea4fdf7d01d8e7',
    dModel: 384,
    decoderLayers: 4,
    decoderHeads: 6,
    headDim: 64,
    vocabSize: 51865,
    encoder: Object.freeze({
      id: 'tiny-encoder',
      label: 'Whisper Tiny encoder',
      path: 'models/whisper-tiny-encoder-q8.onnx',
      url: HF + 'whisper-tiny/resolve/ff4177021cc41f7db950912b73ea4fdf7d01d8e7/onnx/encoder_model_quantized.onnx',
      size: 10124990,
      sha256: '2af4a414ca47aa30f61246017e5fe82b0a8d229281d1255ba666a2a7f6b84d19',
    }),
    decoder: Object.freeze({
      id: 'tiny-decoder',
      label: 'Whisper Tiny decoder',
      path: 'models/whisper-tiny-decoder-merged-q8.onnx',
      url: HF + 'whisper-tiny/resolve/ff4177021cc41f7db950912b73ea4fdf7d01d8e7/onnx/decoder_model_merged_quantized.onnx',
      size: 30719241,
      sha256: '25e807a962b6349356d0ea5d0dfe530b7e5bf0e2a484aeca0359d03143faddd3',
    }),
  }),
  Object.freeze({
    id: 'tiny.en',
    label: 'Whisper Tiny (English)',
    description: 'English-only, fastest (~58 MB first download)',
    sizeLabel: '~41 MB',
    multilingual: false,
    tokenizerId: 'tok-en',
    commit: '794207fec2761281fe63a23a94b7e9f53a4efbc1',
    dModel: 384,
    decoderLayers: 4,
    decoderHeads: 6,
    headDim: 64,
    vocabSize: 51864,
    encoder: Object.freeze({
      id: 'tiny-en-encoder',
      label: 'Whisper Tiny (EN) encoder',
      path: 'models/whisper-tiny-en-encoder-q8.onnx',
      url: HF + 'whisper-tiny.en/resolve/794207fec2761281fe63a23a94b7e9f53a4efbc1/onnx/encoder_model_quantized.onnx',
      size: 10124993,
      sha256: 'e93ec822f16a8fd264e7de972ad17d615ea7334b75a52d54c50c2e18dd503a25',
    }),
    decoder: Object.freeze({
      id: 'tiny-en-decoder',
      label: 'Whisper Tiny (EN) decoder',
      path: 'models/whisper-tiny-en-decoder-merged-q8.onnx',
      url: HF + 'whisper-tiny.en/resolve/794207fec2761281fe63a23a94b7e9f53a4efbc1/onnx/decoder_model_merged_quantized.onnx',
      size: 30718858,
      sha256: 'c0592d0749413c960569e1c7fb806b060d5d18f3ebad4a95cbf9a77dc6e9be52',
    }),
  }),
  Object.freeze({
    id: 'base',
    label: 'Whisper Base',
    description: 'Multilingual, balanced accuracy (~94 MB first download)',
    sizeLabel: '~77 MB',
    multilingual: true,
    tokenizerId: 'tok-multi',
    commit: '27a07b4b52b3a4c5886134bb4320e93e1a4bbc7c',
    dModel: 512,
    decoderLayers: 6,
    decoderHeads: 8,
    headDim: 64,
    vocabSize: 51865,
    encoder: Object.freeze({
      id: 'base-encoder',
      label: 'Whisper Base encoder',
      path: 'models/whisper-base-encoder-q8.onnx',
      url: HF + 'whisper-base/resolve/27a07b4b52b3a4c5886134bb4320e93e1a4bbc7c/onnx/encoder_model_quantized.onnx',
      size: 23201314,
      sha256: '5862993336bf33acd23736071aae2b32261d3b1b2f37780194460d4ef974dd46',
    }),
    decoder: Object.freeze({
      id: 'base-decoder',
      label: 'Whisper Base decoder',
      path: 'models/whisper-base-decoder-merged-q8.onnx',
      url: HF + 'whisper-base/resolve/27a07b4b52b3a4c5886134bb4320e93e1a4bbc7c/onnx/decoder_model_merged_quantized.onnx',
      size: 53693315,
      sha256: 'fa3ef9902734ce5ae6f9ef2bdb2ba9a6c4b5785b09f4f420ce036573dc9d090b',
    }),
  }),
  Object.freeze({
    id: 'small',
    label: 'Whisper Small',
    description: 'Multilingual, best accuracy (~267 MB first download)',
    sizeLabel: '~249 MB',
    multilingual: true,
    tokenizerId: 'tok-multi',
    commit: '36050c46d777d46dc4b5f43f6d90574fc38f8732',
    dModel: 768,
    decoderLayers: 12,
    decoderHeads: 12,
    headDim: 64,
    vocabSize: 51865,
    encoder: Object.freeze({
      id: 'small-encoder',
      label: 'Whisper Small encoder',
      path: 'models/whisper-small-encoder-q8.onnx',
      url: HF + 'whisper-small/resolve/36050c46d777d46dc4b5f43f6d90574fc38f8732/onnx/encoder_model_quantized.onnx',
      size: 92326160,
      sha256: 'a43a83f3c5361cd591cfa7c36f14b43cf7cb22f47a415cc14a8d557be800fa92',
    }),
    decoder: Object.freeze({
      id: 'small-decoder',
      label: 'Whisper Small decoder',
      path: 'models/whisper-small-decoder-merged-q8.onnx',
      url: HF + 'whisper-small/resolve/36050c46d777d46dc4b5f43f6d90574fc38f8732/onnx/decoder_model_merged_quantized.onnx',
      size: 156750845,
      sha256: 'ec07c3cbb64172c39791e26ee870a65ac22b458c36722bfe2776b3dbf741e0c9',
    }),
  }),
])

export const modelById = id => MODELS.find(model => model.id === id) ?? MODELS[0]
export const tokenizerForModel = model => TOKENIZERS[modelById(model?.id ?? model).tokenizerId]

/** All files required to run `modelId` locally (runtime + tokenizer + encoder + decoder). */
export function filesForModel(modelId) {
  const model = modelById(modelId)
  return [...RUNTIME_FILES, TOKENIZERS[model.tokenizerId], model.encoder, model.decoder]
}

/** Every unique pinned file across runtime, tokenizers and all 4 models. */
export const ALL_PINNED_FILES = Object.freeze([
  ...RUNTIME_FILES,
  TOKENIZERS['tok-multi'],
  TOKENIZERS['tok-en'],
  ...MODELS.flatMap(model => [model.encoder, model.decoder]),
])

/**
 * Exact 99 OpenAI Whisper multilingual language codes in token-ID order
 * (50259 = `<|en|>` through 50357 = `<|su|>`), matching `generation_config.json`.
 */
export const WHISPER_LANG_ORDER = Object.freeze([
  'en', 'zh', 'de', 'es', 'ru', 'ko', 'fr', 'ja', 'pt', 'tr',
  'pl', 'ca', 'nl', 'ar', 'sv', 'it', 'id', 'hi', 'fi', 'vi',
  'he', 'uk', 'el', 'ms', 'cs', 'ro', 'da', 'hu', 'ta', 'no',
  'th', 'ur', 'hr', 'bg', 'lt', 'la', 'mi', 'ml', 'cy', 'sk',
  'te', 'fa', 'lv', 'bn', 'sr', 'az', 'sl', 'kn', 'et', 'mk',
  'br', 'eu', 'is', 'hy', 'ne', 'mn', 'bs', 'kk', 'sq', 'sw',
  'gl', 'mr', 'pa', 'si', 'km', 'sn', 'yo', 'so', 'af', 'oc',
  'ka', 'be', 'tg', 'sd', 'gu', 'am', 'yi', 'lo', 'uz', 'fo',
  'ht', 'ps', 'tk', 'nn', 'mt', 'sa', 'lb', 'my', 'bo', 'tl',
  'mg', 'as', 'tt', 'haw', 'ln', 'ha', 'ba', 'jw', 'su',
])

export const LANG_TOKEN_START = 50259
export const LANG_TOKEN_END = LANG_TOKEN_START + WHISPER_LANG_ORDER.length - 1 // 50357

export const LANGUAGE_TO_TOKEN = Object.freeze(
  Object.fromEntries(WHISPER_LANG_ORDER.map((code, index) => [code, LANG_TOKEN_START + index])),
)

export const TOKEN_TO_LANGUAGE = Object.freeze(
  Object.fromEntries(WHISPER_LANG_ORDER.map((code, index) => [LANG_TOKEN_START + index, code])),
)

const LANGUAGE_LABELS = Object.freeze({
  en: 'English', zh: 'Chinese', de: 'German', es: 'Spanish', ru: 'Russian',
  ko: 'Korean', fr: 'French', ja: 'Japanese', pt: 'Portuguese', tr: 'Turkish',
  pl: 'Polish', ca: 'Catalan', nl: 'Dutch', ar: 'Arabic', sv: 'Swedish',
  it: 'Italian', id: 'Indonesian', hi: 'Hindi', fi: 'Finnish', vi: 'Vietnamese',
  he: 'Hebrew', uk: 'Ukrainian', el: 'Greek', ms: 'Malay', cs: 'Czech',
  ro: 'Romanian', da: 'Danish', hu: 'Hungarian', ta: 'Tamil', no: 'Norwegian',
  th: 'Thai', ur: 'Urdu', hr: 'Croatian', bg: 'Bulgarian', lt: 'Lithuanian',
  la: 'Latin', mi: 'Maori', ml: 'Malayalam', cy: 'Welsh', sk: 'Slovak',
  te: 'Telugu', fa: 'Persian', lv: 'Latvian', bn: 'Bengali', sr: 'Serbian',
  az: 'Azerbaijani', sl: 'Slovenian', kn: 'Kannada', et: 'Estonian', mk: 'Macedonian',
  br: 'Breton', eu: 'Basque', is: 'Icelandic', hy: 'Armenian', ne: 'Nepali',
  mn: 'Mongolian', bs: 'Bosnian', kk: 'Kazakh', sq: 'Albanian', sw: 'Swahili',
  gl: 'Galician', mr: 'Marathi', pa: 'Punjabi', si: 'Sinhala', km: 'Khmer',
  sn: 'Shona', yo: 'Yoruba', so: 'Somali', af: 'Afrikaans', oc: 'Occitan',
  ka: 'Georgian', be: 'Belarusian', tg: 'Tajik', sd: 'Sindhi', gu: 'Gujarati',
  am: 'Amharic', yi: 'Yiddish', lo: 'Lao', uz: 'Uzbek', fo: 'Faroese',
  ht: 'Haitian Creole', ps: 'Pashto', tk: 'Turkmen', nn: 'Nynorsk', mt: 'Maltese',
  sa: 'Sanskrit', lb: 'Luxembourgish', my: 'Myanmar', bo: 'Tibetan', tl: 'Tagalog',
  mg: 'Malagasy', as: 'Assamese', tt: 'Tatar', haw: 'Hawaiian', ln: 'Lingala',
  ha: 'Hausa', ba: 'Bashkir', jw: 'Javanese', su: 'Sundanese',
})

const FEATURED_LANGS = ['en', 'ar', 'ur', 'hi', 'si', 'fr', 'de', 'es', 'ja', 'zh']

/** Ordered UI language choices: Auto-detect, common regional/world languages, then remaining Whisper languages. */
export const UI_LANGUAGES = Object.freeze([
  Object.freeze({ code: 'auto', label: 'Auto-detect' }),
  ...FEATURED_LANGS.map(code => Object.freeze({ code, label: LANGUAGE_LABELS[code] })),
  ...WHISPER_LANG_ORDER
    .filter(code => !FEATURED_LANGS.includes(code))
    .sort((a, b) => LANGUAGE_LABELS[a].localeCompare(LANGUAGE_LABELS[b]))
    .map(code => Object.freeze({ code, label: LANGUAGE_LABELS[code] })),
])

/** Special Whisper token IDs for multilingual and English-only checkpoints. */
export function specialTokens(multilingual) {
  if (multilingual) {
    return {
      eot: 50257,
      sot: 50258,
      translate: 50358,
      transcribe: 50359,
      noSpeech: 50362,
      noTimestamps: 50363,
      timestampBegin: 50364,
      beginSuppress: [220, 50257],
    }
  }
  return {
    eot: 50256,
    sot: 50257,
    translate: 50357,
    transcribe: 50358,
    noSpeech: 50361,
    noTimestamps: 50362,
    timestampBegin: 50363,
    beginSuppress: [220, 50256],
  }
}

/** Normalizes a user language option (`"en-US"` -> `"en"`, `"auto"` -> `"auto"`). */
export function normalizeLanguage(code) {
  if (!code || typeof code !== 'string') return 'auto'
  const clean = code.trim().toLowerCase()
  if (clean === 'auto') return 'auto'
  if (LANGUAGE_TO_TOKEN[clean] !== undefined) return clean
  const base = clean.split('-')[0]
  return LANGUAGE_TO_TOKEN[base] !== undefined ? base : 'auto'
}

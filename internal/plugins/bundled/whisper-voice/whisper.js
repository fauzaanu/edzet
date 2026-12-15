// ONNX Runtime Web loader & autoregressive KV-cached Whisper decoder.
// Runs single-threaded WASM SIMD (numThreads = 1, proxy = false, wasmBinary)
// with zero SharedArrayBuffer and zero network fetches inside the runtime.
import {
  CHUNK_SAMPLES,
  NB_MAX_FRAMES,
  N_MELS,
  SAMPLE_RATE,
  chunkAudio,
  extractLogMelFeatures,
  mergeChunkTranscripts,
} from './mel.js'
import {
  LANG_TOKEN_END,
  LANG_TOKEN_START,
  LANGUAGE_TO_TOKEN,
  TOKEN_TO_LANGUAGE,
  modelById,
  normalizeLanguage,
  specialTokens,
} from './models.js'
import { createWhisperTokenizer } from './tokenizer.js'

export const MAX_TOKENS_PER_CHUNK = 224

const abortedError = () => new DOMException('Transcription cancelled.', 'AbortError')
const disposeTensor = tensor => {
  try {
    tensor?.dispose?.()
  } catch {
    // Ignore already-disposed tensors.
  }
}

/** Imports an ES module held in memory. CSP allows blob: scripts; URL is always revoked. */
async function importBytes(bytes) {
  const url = URL.createObjectURL(new Blob([bytes], { type: 'text/javascript' }))
  try {
    return await import(/* @vite-ignore */ url)
  } finally {
    URL.revokeObjectURL(url)
  }
}

/**
 * Checks whether the tail of `tokens` is stuck in a repeating loop
 * (1-token repeat >= 6x or 2..8-token n-gram repeating >= 3x consecutively).
 */
export function detectRepetitionLoop(tokens) {
  const len = tokens.length
  if (len >= 6) {
    const last = tokens[len - 1]
    let same = true
    for (let i = len - 6; i < len - 1; i++) {
      if (tokens[i] !== last) {
        same = false
        break
      }
    }
    if (same) return { repeated: true, trimTo: len - 5 }
  }
  const maxN = Math.min(8, Math.floor(len / 3))
  for (let n = 2; n <= maxN; n++) {
    let repeated = true
    for (let i = 0; i < n; i++) {
      const a = tokens[len - n + i]
      const b = tokens[len - 2 * n + i]
      const c = tokens[len - 3 * n + i]
      if (a !== b || b !== c) {
        repeated = false
        break
      }
    }
    if (repeated) return { repeated: true, trimTo: len - 2 * n }
  }
  return { repeated: false, trimTo: len }
}

function lastStepLogits(logitsTensor) {
  const dims = logitsTensor?.dims ?? []
  const data = logitsTensor?.data
  if (!data || dims.length < 2) throw new Error('Whisper decoder returned invalid logits.')
  const vocabSize = dims[dims.length - 1]
  const seqLen = dims[dims.length - 2]
  const offset = (seqLen - 1) * vocabSize
  return { data, offset, vocabSize }
}

function pickNextToken(logitsData, offset, vocabSize, tokens, isFirstStep) {
  const suppressStart = tokens.sot
  const suppressEnd = vocabSize
  const beginSet = isFirstStep ? new Set(tokens.beginSuppress) : null
  let bestId = -1
  let bestScore = -Infinity
  for (let id = 0; id < vocabSize; id++) {
    if (id >= suppressStart && id < suppressEnd) continue
    if (beginSet?.has(id)) continue
    const score = logitsData[offset + id]
    if (score > bestScore) {
      bestScore = score
      bestId = id
    }
  }
  return bestId
}

/**
 * Builds a Whisper transcriber over loaded ONNX encoder & merged decoder sessions.
 * Exposed separately from `loadRuntime` so Node tests can inject mock ONNX sessions.
 */
export function createTranscriber({ ort, encoderSession, decoderSession, tokenizer, model }) {
  const spec = modelById(model?.id ?? model)
  const tokens = specialTokens(spec.multilingual)
  const decoderInputs = Array.isArray(decoderSession.inputNames) ? decoderSession.inputNames : []
  const hasEncoderHidden = decoderInputs.includes('encoder_hidden_states')
  const hasUseCache = decoderInputs.includes('use_cache_branch')
  const pastInputNames = decoderInputs.filter(name => name.startsWith('past_key_values.'))

  const makeEmptyPast = () => {
    const empty = {}
    for (const name of pastInputNames) {
      empty[name] = new ort.Tensor('float32', new Float32Array(0), [1, spec.decoderHeads, 0, spec.headDim])
    }
    return empty
  }

  async function detectLanguage(encoderHidden, signal) {
    if (signal?.aborted) throw abortedError()
    const inputIds = new ort.Tensor('int64', BigInt64Array.of(BigInt(tokens.sot)), [1, 1])
    const useCache = hasUseCache ? new ort.Tensor('bool', [false], [1]) : null
    const emptyPast = makeEmptyPast()
    const feeds = { input_ids: inputIds }
    if (hasEncoderHidden) feeds.encoder_hidden_states = encoderHidden
    if (useCache) feeds.use_cache_branch = useCache
    Object.assign(feeds, emptyPast)

    let outputs = null
    try {
      outputs = await decoderSession.run(feeds)
      const { data, offset, vocabSize } = lastStepLogits(outputs.logits)
      const end = Math.min(LANG_TOKEN_END, vocabSize - 1)
      let bestId = LANG_TOKEN_START
      let bestScore = -Infinity
      for (let id = LANG_TOKEN_START; id <= end; id++) {
        const score = data[offset + id]
        if (score > bestScore) {
          bestScore = score
          bestId = id
        }
      }
      return { langToken: bestId, language: TOKEN_TO_LANGUAGE[bestId] ?? 'en' }
    } finally {
      disposeTensor(inputIds)
      disposeTensor(useCache)
      for (const tensor of Object.values(emptyPast)) disposeTensor(tensor)
      if (outputs) {
        for (const tensor of Object.values(outputs)) disposeTensor(tensor)
      }
    }
  }

  async function decodeChunk(pcmChunk, { language = 'auto', signal } = {}) {
    if (signal?.aborted) throw abortedError()
    const features = extractLogMelFeatures(pcmChunk)
    if (signal?.aborted) throw abortedError()

    const inputFeatures = new ort.Tensor('float32', features, [1, N_MELS, NB_MAX_FRAMES])
    let encOutputs = null
    let encoderHidden = null
    try {
      encOutputs = await encoderSession.run({ input_features: inputFeatures })
      encoderHidden = encOutputs.last_hidden_state ?? Object.values(encOutputs)[0]
      if (!encoderHidden) throw new Error('Whisper encoder returned no hidden states.')
    } finally {
      disposeTensor(inputFeatures)
      if (encOutputs) {
        for (const tensor of Object.values(encOutputs)) {
          if (tensor !== encoderHidden) disposeTensor(tensor)
        }
      }
    }

    const pastCache = new Map()
    try {
      let prompt
      let detectedLanguage
      if (!spec.multilingual) {
        prompt = [tokens.sot, tokens.noTimestamps]
        detectedLanguage = 'en'
      } else {
        const requested = normalizeLanguage(language)
        if (requested !== 'auto' && LANGUAGE_TO_TOKEN[requested] !== undefined) {
          prompt = [tokens.sot, LANGUAGE_TO_TOKEN[requested], tokens.transcribe, tokens.noTimestamps]
          detectedLanguage = requested
        } else {
          const detected = await detectLanguage(encoderHidden, signal)
          prompt = [tokens.sot, detected.langToken, tokens.transcribe, tokens.noTimestamps]
          detectedLanguage = detected.language
        }
      }

      const generated = []
      let lastToken = prompt[prompt.length - 1]

      for (let step = 0; step < MAX_TOKENS_PER_CHUNK; step++) {
        if (signal?.aborted) throw abortedError()
        const useCache = step > 0 && hasUseCache
        const stepIds = step === 0
          ? BigInt64Array.from(prompt, id => BigInt(id))
          : BigInt64Array.of(BigInt(lastToken))
        const inputIds = new ort.Tensor('int64', stepIds, [1, stepIds.length])
        const useCacheTensor = hasUseCache ? new ort.Tensor('bool', [useCache], [1]) : null
        const tempPast = step === 0 ? makeEmptyPast() : null

        const feeds = { input_ids: inputIds }
        if (hasEncoderHidden) feeds.encoder_hidden_states = encoderHidden
        if (useCacheTensor) feeds.use_cache_branch = useCacheTensor
        if (step === 0) {
          Object.assign(feeds, tempPast)
        } else {
          for (const name of pastInputNames) {
            const cached = pastCache.get(name)
            if (cached) feeds[name] = cached
          }
        }

        let decOutputs = null
        let nextToken = -1
        try {
          decOutputs = await decoderSession.run(feeds)
          const { data, offset, vocabSize } = lastStepLogits(decOutputs.logits)
          nextToken = pickNextToken(data, offset, vocabSize, tokens, step === 0)

          const keep = new Set()
          for (const pastName of pastInputNames) {
            const presentName = pastName.replace(/^past_key_values\./, 'present.')
            const nextTensor = decOutputs[presentName]
            const isEncoderKV = pastName.includes('.encoder.')
            if (step === 0) {
              if (nextTensor) {
                pastCache.set(pastName, nextTensor)
                keep.add(nextTensor)
              }
            } else if (isEncoderKV) {
              const existing = pastCache.get(pastName)
              if (existing) keep.add(existing)
            } else if (nextTensor) {
              const prev = pastCache.get(pastName)
              if (prev && prev !== nextTensor) disposeTensor(prev)
              pastCache.set(pastName, nextTensor)
              keep.add(nextTensor)
            }
          }
          for (const tensor of Object.values(decOutputs)) {
            if (!keep.has(tensor)) disposeTensor(tensor)
          }
        } catch (cause) {
          if (decOutputs) {
            const kept = new Set(pastCache.values())
            for (const tensor of Object.values(decOutputs)) {
              if (!kept.has(tensor)) disposeTensor(tensor)
            }
          }
          throw cause
        } finally {
          disposeTensor(inputIds)
          disposeTensor(useCacheTensor)
          if (tempPast) {
            for (const tensor of Object.values(tempPast)) disposeTensor(tensor)
          }
        }

        if (nextToken === tokens.eot || nextToken < 0) break
        generated.push(nextToken)
        lastToken = nextToken

        const loop = detectRepetitionLoop(generated)
        if (loop.repeated) {
          generated.length = loop.trimTo
          break
        }
      }

      return { text: tokenizer.decode(generated), language: detectedLanguage }
    } finally {
      for (const tensor of pastCache.values()) disposeTensor(tensor)
      pastCache.clear()
      disposeTensor(encoderHidden)
    }
  }

  return {
    modelId: spec.id,
    async transcribe({ pcm, language = 'auto' }, { signal, progress, onChunk } = {}) {
      if (signal?.aborted) throw abortedError()
      const samples = pcm instanceof Float32Array ? pcm : Float32Array.from(pcm ?? [])
      const chunks = chunkAudio(samples, CHUNK_SAMPLES)
      if (!chunks.length) {
        return { text: '', language: spec.multilingual ? undefined : 'en', segments: [] }
      }
      const parts = []
      const segments = []
      let resolvedLanguage = spec.multilingual ? undefined : 'en'
      for (let i = 0; i < chunks.length; i++) {
        if (signal?.aborted) throw abortedError()
        const chunk = chunks[i]
        progress?.(
          chunks.length > 1 ? `Transcribing chunk ${i + 1} of ${chunks.length}…` : 'Transcribing…',
          i / chunks.length,
        )
        const out = await decodeChunk(chunk.samples, {
          language: resolvedLanguage && language === 'auto' ? resolvedLanguage : language,
          signal,
        })
        if (signal?.aborted) throw abortedError()
        if (!resolvedLanguage && out.language) resolvedLanguage = out.language
        if (out.text) {
          parts.push(out.text)
          segments.push({
            start: Number((chunk.startSample / SAMPLE_RATE).toFixed(2)),
            end: Number((chunk.endSample / SAMPLE_RATE).toFixed(2)),
            text: out.text,
          })
          onChunk?.(mergeChunkTranscripts(parts))
        }
      }
      progress?.('Done', 1)
      return {
        text: mergeChunkTranscripts(parts),
        language: resolvedLanguage,
        segments,
      }
    },
    async dispose() {
      try { await encoderSession?.release?.() } catch { /* ignore */ }
      try { await decoderSession?.release?.() } catch { /* ignore */ }
    },
  }
}

/**
 * Loads ONNX Runtime Web (single-threaded WASM SIMD) and creates Whisper
 * encoder + merged decoder sessions from verified in-memory ArrayBuffers.
 */
export async function loadRuntime(files) {
  const ort = await importBytes(files.ort)
  ort.env.wasm.numThreads = 1
  ort.env.wasm.proxy = false
  ort.env.wasm.wasmBinary = files.wasm

  const encoderSession = await ort.InferenceSession.create(new Uint8Array(files.encoder), {
    executionProviders: ['wasm'],
  })
  if (!encoderSession.inputNames.includes('input_features')) {
    await encoderSession.release?.().catch(() => undefined)
    throw new Error('The encoder file is not a Whisper ONNX encoder (missing "input_features").')
  }

  let decoderSession
  try {
    decoderSession = await ort.InferenceSession.create(new Uint8Array(files.decoder), {
      executionProviders: ['wasm'],
    })
  } catch (cause) {
    await encoderSession.release?.().catch(() => undefined)
    throw cause
  }
  if (!decoderSession.inputNames.includes('input_ids')) {
    await encoderSession.release?.().catch(() => undefined)
    await decoderSession.release?.().catch(() => undefined)
    throw new Error('The decoder file is not a Whisper ONNX decoder (missing "input_ids").')
  }

  const tokenizer = createWhisperTokenizer(files.tokenizer)
  return createTranscriber({
    ort,
    encoderSession,
    decoderSession,
    tokenizer,
    model: modelById(files.modelId),
  })
}

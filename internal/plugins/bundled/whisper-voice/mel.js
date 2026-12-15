// Pure-JS Whisper feature extractor:
// - Periodic Hann window (n_fft = 400, hop_length = 160, sampling_rate = 16000)
// - Reflect padding (200 samples on each side)
// - Exact 400-point real DFT via Bluestein's algorithm (1024-point radix-2 FFT)
// - Slaney-normalized 80-bin Mel filterbank (0..8000 Hz)
// - log10 clamping [max - 8, max] and (x + 4) / 4 normalization -> [1, 80, 3000]
// - 30 s audio chunking (28 s stride, 2 s overlap) and boundary word deduplication

export const SAMPLE_RATE = 16000
export const N_FFT = 400
export const HOP_LENGTH = 160
export const N_MELS = 80
export const NB_MAX_FRAMES = 3000
export const CHUNK_SAMPLES = SAMPLE_RATE * 30 // 480,000 samples (30 s)
export const STRIDE_SAMPLES = SAMPLE_RATE * 28 // 448,000 samples (28 s stride, 2 s overlap)
export const N_FREQS = (N_FFT >> 1) + 1 // 201 frequency bins

const FFT_M = 1024 // Next power of 2 >= 2 * N_FFT - 1 (799)

// ---- Radix-2 1024-point FFT + Bluestein tables (computed once) ----

const bitRev = new Uint16Array(FFT_M)
for (let i = 0; i < FFT_M; i++) {
  let rev = 0
  let x = i
  for (let b = 0; b < 10; b++) {
    rev = (rev << 1) | (x & 1)
    x >>= 1
  }
  bitRev[i] = rev
}

const fftCos = new Float64Array(FFT_M >> 1)
const fftSin = new Float64Array(FFT_M >> 1)
for (let i = 0; i < (FFT_M >> 1); i++) {
  const angle = (-2 * Math.PI * i) / FFT_M
  fftCos[i] = Math.cos(angle)
  fftSin[i] = Math.sin(angle)
}

function radix2FFT(re, im, inverse) {
  for (let i = 0; i < FFT_M; i++) {
    const j = bitRev[i]
    if (j > i) {
      let t = re[i]; re[i] = re[j]; re[j] = t
      t = im[i]; im[i] = im[j]; im[j] = t
    }
  }
  const sign = inverse ? -1 : 1
  for (let size = 2; size <= FFT_M; size <<= 1) {
    const half = size >> 1
    const step = FFT_M / size
    for (let i = 0; i < FFT_M; i += size) {
      for (let k = 0; k < half; k++) {
        const tw = k * step
        const wr = fftCos[tw]
        const wi = sign * fftSin[tw]
        const even = i + k
        const odd = even + half
        const tr = wr * re[odd] - wi * im[odd]
        const ti = wr * im[odd] + wi * re[odd]
        re[odd] = re[even] - tr
        im[odd] = im[even] - ti
        re[even] += tr
        im[even] += ti
      }
    }
  }
  if (inverse) {
    const inv = 1 / FFT_M
    for (let i = 0; i < FFT_M; i++) {
      re[i] *= inv
      im[i] *= inv
    }
  }
}

// Bluestein chirp vectors for exact N = 400 DFT:
// X[k] = w[k] * sum_n (x[n] * w[n]) * conj(w[k - n]), w[n] = exp(-i * pi * n^2 / N)
const chirpRe = new Float64Array(N_FFT)
const chirpIm = new Float64Array(N_FFT)
const bFftRe = new Float64Array(FFT_M)
const bFftIm = new Float64Array(FFT_M)
for (let n = 0; n < N_FFT; n++) {
  const angle = (Math.PI * ((n * n) % (2 * N_FFT))) / N_FFT
  const c = Math.cos(angle)
  const s = Math.sin(angle)
  chirpRe[n] = c
  chirpIm[n] = -s
  bFftRe[n] = c
  bFftIm[n] = s
  if (n > 0) {
    bFftRe[FFT_M - n] = c
    bFftIm[FFT_M - n] = s
  }
}
radix2FFT(bFftRe, bFftIm, false)

// Periodic Hann window matching torch.hann_window(400, periodic=True)
export const HANN_WINDOW = (() => {
  const win = new Float64Array(N_FFT)
  for (let n = 0; n < N_FFT; n++) {
    win[n] = 0.5 * (1 - Math.cos((2 * Math.PI * n) / N_FFT))
  }
  return win
})()

// ---- Slaney Mel scale & 80-bin filterbank (0..8000 Hz) ----

const F_SP = 200 / 3
const MIN_LOG_HZ = 1000
const MIN_LOG_MEL = MIN_LOG_HZ / F_SP // 15.0
const LOGSTEP = Math.log(6.4) / 27

export function hzToMelSlaney(freq) {
  return freq >= MIN_LOG_HZ ? MIN_LOG_MEL + Math.log(freq / MIN_LOG_HZ) / LOGSTEP : freq / F_SP
}

export function melToHzSlaney(mel) {
  return mel >= MIN_LOG_MEL ? MIN_LOG_HZ * Math.exp(LOGSTEP * (mel - MIN_LOG_MEL)) : F_SP * mel
}

/** Builds the exact [80, 201] Slaney-normalized Mel filterbank (row-major Float64Array). */
export function buildMelFilterbank() {
  const minMel = hzToMelSlaney(0)
  const maxMel = hzToMelSlaney(SAMPLE_RATE / 2)
  const melPts = new Float64Array(N_MELS + 2)
  for (let i = 0; i < N_MELS + 2; i++) {
    melPts[i] = melToHzSlaney(minMel + ((maxMel - minMel) * i) / (N_MELS + 1))
  }
  const fftFreqs = new Float64Array(N_FREQS)
  for (let k = 0; k < N_FREQS; k++) fftFreqs[k] = (k * SAMPLE_RATE) / N_FFT

  const bank = new Float64Array(N_MELS * N_FREQS)
  for (let m = 0; m < N_MELS; m++) {
    const fLeft = melPts[m]
    const fCenter = melPts[m + 1]
    const fRight = melPts[m + 2]
    const downSlope = fCenter - fLeft
    const upSlope = fRight - fCenter
    const enorm = 2 / (fRight - fLeft)
    const rowOffset = m * N_FREQS
    for (let k = 0; k < N_FREQS; k++) {
      const f = fftFreqs[k]
      const lower = (f - fLeft) / downSlope
      const upper = (fRight - f) / upSlope
      const w = Math.max(0, Math.min(lower, upper))
      if (w > 0) bank[rowOffset + k] = w * enorm
    }
  }
  return bank
}

// Precompute compact sparse filter rows for fast per-frame projection
const MEL_FILTERBANK = buildMelFilterbank()
const MEL_SPARSE = Array.from({ length: N_MELS }, (_, m) => {
  const rowOffset = m * N_FREQS
  let start = N_FREQS
  let end = 0
  for (let k = 0; k < N_FREQS; k++) {
    if (MEL_FILTERBANK[rowOffset + k] > 0) {
      if (k < start) start = k
      if (k + 1 > end) end = k + 1
    }
  }
  const weights = new Float64Array(Math.max(0, end - start))
  for (let k = start; k < end; k++) weights[k - start] = MEL_FILTERBANK[rowOffset + k]
  return { start, end, weights }
})

/**
 * Computes the exact 400-point real DFT power spectrum (201 bins: re^2 + im^2)
 * of a single 400-sample windowed frame. Exposed for numerical unit tests.
 */
export function dft400Power(frame, powerOut = new Float64Array(N_FREQS), scratchRe = new Float64Array(FFT_M), scratchIm = new Float64Array(FFT_M)) {
  scratchRe.fill(0)
  scratchIm.fill(0)
  for (let n = 0; n < N_FFT; n++) {
    const sample = frame[n]
    scratchRe[n] = sample * chirpRe[n]
    scratchIm[n] = sample * chirpIm[n]
  }
  radix2FFT(scratchRe, scratchIm, false)
  for (let i = 0; i < FFT_M; i++) {
    const ar = scratchRe[i]
    const ai = scratchIm[i]
    const br = bFftRe[i]
    const bi = bFftIm[i]
    scratchRe[i] = ar * br - ai * bi
    scratchIm[i] = ar * bi + ai * br
  }
  radix2FFT(scratchRe, scratchIm, true)
  for (let k = 0; k < N_FREQS; k++) {
    const r = scratchRe[k] * chirpRe[k] - scratchIm[k] * chirpIm[k]
    const im = scratchRe[k] * chirpIm[k] + scratchIm[k] * chirpRe[k]
    powerOut[k] = r * r + im * im
  }
  return powerOut
}

/**
 * Extracts Whisper log-Mel features from up to 30 seconds of 16 kHz mono PCM.
 * Shorter inputs are zero-padded to 480,000 samples; longer inputs are truncated
 * to 480,000 samples (use `chunkAudio()` for recordings longer than 30 s).
 *
 * Returns a `Float32Array(80 * 3000)` laid out as `[1, 80, 3000]` (mel-major).
 */
export function extractLogMelFeatures(pcm) {
  const pad = N_FFT >> 1 // 200
  const audio = new Float32Array(CHUNK_SAMPLES)
  const copyLen = Math.min(pcm.length, CHUNK_SAMPLES)
  audio.set(pcm.subarray ? pcm.subarray(0, copyLen) : pcm.slice(0, copyLen), 0)

  // Reflect padding of 200 samples on each side (matches np.pad(audio, (200, 200), 'reflect')).
  const padded = new Float32Array(CHUNK_SAMPLES + 2 * pad)
  padded.set(audio, pad)
  for (let i = 0; i < pad; i++) {
    padded[i] = audio[pad - i]
    padded[pad + CHUNK_SAMPLES + i] = audio[CHUNK_SAMPLES - 2 - i]
  }

  const features = new Float32Array(N_MELS * NB_MAX_FRAMES)
  const frame = new Float64Array(N_FFT)
  const power = new Float64Array(N_FREQS)
  const scratchRe = new Float64Array(FFT_M)
  const scratchIm = new Float64Array(FFT_M)

  let maxLog = -Infinity
  for (let t = 0; t < NB_MAX_FRAMES; t++) {
    const offset = t * HOP_LENGTH
    for (let n = 0; n < N_FFT; n++) {
      frame[n] = padded[offset + n] * HANN_WINDOW[n]
    }
    dft400Power(frame, power, scratchRe, scratchIm)
    for (let m = 0; m < N_MELS; m++) {
      const { start, end, weights } = MEL_SPARSE[m]
      let energy = 0
      for (let k = start; k < end; k++) {
        energy += weights[k - start] * power[k]
      }
      const logVal = Math.log10(energy > 1e-10 ? energy : 1e-10)
      if (logVal > maxLog) maxLog = logVal
      features[m * NB_MAX_FRAMES + t] = logVal
    }
  }

  const floor = maxLog - 8.0
  for (let i = 0; i < features.length; i++) {
    const clamped = features[i] < floor ? floor : features[i]
    features[i] = (clamped + 4.0) / 4.0
  }
  return features
}

/** Splits 16 kHz mono PCM into 30 s windows (28 s stride / 2 s overlap when > 30 s). */
export function chunkAudio(pcm, chunkSamples = CHUNK_SAMPLES, strideSamples = STRIDE_SAMPLES) {
  if (!pcm || pcm.length === 0) return []
  if (pcm.length <= chunkSamples) {
    return [{ samples: pcm, startSample: 0, endSample: pcm.length }]
  }
  const chunks = []
  let start = 0
  while (start < pcm.length) {
    const end = Math.min(start + chunkSamples, pcm.length)
    chunks.push({ samples: pcm.subarray(start, end), startSample: start, endSample: end })
    if (end >= pcm.length) break
    start += strideSamples
  }
  return chunks
}

const cleanWord = word => word.toLowerCase().replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, '')

/**
 * Merges consecutive overlapping 30 s chunk transcripts, trimming duplicate
 * words at the 2 s boundary without altering interior text.
 */
export function mergeChunkTranscripts(parts) {
  let acc = ''
  for (const raw of parts) {
    const text = typeof raw === 'string' ? raw.trim() : ''
    if (!text) continue
    if (!acc) {
      acc = text
      continue
    }
    const leftWords = acc.split(/\s+/)
    const rightWords = text.split(/\s+/)
    const maxOverlap = Math.min(12, leftWords.length, rightWords.length)
    let overlap = 0
    for (let k = maxOverlap; k >= 1; k--) {
      let match = true
      for (let i = 0; i < k; i++) {
        const lw = cleanWord(leftWords[leftWords.length - k + i])
        const rw = cleanWord(rightWords[i])
        if (!lw || lw !== rw) {
          match = false
          break
        }
      }
      if (match) {
        overlap = k
        break
      }
    }
    const remainder = rightWords.slice(overlap).join(' ')
    if (remainder) acc = acc + ' ' + remainder
  }
  return acc.trim()
}

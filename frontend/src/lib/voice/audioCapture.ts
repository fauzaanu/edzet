// Host-owned microphone capture, anti-aliased 16 kHz mono PCM resampling,
// live RMS audio metering, AudioWorkletNode with automatic ScriptProcessorNode
// fallback (for older WebKitGTK), 5-minute safety cap, optional silence VAD,
// and guaranteed synchronous MediaStreamTrack teardown.
import { VOICE_SAMPLE_RATE } from '../plugins/voiceBridge'

export const MAX_CAPTURE_DURATION_MS = 5 * 60_000
export const DEFAULT_CHUNK_DURATION_MS = 200
export const DEFAULT_SILENCE_THRESHOLD = 0.012
export const DEFAULT_SETUP_TIMEOUT_MS = 6_000

/** Computes normalized root-mean-square amplitude in [0, 1]. */
export function computeRms(samples: Float32Array): number {
  if (!samples.length) return 0
  let sum = 0
  for (let i = 0; i < samples.length; i++) {
    const v = samples[i]
    if (Number.isFinite(v)) sum += v * v
  }
  return Math.min(1, Math.sqrt(sum / samples.length))
}

/** Maps a live RMS value [0, 1] into four perceptual meter bar levels in [0.15, 1]. */
export function rmsToMeterLevels(rms: number): [number, number, number, number] {
  const clamped = Number.isFinite(rms) ? Math.max(0, Math.min(1, rms)) : 0
  // Perceptual lift so normal speech (~0.03–0.18 RMS) fills the meter comfortably.
  const lifted = Math.min(1, Math.pow(clamped * 4.5, 0.72))
  const scale = (weight: number) => Math.max(0.16, Math.min(1, 0.16 + lifted * weight))
  return [scale(0.68), scale(1.0), scale(0.86), scale(0.54)]
}

/** Concatenates an array of Float32Array chunks into one contiguous buffer. */
export function concatFloat32(chunks: readonly Float32Array[]): Float32Array {
  let total = 0
  for (const chunk of chunks) total += chunk.length
  const out = new Float32Array(total)
  let offset = 0
  for (const chunk of chunks) {
    out.set(chunk, offset)
    offset += chunk.length
  }
  return out
}

interface PolyphaseTable {
  readonly halfSupport: number
  readonly taps: number
  readonly phases: number
  /** Exact rational step numerator when `exact === true`, otherwise 0. */
  readonly stepNum: number
  readonly exact: boolean
  /** Normalized weights: `phases * taps` (or `(phases + 1) * taps` when interpolated). */
  readonly norm: Float32Array
  /** Unnormalized weights for boundary samples where support is clipped. */
  readonly raw: Float32Array
}

function gcdInt(a: number, b: number): number {
  let x = Math.abs(Math.round(a))
  let y = Math.abs(Math.round(b))
  while (y !== 0) {
    const t = x % y
    x = y
    y = t
  }
  return x || 1
}

const polyphaseCache = new Map<string, PolyphaseTable>()

function buildPolyphaseTable(inputSampleRate: number, targetSampleRate: number): PolyphaseTable {
  const key = inputSampleRate + ':' + targetSampleRate
  const cached = polyphaseCache.get(key)
  if (cached) return cached

  const ratio = inputSampleRate / targetSampleRate
  const cutoff = 0.9 / ratio
  const halfSupport = Math.max(4, Math.ceil(4 * ratio))
  const intRates = Number.isInteger(inputSampleRate) && Number.isInteger(targetSampleRate)
  const g = intRates ? gcdInt(inputSampleRate, targetSampleRate) : 1
  const rationalDen = intRates ? targetSampleRate / g : 0
  const exact = intRates && rationalDen > 0 && rationalDen <= 512
  const phases = exact ? rationalDen : 1024
  const stepNum = exact ? inputSampleRate / g : 0
  // Integer downsample ratio (phases === 1) has frac === 0 always: 2 * halfSupport + 1 taps.
  const taps = exact && phases === 1 ? 2 * halfSupport + 1 : 2 * halfSupport + 2
  const rows = exact ? phases : phases + 1
  const norm = new Float32Array(rows * taps)
  const raw = new Float32Array(rows * taps)

  for (let p = 0; p < rows; p++) {
    const frac = p / phases
    const rowOffset = p * taps
    let sum = 0
    for (let k = 0; k < taps; k++) {
      const dx = k - halfSupport - frac
      let w = 0
      if (Math.abs(dx) <= halfSupport) {
        const sincArg = Math.PI * cutoff * dx
        const sinc = Math.abs(sincArg) < 1e-8 ? 1 : Math.sin(sincArg) / sincArg
        const winArg = (dx / halfSupport) * Math.PI
        const win = 0.5 * (1 + Math.cos(Math.max(-Math.PI, Math.min(Math.PI, winArg))))
        w = sinc * win
      }
      raw[rowOffset + k] = w
      sum += w
    }
    const inv = sum > 1e-8 ? 1 / sum : 0
    for (let k = 0; k < taps; k++) {
      norm[rowOffset + k] = raw[rowOffset + k] * inv
    }
  }

  const table: PolyphaseTable = { halfSupport, taps, phases, stepNum, exact, norm, raw }
  if (polyphaseCache.size >= 16) {
    const oldest = polyphaseCache.keys().next().value
    if (oldest !== undefined) polyphaseCache.delete(oldest)
  }
  polyphaseCache.set(key, table)
  return table
}

function evalPolyphaseExact(
  buf: Float32Array,
  bufLen: number,
  base: number,
  phase: number,
  table: PolyphaseTable,
): number {
  const { halfSupport, taps, norm, raw } = table
  const start = base - halfSupport
  const rowOffset = phase * taps
  if (start >= 0 && start + taps <= bufLen) {
    let acc = 0
    for (let k = 0; k < taps; k++) acc += buf[start + k] * norm[rowOffset + k]
    return acc
  }
  const kStart = start < 0 ? -start : 0
  const kEnd = start + taps > bufLen ? bufLen - start : taps
  let acc = 0
  let weightSum = 0
  for (let k = kStart; k < kEnd; k++) {
    const w = raw[rowOffset + k]
    acc += buf[start + k] * w
    weightSum += w
  }
  return weightSum > 1e-8 ? acc / weightSum : buf[Math.max(0, Math.min(bufLen - 1, base))]
}

function evalPolyphaseInterp(
  buf: Float32Array,
  bufLen: number,
  center: number,
  table: PolyphaseTable,
): number {
  const { halfSupport, taps, phases, norm, raw } = table
  const base = Math.floor(center)
  const frac = center - base
  const scaled = frac * phases
  const p0 = Math.floor(scaled)
  const alpha = scaled - p0
  const r0 = p0 * taps
  const r1 = (p0 + 1) * taps
  const start = base - halfSupport
  if (start >= 0 && start + taps <= bufLen) {
    let acc = 0
    for (let k = 0; k < taps; k++) {
      const w = norm[r0 + k] + (norm[r1 + k] - norm[r0 + k]) * alpha
      acc += buf[start + k] * w
    }
    return acc
  }
  const kStart = start < 0 ? -start : 0
  const kEnd = start + taps > bufLen ? bufLen - start : taps
  let acc = 0
  let weightSum = 0
  for (let k = kStart; k < kEnd; k++) {
    const w = raw[r0 + k] + (raw[r1 + k] - raw[r0 + k]) * alpha
    acc += buf[start + k] * w
    weightSum += w
  }
  return weightSum > 1e-8 ? acc / weightSum : buf[Math.max(0, Math.min(bufLen - 1, Math.round(center)))]
}

/**
 * Resamples mono Float32 PCM from `inputSampleRate` to `targetSampleRate` (16 kHz).
 * Uses a precomputed Hann-windowed sinc polyphase FIR low-pass filter when
 * downsampling so high-frequency energy does not alias into speech bands, and
 * linear interpolation when upsampling.
 */
export function resampleTo16kMono(
  input: Float32Array,
  inputSampleRate: number,
  targetSampleRate: number = VOICE_SAMPLE_RATE,
): Float32Array {
  if (!input.length || !Number.isFinite(inputSampleRate) || inputSampleRate <= 0) {
    return new Float32Array(0)
  }
  if (inputSampleRate === targetSampleRate) {
    return new Float32Array(input)
  }
  const ratio = inputSampleRate / targetSampleRate
  const outputLength = Math.max(1, Math.round(input.length / ratio))
  const output = new Float32Array(outputLength)

  if (ratio > 1) {
    const table = buildPolyphaseTable(inputSampleRate, targetSampleRate)
    const len = input.length
    if (table.exact) {
      const { stepNum, phases } = table
      for (let i = 0; i < outputLength; i++) {
        const num = i * stepNum
        const base = Math.floor(num / phases)
        const phase = num - base * phases
        output[i] = evalPolyphaseExact(input, len, base, phase, table)
      }
    } else {
      for (let i = 0; i < outputLength; i++) {
        output[i] = evalPolyphaseInterp(input, len, i * ratio, table)
      }
    }
    return output
  }

  // Upsampling: linear interpolation.
  for (let i = 0; i < outputLength; i++) {
    const pos = i * ratio
    const idx = Math.floor(pos)
    const frac = pos - idx
    const a = input[Math.min(idx, input.length - 1)]
    const b = input[Math.min(idx + 1, input.length - 1)]
    output[i] = a + (b - a) * frac
  }
  return output
}

/**
 * Stateful streaming resampler that converts arbitrary-length input frames
 * into continuous, click-free 16 kHz mono Float32 chunks with anti-aliasing.
 * Uses precomputed polyphase FIR tables and an in-place growable buffer to
 * avoid per-sample trig calls and per-frame TypedArray allocations.
 */
export class StreamingResampler {
  private readonly ratio: number
  private readonly halfSupport: number
  private readonly table: PolyphaseTable | null
  private buf: Float32Array = new Float32Array(0)
  private bufLen = 0
  private totalConsumed = 0
  private outputIndex = 0

  constructor(
    readonly inputSampleRate: number,
    readonly targetSampleRate: number = VOICE_SAMPLE_RATE,
  ) {
    if (!Number.isFinite(inputSampleRate) || inputSampleRate <= 0) {
      throw new RangeError('StreamingResampler inputSampleRate must be a positive finite number.')
    }
    if (!Number.isFinite(targetSampleRate) || targetSampleRate <= 0) {
      throw new RangeError('StreamingResampler targetSampleRate must be a positive finite number.')
    }
    this.ratio = inputSampleRate / targetSampleRate
    if (this.ratio > 1) {
      this.table = buildPolyphaseTable(inputSampleRate, targetSampleRate)
      this.halfSupport = this.table.halfSupport
    } else {
      this.table = null
      this.halfSupport = 1
    }
  }

  private sampleAtOutput(idx: number): number {
    if (this.table) {
      if (this.table.exact) {
        const num = idx * this.table.stepNum
        const baseGlobal = Math.floor(num / this.table.phases)
        const phase = num - baseGlobal * this.table.phases
        return evalPolyphaseExact(this.buf, this.bufLen, baseGlobal - this.totalConsumed, phase, this.table)
      }
      return evalPolyphaseInterp(this.buf, this.bufLen, idx * this.ratio - this.totalConsumed, this.table)
    }
    const center = idx * this.ratio - this.totalConsumed
    const clamped = Math.max(0, Math.min(this.bufLen - 1, center))
    const base = Math.floor(clamped)
    const frac = clamped - base
    const a = this.buf[base]
    const b = this.buf[Math.min(base + 1, this.bufLen - 1)]
    return a + (b - a) * frac
  }

  push(frame: Float32Array): Float32Array {
    if (!frame.length) return new Float32Array(0)
    if (this.inputSampleRate === this.targetSampleRate) return new Float32Array(frame)

    const needed = this.bufLen + frame.length
    if (needed > this.buf.length) {
      const next = new Float32Array(Math.max(this.buf.length * 2, needed, 4096))
      if (this.bufLen > 0) next.set(this.buf.subarray(0, this.bufLen), 0)
      this.buf = next
    }
    this.buf.set(frame, this.bufLen)
    this.bufLen = needed

    const readPos = this.outputIndex * this.ratio - this.totalConsumed
    const usableEnd = this.bufLen - this.halfSupport - 1
    if (usableEnd <= readPos) return new Float32Array(0)

    const count = Math.floor((usableEnd - readPos) / this.ratio)
    if (count <= 0) return new Float32Array(0)

    const out = new Float32Array(count)
    const startIdx = this.outputIndex
    const table = this.table
    if (table && table.exact) {
      const buf = this.buf
      const bufLen = this.bufLen
      const consumed = this.totalConsumed
      const { halfSupport, taps, phases, stepNum, norm } = table
      if (phases === 1) {
        // Exact integer ratio fast path (e.g. 48 kHz -> 16 kHz = 3:1).
        for (let i = 0; i < count; i++) {
          const base = (startIdx + i) * stepNum - consumed
          const start = base - halfSupport
          if (start >= 0 && start + taps <= bufLen) {
            let acc = 0
            for (let k = 0; k < taps; k++) acc += buf[start + k] * norm[k]
            out[i] = acc
          } else {
            out[i] = evalPolyphaseExact(buf, bufLen, base, 0, table)
          }
        }
      } else {
        // Exact rational ratio fast path (e.g. 44.1 kHz -> 16 kHz = 441:160).
        for (let i = 0; i < count; i++) {
          const num = (startIdx + i) * stepNum
          const baseGlobal = Math.floor(num / phases)
          const phase = num - baseGlobal * phases
          const base = baseGlobal - consumed
          const start = base - halfSupport
          if (start >= 0 && start + taps <= bufLen) {
            const rowOffset = phase * taps
            let acc = 0
            for (let k = 0; k < taps; k++) acc += buf[start + k] * norm[rowOffset + k]
            out[i] = acc
          } else {
            out[i] = evalPolyphaseExact(buf, bufLen, base, phase, table)
          }
        }
      }
    } else {
      for (let i = 0; i < count; i++) {
        out[i] = this.sampleAtOutput(startIdx + i)
      }
    }
    this.outputIndex = startIdx + count

    const nextReadPos = this.outputIndex * this.ratio - this.totalConsumed
    const keepFrom = Math.max(0, Math.floor(nextReadPos) - this.halfSupport)
    if (keepFrom > 0) {
      const remaining = this.bufLen - keepFrom
      if (remaining > 0) this.buf.copyWithin(0, keepFrom, this.bufLen)
      this.bufLen = Math.max(0, remaining)
      this.totalConsumed += keepFrom
    }
    return out
  }

  flush(): Float32Array {
    if (!this.bufLen || this.inputSampleRate === this.targetSampleRate) {
      this.bufLen = 0
      this.totalConsumed = 0
      this.outputIndex = 0
      return new Float32Array(0)
    }
    const readPos = this.outputIndex * this.ratio - this.totalConsumed
    if (readPos >= this.bufLen - 1e-9) {
      this.bufLen = 0
      this.totalConsumed = 0
      this.outputIndex = 0
      return new Float32Array(0)
    }
    const count = Math.ceil((this.bufLen - readPos - 1e-9) / this.ratio)
    const out = new Float32Array(count)
    const startIdx = this.outputIndex
    for (let i = 0; i < count; i++) {
      out[i] = this.sampleAtOutput(startIdx + i)
    }
    this.bufLen = 0
    this.totalConsumed = 0
    this.outputIndex = 0
    return out
  }
}

/** Formats microphone capture errors into clear, actionable guidance. */
export function formatCaptureError(cause: unknown): string {
  const err = cause as { name?: string; message?: string } | null | undefined
  const name = typeof err?.name === 'string' ? err.name : ''
  if (name === 'NotAllowedError' || name === 'PermissionDeniedError' || name === 'SecurityError') {
    const mac = typeof navigator !== 'undefined' && /mac/i.test(navigator.platform || navigator.userAgent || '')
    return mac
      ? 'Microphone permission was denied. Enable Edzet in System Settings → Privacy & Security → Microphone.'
      : 'Microphone permission was denied. Allow microphone access for Edzet in your system privacy settings.'
  }
  if (name === 'NotFoundError' || name === 'DevicesNotFoundError') {
    return 'No microphone was found. Connect an input device and try again.'
  }
  if (name === 'NotReadableError' || name === 'TrackStartError') {
    return 'The microphone is unavailable or in use by another application.'
  }
  if (typeof err?.message === 'string' && err.message.trim()) {
    return err.message.trim()
  }
  return 'Could not access the microphone.'
}

export interface AudioCaptureOptions {
  /** Optional abort signal to cancel microphone setup or active capture immediately. */
  signal?: AbortSignal
  /** Bounded timeout in ms for AudioContext.resume() and audioWorklet.addModule() (default 6000 ms). */
  setupTimeoutMs?: number
  /** Hard safety cap in ms (default 5 minutes). */
  maxDurationMs?: number
  /** Optional VAD auto-stop after sustained silence once speech is heard (0 = off). */
  silenceTimeoutMs?: number
  /** RMS threshold above which audio counts as speech. */
  silenceThreshold?: number
  /** Chunk size emitted to `onChunk` in ms (default 200 ms = 3200 samples at 16 kHz). */
  chunkDurationMs?: number
  /** Whether to retain all captured PCM for `stop().pcm` (default true; set false in streaming mode to avoid up to 19.2 MiB retention). */
  retainPcm?: boolean
  onLevel?: (rms: number) => void
  onChunk?: (chunk16k: Float32Array) => void
  onAutoStop?: (reason: 'silence' | 'maxDuration') => void
}

export interface AudioCaptureResult {
  pcm: Float32Array
  durationMs: number
  sampleRate: 16000
}

export interface AudioCaptureSession {
  /** Stops recording, releases all microphone tracks synchronously, and returns 16 kHz mono PCM. */
  stop(): AudioCaptureResult
  /** Aborts recording and releases all microphone tracks synchronously without returning audio. */
  abort(): void
  readonly active: boolean
}

const WORKLET_SOURCE = `
class EdzetVoiceCaptureProcessor extends AudioWorkletProcessor {
  constructor() {
    super();
    // Batch ~32 ms per postMessage (~31 Hz instead of 375 Hz at 48 kHz) and
    // compute RMS off the main thread.
    this.batchSize = sampleRate >= 32000 ? 1536 : 512;
    this.buf = new Float32Array(this.batchSize);
    this.offset = 0;
    this.sumSq = 0;
  }
  process(inputs) {
    const input = inputs[0];
    const channel = input && input[0];
    if (channel && channel.length) {
      let read = 0;
      while (read < channel.length) {
        const take = Math.min(channel.length - read, this.batchSize - this.offset);
        for (let i = 0; i < take; i++) {
          const v = channel[read + i];
          this.buf[this.offset + i] = v;
          if (Number.isFinite(v)) this.sumSq += v * v;
        }
        this.offset += take;
        read += take;
        if (this.offset >= this.batchSize) {
          const out = this.buf;
          const rms = Math.min(1, Math.sqrt(this.sumSq / this.offset));
          this.buf = new Float32Array(this.batchSize);
          this.offset = 0;
          this.sumSq = 0;
          this.port.postMessage({ pcm: out, rms }, [out.buffer]);
        }
      }
    }
    return true;
  }
}
registerProcessor('edzet-voice-capture', EdzetVoiceCaptureProcessor);
`

class CaptureSetupTimeoutError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'CaptureSetupTimeoutError'
  }
}

function captureAbortError(signal?: AbortSignal): Error {
  if (signal?.reason instanceof Error) return signal.reason
  return new DOMException('Dictation cancelled.', 'AbortError')
}

function stopStreamTracks(stream: MediaStream) {
  for (const track of stream.getTracks()) {
    try {
      track.stop()
    } catch {
      // Best-effort track teardown.
    }
  }
}

function raceSetupStep<T>(
  promise: Promise<T>,
  timeoutMs: number,
  label: string,
  signal?: AbortSignal,
): Promise<T> {
  if (signal?.aborted) {
    return Promise.reject(captureAbortError(signal))
  }
  return new Promise<T>((resolve, reject) => {
    let settled = false
    const finish = (fn: () => void) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal?.removeEventListener('abort', onAbort)
      fn()
    }
    const timer = setTimeout(() => {
      finish(() => reject(new CaptureSetupTimeoutError(label + ' timed out.')))
    }, timeoutMs)
    const onAbort = () => {
      finish(() => reject(captureAbortError(signal)))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
    promise.then(
      value => finish(() => resolve(value)),
      cause => finish(() => reject(cause)),
    )
  })
}

/**
 * Starts a host-owned microphone capture session. Every MediaStreamTrack is
 * stopped synchronously in `finally` on stop, abort, auto-stop, or window unload.
 */
export async function startAudioCapture(options: AudioCaptureOptions = {}): Promise<AudioCaptureSession> {
  const signal = options.signal
  if (signal?.aborted) {
    throw captureAbortError(signal)
  }
  if (typeof navigator === 'undefined' || !navigator.mediaDevices?.getUserMedia) {
    throw new Error('Microphone capture is not available in this environment.')
  }

  const maxDurationMs = Math.max(1000, Math.min(MAX_CAPTURE_DURATION_MS, options.maxDurationMs ?? MAX_CAPTURE_DURATION_MS))
  const setupTimeoutMs = Math.max(50, options.setupTimeoutMs ?? DEFAULT_SETUP_TIMEOUT_MS)
  const silenceTimeoutMs = Math.max(0, options.silenceTimeoutMs ?? 0)
  const silenceThreshold = options.silenceThreshold ?? DEFAULT_SILENCE_THRESHOLD
  const chunkSamples = Math.max(
    640,
    Math.round(((options.chunkDurationMs ?? DEFAULT_CHUNK_DURATION_MS) / 1000) * VOICE_SAMPLE_RATE),
  )

  let stream: MediaStream
  try {
    const gumPromise = navigator.mediaDevices.getUserMedia({
      audio: {
        channelCount: 1,
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
      },
      video: false,
    })
    // Even if signal aborts while getUserMedia is pending, stop any tracks that resolve later.
    const guardedGum = gumPromise.then(resolved => {
      if (signal?.aborted) {
        stopStreamTracks(resolved)
        throw captureAbortError(signal)
      }
      return resolved
    })
    if (signal) {
      stream = await new Promise<MediaStream>((resolve, reject) => {
        let settled = false
        const finish = (fn: () => void) => {
          if (settled) return
          settled = true
          signal.removeEventListener('abort', onGumAbort)
          fn()
        }
        const onGumAbort = () => finish(() => reject(captureAbortError(signal)))
        signal.addEventListener('abort', onGumAbort, { once: true })
        guardedGum.then(
          resolved => finish(() => resolve(resolved)),
          cause => finish(() => reject(cause)),
        )
      })
    } else {
      stream = await guardedGum
    }
  } catch (cause) {
    if (signal?.aborted) throw captureAbortError(signal)
    throw new Error(formatCaptureError(cause))
  }

  if (signal?.aborted) {
    stopStreamTracks(stream)
    throw captureAbortError(signal)
  }

  const AudioCtx = (globalThis as { AudioContext?: typeof AudioContext; webkitAudioContext?: typeof AudioContext })
    .AudioContext ?? (globalThis as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
  if (!AudioCtx) {
    stopStreamTracks(stream)
    throw new Error('Web Audio API is not available in this environment.')
  }

  let context: AudioContext | null = null
  let source: MediaStreamAudioSourceNode | null = null
  let processor: AudioNode | null = null
  let silentGain: GainNode | null = null
  let maxTimer: ReturnType<typeof setTimeout> | undefined
  let closed = false
  let autoStopped = false
  let heardSpeech = false
  let silentSince = 0
  const retainPcm = options.retainPcm !== false
  const startedAt = Date.now()
  const recorded: Float32Array[] = []
  let pendingStreamChunks: Float32Array[] = []
  let pendingStreamSamples = 0
  let resampler: StreamingResampler | null = null

  const stopTracksNow = () => {
    try {
      stopStreamTracks(stream)
    } finally {
      clearTimeout(maxTimer)
      maxTimer = undefined
      signal?.removeEventListener('abort', onAbortSignal)
      if (typeof window !== 'undefined') {
        window.removeEventListener('pagehide', onUnload)
        window.removeEventListener('beforeunload', onUnload)
      }
      try { source?.disconnect() } catch { /* ignore */ }
      try { processor?.disconnect() } catch { /* ignore */ }
      try { silentGain?.disconnect() } catch { /* ignore */ }
      if (processor && 'port' in processor) {
        try { (processor as AudioWorkletNode).port.onmessage = null } catch { /* ignore */ }
      }
      if (processor && 'onaudioprocess' in processor) {
        try { (processor as ScriptProcessorNode).onaudioprocess = null } catch { /* ignore */ }
      }
      const ctx = context
      context = null
      source = null
      processor = null
      silentGain = null
      if (ctx && ctx.state !== 'closed') {
        void ctx.close().catch(() => undefined)
      }
    }
  }

  const onUnload = () => {
    if (!closed) {
      closed = true
      stopTracksNow()
    }
  }

  const onAbortSignal = () => {
    if (!closed) {
      closed = true
      stopTracksNow()
    }
  }

  signal?.addEventListener('abort', onAbortSignal, { once: true })

  const flushStreamBuffer = (force = false) => {
    if (!options.onChunk || !pendingStreamSamples) return
    if (!force && pendingStreamSamples < chunkSamples) return
    const merged = concatFloat32(pendingStreamChunks)
    pendingStreamChunks = []
    pendingStreamSamples = 0
    if (force) {
      options.onChunk(merged)
      return
    }
    let offset = 0
    while (offset + chunkSamples <= merged.length) {
      options.onChunk(merged.subarray(offset, offset + chunkSamples).slice())
      offset += chunkSamples
    }
    if (offset < merged.length) {
      const tail = merged.subarray(offset).slice()
      pendingStreamChunks.push(tail)
      pendingStreamSamples = tail.length
    }
  }

  const handleFrame = (rawFrame: Float32Array, precomputedRms?: number) => {
    if (closed || !rawFrame.length) return
    const rms = typeof precomputedRms === 'number' && Number.isFinite(precomputedRms)
      ? Math.max(0, Math.min(1, precomputedRms))
      : computeRms(rawFrame)
    options.onLevel?.(rms)

    const pcm16k = resampler ? resampler.push(rawFrame) : rawFrame
    if (pcm16k.length) {
      if (retainPcm) recorded.push(pcm16k)
      if (options.onChunk) {
        pendingStreamChunks.push(pcm16k)
        pendingStreamSamples += pcm16k.length
        flushStreamBuffer(false)
      }
    }

    if (silenceTimeoutMs > 0 && !autoStopped) {
      const now = Date.now()
      if (rms >= silenceThreshold) {
        heardSpeech = true
        silentSince = 0
      } else if (heardSpeech) {
        if (!silentSince) silentSince = now
        else if (now - silentSince >= silenceTimeoutMs) {
          autoStopped = true
          options.onAutoStop?.('silence')
        }
      }
    }
  }

  try {
    try {
      context = new AudioCtx({ sampleRate: VOICE_SAMPLE_RATE })
    } catch {
      context = new AudioCtx()
    }
    if (signal?.aborted || closed) throw captureAbortError(signal)
    if (context.state === 'suspended') {
      await raceSetupStep(context.resume(), setupTimeoutMs, 'AudioContext resume', signal)
    }
    if (signal?.aborted || closed) throw captureAbortError(signal)
    resampler = new StreamingResampler(context.sampleRate, VOICE_SAMPLE_RATE)
    source = context.createMediaStreamSource(stream)
    silentGain = context.createGain()
    silentGain.gain.value = 0

    let activeProcessor: AudioNode | null = null
    if (context.audioWorklet && typeof AudioWorkletNode !== 'undefined' && typeof URL?.createObjectURL === 'function') {
      const blobUrl = URL.createObjectURL(new Blob([WORKLET_SOURCE], { type: 'application/javascript' }))
      try {
        await raceSetupStep(context.audioWorklet.addModule(blobUrl), setupTimeoutMs, 'AudioWorklet setup', signal)
        if (signal?.aborted || closed) throw captureAbortError(signal)
        const worklet = new AudioWorkletNode(context, 'edzet-voice-capture', {
          numberOfInputs: 1,
          numberOfOutputs: 1,
          channelCount: 1,
          channelCountMode: 'explicit',
          channelInterpretation: 'speakers',
        })
        worklet.port.onmessage = event => {
          const data = event.data
          if (data instanceof Float32Array) {
            handleFrame(data)
          } else if (data && data.pcm instanceof Float32Array) {
            handleFrame(data.pcm, typeof data.rms === 'number' ? data.rms : undefined)
          }
        }
        activeProcessor = worklet
      } catch (workletErr) {
        if (signal?.aborted || closed || workletErr instanceof CaptureSetupTimeoutError) {
          throw workletErr
        }
        // Fallback to ScriptProcessorNode below (e.g. older WebKitGTK).
      } finally {
        URL.revokeObjectURL(blobUrl)
      }
    }

    if (signal?.aborted || closed) throw captureAbortError(signal)

    if (!activeProcessor) {
      const scriptNode = context.createScriptProcessor(4096, 1, 1)
      scriptNode.onaudioprocess = event => {
        const channel = event.inputBuffer.getChannelData(0)
        handleFrame(new Float32Array(channel))
      }
      activeProcessor = scriptNode
    }

    processor = activeProcessor
    source.connect(activeProcessor)
    activeProcessor.connect(silentGain)
    silentGain.connect(context.destination)

    if (typeof window !== 'undefined') {
      window.addEventListener('pagehide', onUnload)
      window.addEventListener('beforeunload', onUnload)
    }
    maxTimer = setTimeout(() => {
      if (!closed && !autoStopped) {
        autoStopped = true
        options.onAutoStop?.('maxDuration')
      }
    }, maxDurationMs)
  } catch (cause) {
    closed = true
    stopTracksNow()
    if (signal?.aborted) throw captureAbortError(signal)
    throw new Error(formatCaptureError(cause))
  }

  return {
    get active() {
      return !closed
    },
    stop(): AudioCaptureResult {
      if (closed) {
        return { pcm: new Float32Array(0), durationMs: 0, sampleRate: VOICE_SAMPLE_RATE }
      }
      closed = true
      try {
        const tail = resampler?.flush()
        if (tail?.length) {
          if (retainPcm) recorded.push(tail)
          if (options.onChunk) {
            pendingStreamChunks.push(tail)
            pendingStreamSamples += tail.length
          }
        }
        flushStreamBuffer(true)
      } finally {
        stopTracksNow()
      }
      const pcm = retainPcm ? concatFloat32(recorded) : new Float32Array(0)
      recorded.length = 0
      return {
        pcm,
        durationMs: Math.max(0, Date.now() - startedAt),
        sampleRate: VOICE_SAMPLE_RATE,
      }
    },
    abort(): void {
      if (closed) return
      closed = true
      try {
        recorded.length = 0
        pendingStreamChunks = []
        pendingStreamSamples = 0
      } finally {
        stopTracksNow()
      }
    },
  }
}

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

/**
 * Resamples mono Float32 PCM from `inputSampleRate` to `targetSampleRate` (16 kHz).
 * Uses a Hann-windowed sinc anti-aliasing low-pass filter when downsampling so
 * high-frequency energy does not alias into speech bands, and linear interpolation
 * when upsampling.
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
    // Downsampling: Hann-windowed sinc low-pass filter centered at each output position.
    const cutoff = 0.9 / ratio
    const halfSupport = Math.max(4, Math.ceil(4 * ratio))
    for (let i = 0; i < outputLength; i++) {
      const center = i * ratio
      const left = Math.max(0, Math.floor(center - halfSupport))
      const right = Math.min(input.length - 1, Math.ceil(center + halfSupport))
      let acc = 0
      let weightSum = 0
      for (let j = left; j <= right; j++) {
        const dx = j - center
        const sincArg = Math.PI * cutoff * dx
        const sinc = Math.abs(sincArg) < 1e-8 ? 1 : Math.sin(sincArg) / sincArg
        const winArg = (dx / halfSupport) * Math.PI
        const window = 0.5 * (1 + Math.cos(Math.max(-Math.PI, Math.min(Math.PI, winArg))))
        const w = sinc * window
        acc += input[j] * w
        weightSum += w
      }
      output[i] = weightSum > 1e-8 ? acc / weightSum : input[Math.min(input.length - 1, Math.round(center))]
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
 */
export class StreamingResampler {
  private readonly ratio: number
  private readonly cutoff: number
  private readonly halfSupport: number
  private buffer: Float32Array = new Float32Array(0)
  private readPos = 0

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
    this.cutoff = this.ratio > 1 ? 0.9 / this.ratio : 1
    this.halfSupport = this.ratio > 1 ? Math.max(4, Math.ceil(4 * this.ratio)) : 1
  }

  private sampleAt(center: number): number {
    if (this.ratio > 1) {
      const left = Math.max(0, Math.floor(center - this.halfSupport))
      const right = Math.min(this.buffer.length - 1, Math.ceil(center + this.halfSupport))
      let acc = 0
      let weightSum = 0
      for (let j = left; j <= right; j++) {
        const dx = j - center
        const sincArg = Math.PI * this.cutoff * dx
        const sinc = Math.abs(sincArg) < 1e-8 ? 1 : Math.sin(sincArg) / sincArg
        const winArg = (dx / this.halfSupport) * Math.PI
        const window = 0.5 * (1 + Math.cos(Math.max(-Math.PI, Math.min(Math.PI, winArg))))
        const w = sinc * window
        acc += this.buffer[j] * w
        weightSum += w
      }
      return weightSum > 1e-8
        ? acc / weightSum
        : this.buffer[Math.max(0, Math.min(this.buffer.length - 1, Math.round(center)))]
    }
    const clamped = Math.max(0, Math.min(this.buffer.length - 1, center))
    const idx = Math.floor(clamped)
    const frac = clamped - idx
    const a = this.buffer[idx]
    const b = this.buffer[Math.min(idx + 1, this.buffer.length - 1)]
    return a + (b - a) * frac
  }

  push(frame: Float32Array): Float32Array {
    if (!frame.length) return new Float32Array(0)
    if (this.inputSampleRate === this.targetSampleRate) return new Float32Array(frame)

    const merged = new Float32Array(this.buffer.length + frame.length)
    merged.set(this.buffer, 0)
    merged.set(frame, this.buffer.length)
    this.buffer = merged

    const usableEnd = this.buffer.length - this.halfSupport - 1
    if (usableEnd <= this.readPos) return new Float32Array(0)

    const count = Math.floor((usableEnd - this.readPos) / this.ratio)
    if (count <= 0) return new Float32Array(0)

    const out = new Float32Array(count)
    for (let i = 0; i < count; i++) {
      out[i] = this.sampleAt(this.readPos + i * this.ratio)
    }

    this.readPos += count * this.ratio
    const keepFrom = Math.max(0, Math.floor(this.readPos) - this.halfSupport)
    if (keepFrom > 0) {
      this.buffer = this.buffer.slice(keepFrom)
      this.readPos -= keepFrom
    }
    return out
  }

  flush(): Float32Array {
    if (!this.buffer.length || this.inputSampleRate === this.targetSampleRate) {
      this.buffer = new Float32Array(0)
      this.readPos = 0
      return new Float32Array(0)
    }
    if (this.readPos >= this.buffer.length - 1e-9) {
      this.buffer = new Float32Array(0)
      this.readPos = 0
      return new Float32Array(0)
    }
    const count = Math.ceil((this.buffer.length - this.readPos - 1e-9) / this.ratio)
    const out = new Float32Array(count)
    for (let i = 0; i < count; i++) {
      out[i] = this.sampleAt(this.readPos + i * this.ratio)
    }
    this.buffer = new Float32Array(0)
    this.readPos = 0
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
  process(inputs) {
    const input = inputs[0];
    if (input && input[0] && input[0].length) {
      const copy = new Float32Array(input[0]);
      this.port.postMessage(copy, [copy.buffer]);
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

  const handleFrame = (rawFrame: Float32Array) => {
    if (closed || !rawFrame.length) return
    const rms = computeRms(rawFrame)
    options.onLevel?.(rms)

    const pcm16k = resampler ? resampler.push(rawFrame) : rawFrame
    if (pcm16k.length) {
      recorded.push(pcm16k)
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
          if (event.data instanceof Float32Array) handleFrame(event.data)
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
          recorded.push(tail)
          if (options.onChunk) {
            pendingStreamChunks.push(tail)
            pendingStreamSamples += tail.length
          }
        }
        flushStreamBuffer(true)
      } finally {
        stopTracksNow()
      }
      const pcm = concatFloat32(recorded)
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

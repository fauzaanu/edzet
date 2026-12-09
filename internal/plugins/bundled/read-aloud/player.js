// The Read Aloud player: a queue of sentences played one after another
// through the Web Audio API. While a sentence plays, the next one is already
// being synthesized, so reading does not stop between sentences.
// It knows nothing about Kokoro or the editor: it is given a synth function
// and reports its state.
import { SAMPLE_RATE } from './kokoro.js'

/**
 * @param {{
 *   createContext: () => AudioContext,
 *   synth: (sentence: { text: string }, signal: AbortSignal) => Promise<Float32Array>,
 *   onState: (state: PlayerState) => void,
 *   onError?: (error: Error) => void,
 * }} options
 * @typedef {{ status: 'idle' | 'playing' | 'paused', buffering: boolean, index: number, total: number }} PlayerState
 */
export function createPlayer({ createContext, synth, onState, onError }) {
  let context = null
  let sentences = []
  let index = -1
  let status = 'idle'
  let buffering = false
  let source = null
  /** Bumped by every jump and stop, so a late result of an earlier one is ignored. */
  let turn = 0
  /** Sentence index to its pending or finished audio. Holds the previous, current and next sentence. */
  const cache = new Map()

  const state = () => ({ status, buffering, index, total: sentences.length })
  const report = () => onState(state())

  const want = at => {
    if (at < 0 || at >= sentences.length) return null
    let entry = cache.get(at)
    if (!entry) {
      const controller = new AbortController()
      entry = { controller, audio: synth(sentences[at], controller.signal) }
      entry.audio.catch(() => undefined)
      cache.set(at, entry)
    }
    return entry.audio
  }
  const drop = keep => {
    for (const [at, entry] of cache) {
      if (keep(at)) continue
      entry.controller.abort()
      cache.delete(at)
    }
  }
  const silence = () => {
    const playing = source
    source = null
    if (!playing) return
    playing.onended = null
    try { playing.stop() } catch { /* It never started. */ }
    playing.disconnect()
  }

  async function start(at) {
    const mine = ++turn
    silence()
    if (at >= sentences.length) return stop()
    index = at
    drop(key => key >= at - 1 && key <= at + 1)
    const audio = want(at)
    // The lookahead: one sentence ahead is synthesized while this one plays.
    want(at + 1)
    buffering = true
    report()
    let samples
    try {
      samples = await audio
    } catch (cause) {
      if (mine !== turn) return
      stop()
      if (!cause?.cancelled) onError?.(cause)
      return
    }
    if (mine !== turn) return
    // Nothing to say in this one, such as a line of symbols.
    if (!samples.length) return start(at + 1)
    const buffer = context.createBuffer(1, samples.length, SAMPLE_RATE)
    buffer.getChannelData(0).set(samples)
    const node = context.createBufferSource()
    node.buffer = buffer
    node.connect(context.destination)
    node.onended = () => { if (source === node && mine === turn) void start(at + 1) }
    source = node
    // On a paused context this starts when it resumes.
    node.start()
    buffering = false
    report()
  }

  function stop() {
    turn++
    silence()
    drop(() => false)
    sentences = []
    index = -1
    buffering = false
    status = 'idle'
    if (context && context.state === 'running') void context.suspend().catch(() => undefined)
    report()
  }

  return {
    state,
    /** The sentence in play, or null. */
    current: () => sentences[index] ?? null,
    /** Creates or wakes the audio context. Call it first thing in a click or command, before any await. */
    unlock() {
      context ??= createContext()
      if (status !== 'paused' && context.state === 'suspended') void context.resume().catch(() => undefined)
    },
    /** Starts reading these sentences from the first one. */
    load(list, at = 0) {
      this.unlock()
      turn++
      silence()
      drop(() => false)
      sentences = list.slice()
      status = 'playing'
      void context.resume().catch(() => undefined)
      void start(at)
    },
    /** New places for the same sentences, after the document was edited. */
    relocate(list) {
      if (list.length === sentences.length) sentences = list.slice()
    },
    pause() {
      if (status !== 'playing') return
      status = 'paused'
      void context.suspend().catch(() => undefined)
      report()
    },
    resume() {
      if (status !== 'paused') return
      status = 'playing'
      void context.resume().catch(() => undefined)
      report()
    },
    toggle() { if (status === 'playing') this.pause(); else this.resume() },
    next() { if (status !== 'idle' && index + 1 < sentences.length) void start(index + 1) },
    previous() { if (status !== 'idle') void start(Math.max(0, index - 1)) },
    /** Forgets audio made with the old voice or speed. The sentence in play finishes as it is. */
    invalidate() {
      if (status === 'idle') return
      drop(at => !buffering && at === index)
      if (buffering) void start(index)
      else want(index + 1)
    },
    stop,
    /** Stops and releases the audio device. */
    close() {
      stop()
      const closing = context
      context = null
      if (closing && closing.state !== 'closed') void closing.close().catch(() => undefined)
    },
  }
}

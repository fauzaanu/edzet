// The page's side of the Kokoro engine. It prefers a web worker, so
// synthesis never blocks typing, and falls back to running in the page when
// a worker cannot start. Both take the same jobs and answer with 24 kHz PCM.
import { loadRuntime, voiceLanguage } from './kokoro.js'

const cancelledError = () => Object.assign(new Error('Cancelled.'), { cancelled: true })

/**
 * @param {() => Promise<{ ort: ArrayBuffer, wasm: ArrayBuffer, phonemizer: ArrayBuffer, model: ArrayBuffer }>} readFiles
 *   Reads the verified runtime files. Called again if the worker fails, since buffers move to the worker.
 * @param {{ workerUrl: string, WorkerClass?: typeof Worker, onFallback?: (reason: string) => void }} options
 */
export async function startEngine(readFiles, { workerUrl, WorkerClass = globalThis.Worker, onFallback } = {}) {
  if (typeof WorkerClass === 'function' && workerUrl) {
    try {
      return await workerEngine(await readFiles(), workerUrl, WorkerClass)
    } catch (cause) {
      onFallback?.(String(cause?.message ?? cause))
    }
  }
  return pageEngine(await readFiles())
}

function workerEngine(files, workerUrl, WorkerClass) {
  return new Promise((resolve, reject) => {
    const worker = new WorkerClass(workerUrl, { type: 'module', name: 'edzet-read-aloud' })
    const pending = new Map()
    let serial = 0
    let ready = false
    let dead = false
    const fail = error => {
      dead = true
      for (const job of pending.values()) job.reject(error)
      pending.clear()
      worker.terminate()
    }
    worker.onmessage = event => {
      const message = event.data
      if (message?.type === 'ready') {
        ready = true
        resolve(engine)
      } else if (message?.type === 'error') {
        fail(new Error(message.message))
        reject(new Error(message.message))
      } else if (message?.type === 'audio' || message?.type === 'failed') {
        const job = pending.get(message.id)
        if (!job) return
        pending.delete(message.id)
        if (message.type === 'audio') job.resolve(new Float32Array(message.samples))
        else job.reject(message.cancelled ? cancelledError() : new Error(message.message))
      }
    }
    worker.onerror = event => {
      event?.preventDefault?.()
      const error = new Error(event?.message || 'The Read Aloud worker stopped.')
      fail(error)
      if (!ready) reject(error)
    }
    const engine = {
      kind: 'worker',
      setVoice(id, table) {
        if (!dead) worker.postMessage({ type: 'voice', id, table }, [table])
      },
      synth({ text, voice, speed }, { signal } = {}) {
        if (dead) return Promise.reject(new Error('The Read Aloud engine has stopped.'))
        if (signal?.aborted) return Promise.reject(cancelledError())
        const id = ++serial
        return new Promise((done, failed) => {
          pending.set(id, { resolve: done, reject: failed })
          signal?.addEventListener('abort', () => {
            if (!pending.delete(id)) return
            if (!dead) worker.postMessage({ type: 'cancel', ids: [id] })
            failed(cancelledError())
          }, { once: true })
          worker.postMessage({ type: 'synth', id, text, voice, speed })
        })
      },
      dispose() { if (!dead) fail(cancelledError()) },
    }
    worker.postMessage({ type: 'init', files }, [files.ort, files.wasm, files.phonemizer, files.model])
  })
}

async function pageEngine(files) {
  const synthesize = await loadRuntime(files)
  const voices = new Map()
  let chain = Promise.resolve()
  let dead = false
  return {
    kind: 'page',
    setVoice(id, table) { voices.set(id, new Float32Array(table)) },
    synth({ text, voice, speed }, { signal } = {}) {
      const run = chain.then(async () => {
        // A turn of the event loop between sentences keeps the page responsive.
        await new Promise(resolve => setTimeout(resolve, 0))
        if (dead || signal?.aborted) throw cancelledError()
        const style = voices.get(voice)
        if (!style) throw new Error('The voice is not loaded.')
        return (await synthesize({ text, language: voiceLanguage(voice), style, speed })).samples
      })
      chain = run.catch(() => undefined)
      return run
    },
    dispose() { dead = true },
  }
}

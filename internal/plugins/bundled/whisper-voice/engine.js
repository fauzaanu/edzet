// Page-side controller for the Whisper ONNX engine. Runs Whisper inside an
// isolated module Web Worker (/edzet-plugins/whisper-voice/worker.js) so
// inference never blocks typing, falling back to page-thread execution if a
// worker cannot start. Cleanly reloads on model switch and cancels on abort.
import { loadRuntime } from './whisper.js'

const cancelledError = () => Object.assign(new Error('Cancelled.'), { cancelled: true })

/**
 * Starts a Whisper engine for one loaded model bundle.
 * `readFiles` is called again if the worker fails to start because ArrayBuffers
 * are transferred to the worker on init.
 */
export async function startEngine(
  readFiles,
  { workerUrl, WorkerClass = globalThis.Worker, onFallback } = {},
) {
  const files = await readFiles()
  if (typeof WorkerClass === 'function' && workerUrl) {
    try {
      return await workerEngine(files, workerUrl, WorkerClass)
    } catch (cause) {
      onFallback?.(String(cause?.message ?? cause))
      return pageEngine(await readFiles())
    }
  }
  return pageEngine(files)
}

function workerEngine(files, workerUrl, WorkerClass) {
  return new Promise((resolve, reject) => {
    const worker = new WorkerClass(workerUrl, { type: 'module', name: 'edzet-whisper-voice' })
    const pending = new Map()
    let serial = 0
    let ready = false
    let dead = false
    const modelId = files.modelId

    const fail = error => {
      dead = true
      for (const job of pending.values()) job.reject(error)
      pending.clear()
      worker.terminate()
    }

    worker.onmessage = event => {
      const msg = event.data
      if (msg?.type === 'ready') {
        ready = true
        resolve(engine)
      } else if (msg?.type === 'error') {
        const err = new Error(msg.message || 'Whisper worker failed to start.')
        fail(err)
        if (!ready) reject(err)
      } else if (msg?.type === 'progress') {
        pending.get(msg.id)?.onProgress?.(msg.message, msg.fraction)
      } else if (msg?.type === 'interim') {
        pending.get(msg.id)?.onChunk?.(msg.text)
      } else if (msg?.type === 'result' || msg?.type === 'failed') {
        const job = pending.get(msg.id)
        if (!job) return
        pending.delete(msg.id)
        if (msg.type === 'result') job.resolve(msg.result)
        else job.reject(msg.cancelled ? cancelledError() : new Error(msg.message))
      }
    }

    worker.onerror = event => {
      event?.preventDefault?.()
      const err = new Error(event?.message || 'The Whisper worker stopped.')
      fail(err)
      if (!ready) reject(err)
    }

    const engine = {
      kind: 'worker',
      modelId,
      transcribe({ pcm, language }, { signal, progress, onChunk } = {}) {
        if (dead) return Promise.reject(new Error('The Whisper engine has stopped.'))
        if (signal?.aborted) return Promise.reject(cancelledError())
        const id = ++serial
        const copy = pcm instanceof Float32Array ? pcm.slice() : Float32Array.from(pcm ?? [])
        return new Promise((done, failed) => {
          const onAbort = () => {
            if (!pending.delete(id)) return
            if (!dead) worker.postMessage({ type: 'cancel', id })
            failed(cancelledError())
          }
          const cleanup = () => {
            signal?.removeEventListener('abort', onAbort)
          }
          pending.set(id, {
            resolve(value) {
              cleanup()
              done(value)
            },
            reject(err) {
              cleanup()
              failed(err)
            },
            onProgress: progress,
            onChunk,
          })
          signal?.addEventListener('abort', onAbort, { once: true })
          worker.postMessage({ type: 'transcribe', id, pcm: copy.buffer, language }, [copy.buffer])
        })
      },
      dispose() {
        if (!dead) fail(cancelledError())
      },
    }

    worker.postMessage(
      { type: 'init', files },
      [files.ort, files.wasm, files.tokenizer, files.encoder, files.decoder],
    )
  })
}

async function pageEngine(files) {
  const runtime = await loadRuntime(files)
  let chain = Promise.resolve()
  let dead = false
  return {
    kind: 'page',
    modelId: files.modelId,
    transcribe({ pcm, language }, { signal, progress, onChunk } = {}) {
      const run = chain.then(async () => {
        await new Promise(resolve => setTimeout(resolve, 0))
        if (dead || signal?.aborted) throw cancelledError()
        return runtime.transcribe({ pcm, language }, { signal, progress, onChunk })
      })
      chain = run.catch(() => undefined)
      return run
    },
    dispose() {
      dead = true
      void runtime.dispose()
    },
  }
}

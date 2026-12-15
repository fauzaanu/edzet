// Isolated Whisper Voice Web Worker (zero network and zero file access).
// Receives verified ArrayBuffers from the page on init and 16 kHz mono PCM
// Float32 buffers per dictation job, answering with progress, interim chunks
// and the final transcript.
import { loadRuntime } from './whisper.js'

let runtime = null
const queue = []
const cancelled = new Set()
let activeJob = null
let pumping = false

async function pump() {
  if (pumping) return
  pumping = true
  while (queue.length) {
    await new Promise(resolve => setTimeout(resolve, 0))
    const job = queue.shift()
    if (!job) break
    if (cancelled.delete(job.id)) {
      postMessage({ type: 'failed', id: job.id, cancelled: true, message: 'Cancelled.' })
      continue
    }
    const controller = new AbortController()
    activeJob = { id: job.id, controller }
    try {
      if (!runtime) throw new Error('Whisper model is not loaded.')
      const pcm = new Float32Array(job.pcm)
      const result = await runtime.transcribe(
        { pcm, language: job.language },
        {
          signal: controller.signal,
          progress(message, fraction) {
            postMessage({ type: 'progress', id: job.id, message, fraction })
          },
          onChunk(text) {
            postMessage({ type: 'interim', id: job.id, text })
          },
        },
      )
      postMessage({ type: 'result', id: job.id, result })
    } catch (cause) {
      const isAbort = cause?.name === 'AbortError' || cause?.cancelled === true || controller.signal.aborted
      postMessage({
        type: 'failed',
        id: job.id,
        cancelled: isAbort,
        message: isAbort ? 'Cancelled.' : String(cause?.message ?? cause),
      })
    } finally {
      if (activeJob?.id === job.id) activeJob = null
    }
  }
  cancelled.clear()
  pumping = false
}

self.onmessage = async event => {
  const msg = event.data
  if (msg?.type === 'init') {
    try {
      if (runtime) await runtime.dispose()
      runtime = await loadRuntime(msg.files)
      postMessage({ type: 'ready' })
    } catch (cause) {
      postMessage({ type: 'error', message: String(cause?.message ?? cause) })
    }
  } else if (msg?.type === 'transcribe') {
    queue.push(msg)
    void pump()
  } else if (msg?.type === 'cancel') {
    if (activeJob && activeJob.id === msg.id) {
      activeJob.controller.abort()
    } else if (msg.id !== undefined) {
      cancelled.add(msg.id)
    }
  }
}

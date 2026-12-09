// The Read Aloud worker: Kokoro runs here so a sentence being synthesized
// never freezes typing. It is an ordinary web worker of the Edzet webview
// (no OS process). The page hands it the downloaded runtime files as bytes
// and it answers with 24 kHz PCM. It reads no files and makes no requests.
import { loadRuntime, voiceLanguage } from './kokoro.js'

let synthesize = null
const voices = new Map()
const queue = []
const cancelled = new Set()
let pumping = false

async function pump() {
  if (pumping) return
  pumping = true
  while (queue.length) {
    // A turn of the event loop, so a cancel sent after this job is seen before it starts.
    await new Promise(resolve => setTimeout(resolve, 0))
    const job = queue.shift()
    if (!job) break
    if (cancelled.delete(job.id)) {
      postMessage({ type: 'failed', id: job.id, cancelled: true, message: 'Cancelled.' })
      continue
    }
    try {
      const style = voices.get(job.voice)
      if (!synthesize || !style) throw new Error('The voice is not loaded.')
      const { samples } = await synthesize({ text: job.text, language: voiceLanguage(job.voice), style, speed: job.speed })
      const copy = samples.slice()
      postMessage({ type: 'audio', id: job.id, samples: copy.buffer }, [copy.buffer])
    } catch (cause) {
      postMessage({ type: 'failed', id: job.id, message: String(cause?.message ?? cause) })
    }
  }
  cancelled.clear()
  pumping = false
}

self.onmessage = async event => {
  const message = event.data
  if (message?.type === 'init') {
    try {
      synthesize = await loadRuntime(message.files)
      postMessage({ type: 'ready' })
    } catch (cause) {
      postMessage({ type: 'error', message: String(cause?.message ?? cause) })
    }
  } else if (message?.type === 'voice') {
    voices.set(message.id, new Float32Array(message.table))
  } else if (message?.type === 'synth') {
    queue.push(message)
    void pump()
  } else if (message?.type === 'cancel') {
    for (const id of message.ids ?? []) cancelled.add(id)
  }
}

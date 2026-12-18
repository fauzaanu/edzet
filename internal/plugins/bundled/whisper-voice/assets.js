// Downloaded runtime, tokenizer and Whisper model files in api.data (global scope).
// Mirrors internal/plugins/bundled/read-aloud/assets.js: SHA-256 verified on
// download and before read; damaged files are deleted automatically.
import {
  ALL_PINNED_FILES,
  MODELS,
  RUNTIME_FILES,
  TOKENIZERS,
  filesForModel,
  modelById,
} from './models.js'

const hex = buffer => Array.from(new Uint8Array(buffer), byte => byte.toString(16).padStart(2, '0')).join('')
const sha256 = async bytes => hex(await crypto.subtle.digest('SHA-256', bytes))

export const formatBytes = bytes =>
  bytes >= 1048576 ? (bytes / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(bytes / 1024)) + ' KB'

/**
 * @param {{ data: any, net: any }} api Plugin API (uses `api.data` and `api.net`).
 * @param {{ runtime?: typeof RUNTIME_FILES, tokenizers?: typeof TOKENIZERS, models?: typeof MODELS, digest?: (bytes: Uint8Array) => Promise<string> }} [options]
 */
export function createStore(
  api,
  { runtime = RUNTIME_FILES, tokenizers = TOKENIZERS, models = MODELS, digest = sha256 } = {},
) {
  const resolveModel = id => models.find(item => item.id === id) ?? models[0]
  const neededFor = modelId => {
    const model = resolveModel(modelId)
    const tok = tokenizers[model.tokenizerId]
    return [...runtime, ...(tok ? [tok] : []), model.encoder, model.decoder]
  }
  const known = [
    ...runtime,
    ...Object.values(tokenizers),
    ...models.flatMap(model => [model.encoder, model.decoder]),
  ]
  const present = async file => {
    const entry = await api.data.stat(file.path)
    return !!entry && !entry.isDir && entry.size === file.size
  }
  const installedFromList = async files => {
    if (typeof api.data.list === 'function') {
      const entries = await api.data.list('', { recursive: true })
      const byPath = new Map()
      for (const entry of entries ?? []) {
        if (entry && !entry.isDir) byPath.set(entry.path, entry.size)
      }
      return files.map(file => byPath.get(file.path) === file.size)
    }
    return Promise.all(files.map(present))
  }

  return {
    runtime,
    models,
    neededFor,
    /** Files required for `modelId` that are not yet on disk. */
    async missing(modelId) {
      const wanted = neededFor(modelId)
      const flags = await installedFromList(wanted)
      return wanted.filter((_file, index) => !flags[index])
    },
    /** Storage summary across runtime, tokenizers and all models. */
    async status() {
      const flags = await installedFromList(known)
      const installedSet = new Set(known.filter((_file, index) => flags[index]))
      const runtimeReady = runtime.every(file => installedSet.has(file))
      const installedModels = models
        .filter(model => {
          const tok = tokenizers[model.tokenizerId]
          return runtimeReady && (!tok || installedSet.has(tok)) && installedSet.has(model.encoder) && installedSet.has(model.decoder)
        })
        .map(model => model.id)
      const bytes = [...installedSet].reduce((sum, file) => sum + file.size, 0)
      const defaultTotal = neededFor(models[0]?.id).reduce((sum, file) => sum + file.size, 0)
      return {
        runtimeReady,
        ready: installedModels.length > 0,
        installedModels,
        bytes,
        files: installedSet.size,
        defaultDownloadBytes: defaultTotal,
      }
    },
    /** Downloads files sequentially into global `api.data`, checking SHA-256 in Go. */
    async download(files, { signal, progress } = {}) {
      const total = files.reduce((sum, file) => sum + file.size, 0) || 1
      let done = 0
      for (const file of files) {
        if (signal?.aborted) throw new DOMException('The download was cancelled.', 'AbortError')
        progress?.({ label: file.label, fraction: done / total })
        await api.net.downloadToData({
          url: file.url,
          path: file.path,
          scope: 'global',
          expectedSha256: file.sha256,
          signal,
          onProgress: step =>
            progress?.({
              label: file.label,
              fraction: Math.min(1, (done + Math.min(step.received, file.size)) / total),
            }),
        })
        done += file.size
      }
      progress?.({ label: '', fraction: 1 })
    },
    /** Reads a file and verifies its pinned SHA-256, removing damaged files automatically. */
    async read(file) {
      const bytes = await api.data.readBytes(file.path)
      if (bytes.length !== file.size || (await digest(bytes)) !== file.sha256) {
        await api.data.delete(file.path).catch(() => undefined)
        throw new Error(file.label + ' is damaged and was removed. Download it again.')
      }
      return bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength
        ? bytes.buffer
        : bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength)
    },
    /** Reads and verifies all files required to initialize `modelId`. */
    async readModelBundle(modelId) {
      const model = resolveModel(modelId)
      const [ort, wasm, tokenizer, encoder, decoder] = await Promise.all([
        this.read(runtime[0]),
        this.read(runtime[1]),
        this.read(tokenizers[model.tokenizerId]),
        this.read(model.encoder),
        this.read(model.decoder),
      ])
      return { modelId: model.id, ort, wasm, tokenizer, encoder, decoder }
    },
    /** Verifies every installed file against its pinned SHA-256 and removes damaged ones. */
    async verify({ progress } = {}) {
      const result = { checked: 0, removed: [] }
      for (const [index, file] of known.entries()) {
        const entry = await api.data.stat(file.path)
        if (!entry) continue
        progress?.({ label: file.label, fraction: index / known.length })
        result.checked++
        const ok = entry.size === file.size && (await digest(await api.data.readBytes(file.path))) === file.sha256
        if (!ok) {
          await api.data.delete(file.path).catch(() => undefined)
          result.removed.push(file.label)
        }
      }
      return result
    },
    /** Removes a single model's encoder and decoder weights (keeping shared runtime/tokenizer). */
    async removeModel(modelId) {
      const model = resolveModel(modelId)
      await api.data.delete(model.encoder.path).catch(() => undefined)
      await api.data.delete(model.decoder.path).catch(() => undefined)
    },
    /** Removes all downloaded runtime, tokenizer and model files. */
    async removeAll() {
      for (const dir of ['runtime', 'tokenizers', 'models']) {
        await api.data.delete(dir, { recursive: true }).catch(() => undefined)
      }
    },
  }
}

export { ALL_PINNED_FILES, filesForModel, modelById }

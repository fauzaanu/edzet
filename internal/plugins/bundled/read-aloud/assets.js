// The downloaded engine files of Read Aloud: what is installed, downloading
// what is missing, checking it and deleting it. Everything lives in the
// plugin's own data on this computer (api.data, global scope); nothing is
// bundled with Edzet and nothing goes into the vault.
import { RUNTIME_FILES, VOICES } from './kokoro.js'

const hex = buffer => Array.from(new Uint8Array(buffer), byte => byte.toString(16).padStart(2, '0')).join('')
const sha256 = async bytes => hex(await crypto.subtle.digest('SHA-256', bytes))

export const formatBytes = bytes => bytes >= 1048576 ? (bytes / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(bytes / 1024)) + ' KB'

/**
 * @param {{ data: any, net: any }} api The plugin API (its data and net parts are used).
 * @param {{ runtime?: typeof RUNTIME_FILES, voices?: typeof VOICES, digest?: (bytes: Uint8Array) => Promise<string> }} [options]
 */
export function createStore(api, { runtime = RUNTIME_FILES, voices = VOICES, digest = sha256 } = {}) {
  const voiceFile = id => voices.find(item => item.id === id) ?? voices[0]
  const present = async file => {
    const entry = await api.data.stat(file.path)
    return !!entry && !entry.isDir && entry.size === file.size
  }
  const known = [...runtime, ...voices]

  return {
    runtime,
    voiceFile,
    /** The files a voice needs that are not on disk yet. */
    async missing(voiceId) {
      const wanted = [...runtime, voiceFile(voiceId)]
      const flags = await Promise.all(wanted.map(present))
      return wanted.filter((_file, index) => !flags[index])
    },
    /** What is on disk: whether the engine is complete, which voices are there and how much space it takes. */
    async status() {
      const flags = await Promise.all(known.map(present))
      const installed = known.filter((_file, index) => flags[index])
      return {
        ready: runtime.every(file => installed.includes(file)),
        voices: voices.filter(file => installed.includes(file)).map(file => file.id),
        bytes: installed.reduce((sum, file) => sum + file.size, 0),
        files: installed.length,
        downloadBytes: runtime.reduce((sum, file) => sum + file.size, 0) + voices[0].size,
      }
    },
    /**
     * Downloads files one after another, straight to disk. Go checks each
     * SHA-256 and keeps nothing that does not match.
     * @param {{ signal?: AbortSignal, progress?: (step: { label: string, fraction: number }) => void }} [options]
     */
    async download(files, { signal, progress } = {}) {
      const total = files.reduce((sum, file) => sum + file.size, 0) || 1
      let done = 0
      for (const file of files) {
        if (signal?.aborted) throw new DOMException('The download was cancelled.', 'AbortError')
        progress?.({ label: file.label, fraction: done / total })
        await api.net.downloadToData({ url: file.url, path: file.path, scope: 'global', expectedSha256: file.sha256, signal,
          onProgress: step => progress?.({ label: file.label, fraction: Math.min(1, (done + Math.min(step.received, file.size)) / total) }) })
        done += file.size
      }
      progress?.({ label: '', fraction: 1 })
    },
    /** A file's bytes, only if they still match the pinned SHA-256. A damaged file is deleted. */
    async read(file) {
      const bytes = await api.data.readBytes(file.path)
      if (bytes.length !== file.size || await digest(bytes) !== file.sha256) {
        await api.data.delete(file.path).catch(() => undefined)
        throw new Error(file.label + ' is damaged and was removed. Download it again.')
      }
      return bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength ? bytes.buffer
        : bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength)
    },
    /** Checks every installed file against its SHA-256 and deletes the ones that fail. */
    async verify({ progress } = {}) {
      const result = { checked: 0, removed: [] }
      for (const [index, file] of known.entries()) {
        const entry = await api.data.stat(file.path)
        if (!entry) continue
        progress?.({ label: file.label, fraction: index / known.length })
        result.checked++
        const ok = entry.size === file.size && await digest(await api.data.readBytes(file.path)) === file.sha256
        if (!ok) {
          await api.data.delete(file.path)
          result.removed.push(file.label)
        }
      }
      return result
    },
    /** Deletes every downloaded file. */
    async remove() {
      for (const dir of ['runtime', 'models', 'voices']) {
        await api.data.delete(dir, { recursive: true }).catch(() => undefined)
      }
    },
  }
}

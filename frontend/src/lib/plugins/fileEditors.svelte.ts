import { errorCode, errorMessage } from '../api/errors'
import { preserveChatFocusInContainer } from '../ai/chatFocus'
import { exportCustom } from '../api/exports'
import { base64ToBytes, bytesToBase64, pluginHost, type PluginInfo } from '../api/plugins'
import { workspace } from '../api/workspace'
import type { PluginVaultFile } from '../../../bindings/edzet/internal/app'
import type { FileFormatSpec, PluginFileEditorInstance, PluginFileEditorRegistration, PluginFileHandle } from './types'

export type { PluginVaultFile }

export interface FileEditorEntry {
  key: string
  pluginId: string
  spec: FileFormatSpec
  writable: boolean
  handler: PluginFileEditorRegistration
  read(path: string): Promise<{ file: PluginVaultFile; base64: string }>
  write(path: string, data: Uint8Array, expected: string): Promise<PluginVaultFile>
  create(path: string): Promise<PluginVaultFile>
  move(file: PluginVaultFile, to: string): Promise<PluginVaultFile>
  remove(file: PluginVaultFile): Promise<void>
}

function bytes(value: string | Uint8Array): Uint8Array {
  if (typeof value === 'string') return new TextEncoder().encode(value)
  if (!(value instanceof Uint8Array)) throw new TypeError('Return text or a Uint8Array to save this file.')
  return value.slice()
}

function encode(data: Uint8Array) {
  if (data.length > 16 * 1024 * 1024) throw new Error('Plugin files are limited to 16 MiB.')
  return bytesToBase64(data)
}

function sameBytes(a: Uint8Array, b: Uint8Array) {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false
  return true
}

class FileEditors {
  entries = $state.raw<FileEditorEntry[]>([])
  active = $state.raw<VaultFileEditor | null>(null)
  files = $state.raw<PluginVaultFile[]>([])
  project = $state('')
  private request = 0
  private pending = new Set<FileEditorEntry>()

  find(file: PluginVaultFile) {
    return this.entries.find(entry => entry.pluginId === file.pluginId && entry.spec.id === file.formatId)
  }

  register(plugin: PluginInfo, token: string, id: string, handler: PluginFileEditorRegistration, report: (error: string) => void) {
    const declared = plugin.fileFormats?.find(format => format.id === id)
    if (!declared?.extensions?.length) throw new Error('Declare "' + id + '" in fileFormats before registering an editor.')
    if (typeof handler?.mount !== 'function') throw new Error('A file editor needs a mount function.')
    const spec = { ...declared, extensions: [...declared.extensions] }
    for (const other of [...this.entries, ...this.pending]) {
      const conflict = spec.extensions.find(ext => other.spec.extensions.some(owned => ext.endsWith(owned) || owned.endsWith(ext)))
      if (conflict) {
        const reason = conflict + ' is already handled by ' + other.pluginId + '. Disable that editor or choose another extension.'
        report(reason)
        throw new Error(reason)
      }
    }

    // The session stays inside host closures. No file handle accepts a path.
    const entry: FileEditorEntry = {
      key: plugin.id + ':' + id, pluginId: plugin.id, spec, handler,
      writable: !!plugin.permissions?.includes('workspace:write'),
      read: path => pluginHost.ReadVaultFile(token, id, path),
      write: (path, data, expected) => pluginHost.SaveVaultFile(token, id, path, encode(data), expected),
      async create(path) {
        const name = path.split('/').pop()!
        const content = handler.createInitialContent ? await handler.createInitialContent({
          path, name, formatId: id, extension: spec.defaultExtension, binary: !!spec.binary,
        }) : ''
        return pluginHost.CreateVaultFile(token, id, path, encode(bytes(content)))
      },
      move: (file, to) => pluginHost.MoveVaultFile(token, id, file.path, to, file.revision),
      remove: file => pluginHost.DeleteVaultFile(token, id, file.path, file.revision),
    }
    this.pending.add(entry)
    let removed = false
    const claimed = pluginHost.RegisterFileFormat(token, id).then(() => {
      this.pending.delete(entry)
      if (!removed) this.entries = [...this.entries, entry]
      return true
    }, cause => {
      this.pending.delete(entry)
      if (!removed) report(errorMessage(cause))
      return false
    })
    return () => {
      removed = true
      this.pending.delete(entry)
      this.entries = this.entries.filter(item => item !== entry)
      if (this.active?.owner === entry) void this.active.suspend()
      void claimed.then(ok => {
        if (ok) return pluginHost.UnregisterFileFormat(token, id)
      }).catch(() => { /* Session revocation also drops all its bindings. */ })
    }
  }

  watch(project: string, report: (message: string) => void) {
    if (this.project !== project) this.files = []
    this.project = project
    if (!project) return
    // Never queue scans behind a slow volume or let an old response replace a new list.
    let stopped = false
    let timer: ReturnType<typeof setTimeout>
    const refresh = async () => {
      try { await this.refresh() }
      catch (cause) { if (!stopped) report(errorMessage(cause)) }
      if (!stopped) timer = setTimeout(refresh, 2500)
    }
    void refresh()
    return () => { stopped = true; clearTimeout(timer); this.request++ }
  }

  invalidateRefresh() {
    this.request++
  }

  async refresh() {
    if (!this.project) return
    const request = ++this.request
    const files = await workspace.ListPluginFiles(this.project)
    if (request !== this.request) return
    this.files = files ?? []
    const active = this.active
    if (active && active.project === this.project) active.externalChange(this.files.find(file => file.path === active.file.path)?.revision ?? '')
  }

  select(file: PluginVaultFile) {
    this.active?.dispose()
    this.active = new VaultFileEditor(file, this.project)
  }

  close() {
    if (!this.active) return
    void workspace.SetPluginFileOpen(false).catch(() => {})
    this.active.dispose()
    this.active = null
  }
}

export const fileEditors = new FileEditors()

/** One mount and one revision at a time. The draft belongs to the plugin until
 * it serializes successfully. Failed saves never replace its DOM or snapshot. */
export class VaultFileEditor {
  file = $state.raw<PluginVaultFile>()!
  owner = $state.raw<FileEditorEntry>()
  dirty = $state(false)
  saving = $state(false)
  loading = $state(false)
  savedNotice = $state(false)
  error = $state('')
  conflict = $state(false)
  unavailable = $state(true)
  private container?: HTMLElement
  private controller?: AbortController
  private instance?: PluginFileEditorInstance
  private listeners = new Set<(revision: string) => void>()
  private loaded = new Uint8Array()
  private edits = 0
  private pending?: Promise<boolean>
  private writePending?: Promise<PluginVaultFile>
  private external?: string
  private recovery?: Uint8Array
  private captureWrite?: (data: Uint8Array) => void
  private suspending = false
  private override?: string
  private writes = 0
  private writeStartEdits = -1
  private savedTimer?: ReturnType<typeof setTimeout>

  readonly project: string

  constructor(file: PluginVaultFile, project: string) {
    this.file = file
    this.project = project
  }

  get binding() {
    return this.project === fileEditors.project ? fileEditors.find(this.file) : undefined
  }

  private clearSavedNotice() {
    clearTimeout(this.savedTimer)
    this.savedTimer = undefined
    this.savedNotice = false
  }

  private flashSavedNotice() {
    clearTimeout(this.savedTimer)
    this.savedNotice = true
    this.savedTimer = setTimeout(() => {
      this.savedTimer = undefined
      this.savedNotice = false
    }, 1800)
  }

  private fail(cause: unknown) {
    this.clearSavedNotice()
    this.error = errorMessage(cause)
    if (errorCode(cause) === 'conflict') this.conflict = true
  }

  private accept(file: PluginVaultFile, data: Uint8Array) {
    this.file = file
    this.loaded = new Uint8Array(data)
    this.error = ''
    this.conflict = false
    this.external = undefined
    if (this.project === fileEditors.project) {
      fileEditors.invalidateRefresh()
      fileEditors.files = fileEditors.files.map(old => old.path === file.path ? file : old)
    }
  }

  private handle(signal: AbortSignal): PluginFileHandle {
    const current = this
    const check = () => signal.throwIfAborted()
    const write = async (data: Uint8Array, expected = current.file.revision) => {
      check()
      const snapshot = bytes(data)
      if (current.captureWrite) {
        current.captureWrite(snapshot)
        return { revision: current.file.revision, size: data.length, modTime: current.file.modTime }
      }
      if (!current.owner || current.binding !== current.owner) throw new Error('The editor session ended.')
      const file = await current.write(snapshot, current.override ?? expected)
      return { revision: file.revision, size: file.size, modTime: file.modTime }
    }
    const { path, name, extension, formatId } = this.file
    return Object.freeze({
      path, name, extension, formatId, binary: !!this.owner?.spec.binary,
      get revision() { return current.file.revision },
      async readBytes() { check(); return current.loaded.slice() },
      async readText() { check(); return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(current.loaded) },
      writeBytes: write,
      writeText: (text: string, expected?: string) => write(bytes(text), expected),
    })
  }

  async mount(container: HTMLElement) {
    this.container = container
    const entry = this.binding
    if (!entry || this.loading) return
    this.dispose()
    this.owner = entry
    this.loading = true
    this.error = ''
    const { signal } = this.controller = new AbortController()
    try {
      const result = await entry.read(this.file.path)
      if (signal.aborted || entry !== this.binding) return
      this.accept(result.file, base64ToBytes(result.base64))
      this.unavailable = false
      const instance = await preserveChatFocusInContainer(container, () => entry.handler.mount(container, {
        file: this.handle(signal), signal,
        setDirty: dirty => {
          if (signal.aborted || (this.captureWrite && !dirty)) return
          if (dirty) this.edits++
          this.dirty = dirty
        },
        requestSave: () => signal.aborted ? Promise.resolve(false) : this.save(),
        onExternalChange: fn => {
          if (!signal.aborted) this.listeners.add(fn)
          return () => { this.listeners.delete(fn) }
        },
      }), signal)
      if (signal.aborted) instance?.dispose?.()
      else this.instance = instance || undefined
    } catch (cause) {
      if (!signal.aborted) {
        this.fail(cause)
        if (!this.dirty) this.dispose()
      }
    } finally {
      if (!signal.aborted) this.loading = false
    }
  }

  externalChange(revision: string) {
    if (this.saving || this.loading || this.writePending || this.unavailable || revision === this.external) return
    if (revision === this.file.revision) return
    this.external = revision
    this.conflict = true
    this.error = revision ? 'This file changed on disk.' : 'This file was moved or removed.'
    for (const notify of this.listeners) {
      try { notify(revision) } catch (cause) { this.fail(cause) }
    }
  }

  private async write(data: Uint8Array, expected: string) {
    const edits = this.edits
    this.writeStartEdits = edits
    const owner = this.binding
    if (!owner?.writable) throw new Error('Enable the file editor with workspace:write to save.')
    if (this.writePending) throw new Error('A write is already in progress.')
    if (this.project === fileEditors.project) fileEditors.invalidateRefresh()
    try {
      const result = await (this.writePending = owner.write(this.file.path, data, expected))
      this.accept(result, data)
      this.writes++
      if (this.edits === edits && !this.saving) this.dirty = false
      return result
    } catch (cause) {
      this.dirty = true
      this.fail(cause)
      throw cause
    } finally {
      this.writePending = undefined
    }
  }

  /** Save commands coalesce. An edit made during serialization keeps the draft
   * dirty; edits arriving during async disk I/O retry once and settle cleanly
   * for continuously updating live canvases such as games. */
  save(overwrite = false): Promise<boolean> {
    if (this.pending) return this.pending
    if (this.saving || this.suspending) return Promise.resolve(false)
    if (this.writePending) return this.writePending.then(() => !this.dirty, () => false)
    if (this.dirty && this.loading) return Promise.resolve(false)
    if (!this.dirty) return Promise.resolve(true)
    this.saving = true
    this.pending = this.commit(overwrite).catch(cause => {
      this.dirty = true
      this.fail(cause)
      return false
    }).finally(() => {
      this.pending = undefined
      this.override = undefined
      this.saving = false
    })
    return this.pending
  }

  private async commit(overwrite: boolean) {
    if (overwrite) {
      const entry = this.binding
      if (!entry) throw new Error('Enable the file editor to overwrite this file.')
      this.override = (await entry.read(this.file.path)).file.revision
    }
    if (this.recovery || this.instance?.serialize) {
      for (let pass = 0; pass < 2; pass++) {
        const editsBeforeCapture = this.edits
        const data = await this.capture()
        const editedDuringCapture = this.edits !== editsBeforeCapture
        if (pass === 0 || !sameBytes(data, this.loaded)) {
          await this.write(data, this.override ?? this.file.revision)
        }
        this.recovery = undefined
        this.override = undefined
        if (editedDuringCapture) {
          this.dirty = true
          return false
        }
        if (this.edits === editsBeforeCapture || pass === 1) {
          this.dirty = false
          this.flashSavedNotice()
          return true
        }
      }
    } else if (this.instance?.save) {
      for (let pass = 0; pass < 2; pass++) {
        const editsBeforeSave = this.edits
        const before = this.writes
        this.writeStartEdits = -1
        await this.instance.save()
        if (before === this.writes) throw new Error('The editor did not write any changes.')
        this.override = undefined
        if (this.edits === editsBeforeSave) {
          this.dirty = false
          this.flashSavedNotice()
          return true
        }
        if (this.writeStartEdits !== editsBeforeSave) {
          this.dirty = true
          return false
        }
        if (pass === 1) {
          this.dirty = false
          this.flashSavedNotice()
          return true
        }
      }
    } else {
      throw new Error('This editor did not provide a save handler.')
    }
    this.dirty = false
    this.flashSavedNotice()
    return true
  }

  private async capture() {
    if (this.recovery) return this.recovery
    if (this.instance?.serialize) return bytes(await this.instance.serialize())
    // A save-only editor can still produce a recovery copy. Intercept the
    // handle write locally, without attempting I/O through a revoked session.
    let copy: Uint8Array | undefined
    this.captureWrite = data => { copy = data }
    try {
      await this.instance?.save?.()
      if (!copy) throw new Error('The editor could not produce a recovery copy.')
      return copy
    } finally {
      this.captureWrite = undefined
    }
  }

  async suspend() {
    if (!this.owner || this.suspending) return
    this.suspending = true
    this.loading = true
    try {
      if (this.pending) await this.pending
      if (this.writePending) await this.writePending.catch(() => {})
      if (this.dirty) {
        const edits = this.edits
        const recovery = await this.capture()
        if (edits !== this.edits) throw new Error('Changes arrived while the editor was stopping. Save a copy to keep them.')
        this.recovery = recovery
        this.error = 'The editor stopped. Save a copy or enable the plugin and retry.'
      }
      this.dispose()
    } catch (cause) {
      // The only draft may still be in the DOM. Revoke the handle but keep
      // that editor available for a later serialization attempt.
      this.controller?.abort()
      this.listeners.clear()
      this.fail(cause)
    } finally {
      this.suspending = false
      this.loading = false
    }
  }

  async saveCopy() {
    if (this.saving || this.suspending) return false
    this.saving = true
    const edits = this.edits
    try {
      const data = await this.capture()
      const { name, extension } = this.file
      const suffix = /\.[a-z0-9]{1,10}$/i.test(extension) ? extension : extension + '.bin'
      const result = await exportCustom(name.slice(0, -extension.length) + ' copy' + suffix, encode(data))
      if (result.cancelled || !result.path || edits !== this.edits) return false
      this.dirty = false
      return true
    } catch (cause) {
      this.fail(cause)
      return false
    } finally { this.saving = false }
  }

  async reload() {
    const entry = this.binding
    if (!entry || !this.container || this.saving || this.loading) return
    const controller = this.controller
    this.loading = true
    try {
      const result = await entry.read(this.file.path)
      if (controller !== this.controller || entry !== this.binding || fileEditors.active !== this) return
      const data = base64ToBytes(result.base64)
      if (this.instance?.reload && this.owner === entry) {
        await this.instance.reload(data.slice(), result.file.revision)
        this.accept(result.file, data)
        this.dirty = false
      } else {
        this.loading = false
        this.dirty = false
        this.recovery = undefined
        await this.mount(this.container)
      }
    } catch (cause) { this.fail(cause) }
    finally { this.loading = false }
  }

  dispose() {
    this.clearSavedNotice()
    this.controller?.abort()
    this.listeners.clear()
    const instance = this.instance
    this.instance = this.owner = undefined
    this.unavailable = true
    this.loading = false
    try { instance?.dispose?.() } catch (cause) { this.fail(cause) }
    this.container?.replaceChildren()
  }
}

import { tick } from 'svelte'
import { errorMessage } from '../api/errors'
import { onRecorderEvent, recorderRpc as rpc } from './rpc'
import { startTelemetry } from './telemetry'
import type {
  AutoTrimOptions, Capabilities, CutsSpec, ExportJob, ExportRequest, PermissionStatus,
  RecorderState, StartOptions, TakeDetail, TakeSummary,
} from './types'

type Preferences = Required<Pick<StartOptions, 'desktopAudio' | 'desktopAudioScope' | 'microphone' | 'fps'>>
const preferenceKey = 'edzet.recorder.preferences'

function readPreferences(): Preferences {
  let saved: Partial<Preferences> = {}
  try { saved = JSON.parse(localStorage.getItem(preferenceKey) ?? '{}') ?? {} }
  catch { /* Use defaults. */ }
  return {
    desktopAudio: saved.desktopAudio !== false,
    desktopAudioScope: saved.desktopAudioScope === 'all' ? 'all' : 'edzet',
    microphone: saved.microphone === true,
    fps: saved.fps === 30 ? 30 : 60,
  }
}

const idle: RecorderState = { state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }

class RecorderStore {
  capabilities = $state<Capabilities | null>(null)
  permissions = $state<PermissionStatus | null>(null)
  state = $state<RecorderState>(idle)
  takes = $state<TakeSummary[]>([])
  activeTake = $state<TakeDetail | null>(null)
  exportJob = $state<ExportJob | null>(null)
  preferences = $state(readPreferences())
  error = $state('')
  starting = $state(false)
  private pending = $state(0)
  get busy() { return this.pending > 0 }

  private subscriptions: (() => void)[] = []
  private stopTelemetry?: ReturnType<typeof startTelemetry>
  private mediaStartMs = 0
  private selection = 0

  setPreferences(patch: Partial<Preferences>) {
    Object.assign(this.preferences, patch)
    try { localStorage.setItem(preferenceKey, JSON.stringify(this.preferences)) }
    catch { /* Session-only preferences. */ }
  }

  private async run<T>(action: () => Promise<T>) {
    if (!this.pending) this.error = ''
    this.pending++
    try { return await action() }
    catch (cause) { this.error = errorMessage(cause) }
    finally { this.pending-- }
  }

  async init() {
    if (this.subscriptions.length) return
    this.subscriptions = [
      onRecorderEvent('recorder:state', state => {
        const finished = state.state === 'idle' && this.state.state !== 'idle'
        this.transition(state)
        if (finished) void this.loadTakes()
      }),
      onRecorderEvent('recorder:export_progress', job => { this.exportJob = job }),
    ]
    await Promise.all([this.refreshCapabilities(), this.loadTakes()])
  }

  dispose() {
    for (const unsubscribe of this.subscriptions.splice(0)) unsubscribe()
    this.transition(idle)
    this.selection++
    this.activeTake = null
    this.takes = []
    this.exportJob = null
    this.permissions = null
    this.capabilities = null
  }

  private transition(next: RecorderState) {
    const changed = this.state.takeId !== next.takeId || this.state.state !== next.state
    this.state = next
    if (!changed) return
    void this.stopTelemetry?.(next.state === 'finalizing' ? this.mediaStartMs : undefined)
    this.mediaStartMs = next.elapsedMs
    this.stopTelemetry = next.state === 'recording' && next.takeId
      ? startTelemetry(next.takeId, rpc.SyncClock, rpc.IngestMarkers) : undefined
  }

  refreshCapabilities() { return this.run(async () => this.capabilities = await rpc.GetCapabilities()) }
  refreshPermissions() { return this.run(async () => this.permissions = await rpc.CheckPermissions()) }
  openPermissionsSettings() { return this.run(rpc.OpenScreenRecordingSettings) }

  startRecording(opts: Partial<StartOptions> = {}) {
    if (this.starting || this.state.state !== 'idle') return
    return this.run(async () => {
      const options = { ...this.preferences, ...opts }
      this.starting = true
      try {
        // Remove the trigger and open popover before native capture begins.
        await tick()
        const take = await rpc.StartRecording(options)
        if (this.state.state === 'idle') {
          this.transition({ ...idle, state: 'recording', takeId: take.takeId, desktopAudio: take.desktopAudio,
            desktopAudioScope: take.desktopAudioScope, microphone: take.microphone })
        }
        return take
      } finally { this.starting = false }
    })
  }

  pauseRecording() { return this.run(async () => this.transition(await rpc.PauseRecording())) }
  resumeRecording() { return this.run(async () => this.transition(await rpc.ResumeRecording())) }
  stopRecording() {
    return this.run(async () => {
      const before = this.state
      await this.stopTelemetry?.()
      this.stopTelemetry = undefined
      try {
        const take = await rpc.StopRecording()
        this.transition(idle)
        this.selection++
        this.activeTake = take
        await this.loadTakes()
        return take
      } catch (cause) {
        if (this.state === before && before.takeId && before.state === 'recording') {
          this.stopTelemetry = startTelemetry(before.takeId, rpc.SyncClock, rpc.IngestMarkers)
        }
        throw cause
      }
    })
  }
  cancelRecording() {
    return this.run(async () => {
      await rpc.CancelRecording()
      this.transition(idle)
      await this.loadTakes()
    })
  }
  dropManualMarker(label = '') { return this.run(() => rpc.DropManualMarker(label)) }

  loadTakes() { return this.run(async () => this.takes = await rpc.ListTakes() ?? []) }
  selectTake(id: string) {
    const selection = ++this.selection
    return this.run(async () => {
      const take = await rpc.GetTake(id)
      if (!take.previewUrl && take.meta.status === 'ready') take.previewUrl = await rpc.GetPreviewURL(id)
      if (selection === this.selection) this.activeTake = take
      return take
    })
  }

  private updateCuts(id: string, action: () => Promise<CutsSpec>) {
    return this.run(async () => {
      const cuts = await action()
      if (this.activeTake?.meta.takeId === id) this.activeTake.cuts = cuts
      return cuts
    })
  }
  saveCuts(id: string, cuts: CutsSpec) { return this.updateCuts(id, () => rpc.SaveCuts(id, cuts)) }
  autoTrim(id: string, opts: AutoTrimOptions = {}) { return this.updateCuts(id, () => rpc.AutoTrim(id, opts)) }
  generateCamera(id: string, aspectRatio: string, mode: string) {
    return this.run(async () => {
      const camera = await rpc.GenerateCamera(id, aspectRatio, mode)
      if (this.activeTake?.meta.takeId === id) this.activeTake.cuts.camera = camera
      return camera
    })
  }
  startExport(req: ExportRequest) {
    return this.run(async () => {
      const job = await rpc.StartExport(req)
      if (this.exportJob?.jobId !== job.jobId) this.exportJob = job
      return job
    })
  }
  cancelExport() {
    const job = this.exportJob
    if (job?.status === 'running') return this.run(() => rpc.CancelExport(job.jobId))
  }
  deleteTake(id: string) {
    return this.run(async () => {
      await rpc.DeleteTake(id)
      this.selection++
      if (this.activeTake?.meta.takeId === id) this.activeTake = null
      this.takes = this.takes.filter(take => take.takeId !== id)
    })
  }
  revealFile(path: string) { return this.run(() => rpc.RevealFile(path)) }
}

export const recorderStore = new RecorderStore()

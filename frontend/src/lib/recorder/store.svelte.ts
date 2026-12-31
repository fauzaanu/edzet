import { voice } from '../voice/voiceController.svelte'
import { errorMessage } from '../api/errors'
import { onRecorderEvent, recorderRpc as rpc } from './rpc'
import { startTelemetry } from './telemetry'
import type {
  AutoTrimOptions, Capabilities, CutsSpec, ExportJob, ExportRequest, PermissionRequest,
  PermissionStatus, RecorderState, StartOptions, TakeDetail, TakeSummary,
} from './types'

type Preferences = Required<Pick<StartOptions, 'desktopAudio' | 'desktopAudioScope' | 'microphone' | 'fps' | 'hideFloatingHud'>>
const preferenceKey = 'edzet.recorder.preferences'

function readPreferences(): Preferences {
  let saved: Partial<Preferences> = {}
  try { saved = JSON.parse(localStorage.getItem(preferenceKey) ?? '{}') ?? {} }
  catch { /* Use defaults. */ }
  return {
    desktopAudio: saved.desktopAudio !== false,
    desktopAudioScope: saved.desktopAudioScope === 'all' ? 'all' : 'edzet',
    microphone: saved.microphone === true,
    hideFloatingHud: saved.hideFloatingHud === true,
    fps: saved.fps === 30 ? 30 : 60,
  }
}

const idle: RecorderState = { state: 'idle', elapsedMs: 0, desktopAudio: false, microphone: false }
const telemetryDrainTimeoutMs = 400
const finalizingPollMs = 1500
export const RECORDER_STATE_EVENT = 'edzet:recorder-state'
export const RECORDER_STATE_REQUEST_EVENT = 'edzet:recorder-state-request'

export interface RecorderStateEventDetail {
  state: RecorderState['state']
  elapsedMs: number
  controlling: boolean
  stopping: boolean
}

function waitBounded(promise: Promise<unknown>, timeoutMs: number): Promise<void> {
  return new Promise(resolve => {
    let settled = false
    const finish = () => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      resolve()
    }
    const timer = setTimeout(finish, timeoutMs)
    ;(timer as { unref?: () => void })?.unref?.()
    void promise.then(finish, finish)
  })
}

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
  stopping = $state(false)
  controlling = $state(false)
  stateError = $state('')
  get voiceMicActive() { return voice.active }
  stateReady = $state(false)
  elapsedDisplayMs = $state(0)
  private elapsedTimer?: ReturnType<typeof setInterval>
  private finalizingTimer?: ReturnType<typeof setInterval>
  private revision = 0
  private session = 0
  private syncing?: Promise<void>
  private pending = $state(0)
  get busy() { return this.pending > 0 }

  private subscriptions: (() => void)[] = []
  private stopTelemetry?: ReturnType<typeof startTelemetry>
  private draining = Promise.resolve()
  private mediaStartMs = 0
  private selection = 0
  private lastEmittedStateKey = ''
  private readonly onStateRequest = () => { this.emitState(true) }

  private emitState(force = false) {
    const elapsedSec = Math.max(0, Math.floor(this.elapsedDisplayMs / 1000))
    const key = `${this.state.state}:${elapsedSec}:${this.controlling ? 1 : 0}:${this.stopping ? 1 : 0}`
    if (!force && key === this.lastEmittedStateKey) return
    this.lastEmittedStateKey = key
    if (typeof globalThis.dispatchEvent !== 'function' || typeof CustomEvent !== 'function') return
    const detail: RecorderStateEventDetail = {
      state: this.state.state,
      elapsedMs: elapsedSec * 1000,
      controlling: this.controlling,
      stopping: this.stopping,
    }
    globalThis.dispatchEvent(new CustomEvent<RecorderStateEventDetail>(RECORDER_STATE_EVENT, { detail }))
  }

  setPreferences(patch: Partial<Preferences>) {
    Object.assign(this.preferences, patch)
    try { localStorage.setItem(preferenceKey, JSON.stringify(this.preferences)) }
    catch { /* Session-only preferences. */ }
  }

  private async run<T>(action: (current: () => boolean) => Promise<T>) {
    const session = this.session
    const current = () => session === this.session
    if (!this.pending) this.error = ''
    this.pending++
    try {
      const result = await action(current)
      if (current()) return result
    } catch (cause) {
      if (current()) this.error = errorMessage(cause)
    } finally {
      if (current()) this.pending--
    }
  }

  async init() {
    if (this.subscriptions.length) return
    const session = ++this.session
    if (typeof globalThis.addEventListener === 'function') {
      globalThis.addEventListener(RECORDER_STATE_REQUEST_EVENT, this.onStateRequest)
    }
    this.subscriptions = [
      () => {
        if (typeof globalThis.removeEventListener === 'function') {
          globalThis.removeEventListener(RECORDER_STATE_REQUEST_EVENT, this.onStateRequest)
        }
      },
      onRecorderEvent('recorder:state', state => { if (session === this.session) this.transition(state) }),
      onRecorderEvent('recorder:export_progress', job => { if (session === this.session) this.exportJob = job }),
    ]
    await Promise.all([this.syncState(), this.refreshCapabilities(), this.refreshPermissions(), this.loadTakes()])
  }

  dispose() {
    for (const unsubscribe of this.subscriptions.splice(0)) unsubscribe()
    this.session++
    this.syncing = undefined
    clearInterval(this.elapsedTimer)
    this.elapsedTimer = undefined
    clearInterval(this.finalizingTimer)
    this.finalizingTimer = undefined
    this.controlling = this.starting = this.stopping = false
    this.transition(idle)
    this.draining = Promise.resolve()
    this.pending = 0
    this.error = this.stateError = ''
    this.drafts.clear()
    this.saves = Promise.resolve(true)
    this.stateReady = false
    this.selection++
    this.activeTake = null
    this.takes = []
    this.exportJob = null
    this.permissions = null
    this.capabilities = null
    this.emitState()
  }

  syncState() {
    // App and the mounted sidebar both receive focus. Share their snapshot.
    if (this.syncing) return this.syncing
    const revision = this.revision
    const session = this.session
    const current = () => session === this.session && this.syncing === request
    const request: Promise<void> = rpc.GetState().then(state => {
      if (current() && revision === this.revision) this.transition(state)
    }, cause => {
      if (current() && revision === this.revision) {
        this.stateReady = false
        this.stateError = errorMessage(cause) || 'Please try again.'
      }
    }).finally(() => {
      if (current()) this.syncing = undefined
    })
    this.syncing = request
    return request
  }

  private transition(next: RecorderState) {
    this.revision++
    this.stateReady = true
    this.stateError = ''
    const changed = this.state.takeId !== next.takeId || this.state.state !== next.state
    if (changed || next.elapsedMs > this.elapsedDisplayMs) {
      clearInterval(this.elapsedTimer)
      this.elapsedTimer = undefined
      this.elapsedDisplayMs = next.elapsedMs
      if (next.state === 'recording') {
        const syncedAt = performance.now()
        const session = this.session
        this.elapsedTimer = setInterval(() => {
          if (session === this.session) {
            this.elapsedDisplayMs = next.elapsedMs + performance.now() - syncedAt
            this.emitState()
          }
        }, 1000)
        ;(this.elapsedTimer as { unref?: () => void })?.unref?.()
      }
    }
    this.state = next
    this.emitState()
    if (next.state === 'finalizing') {
      // Fallback poll in case a WebSocket recorder:state=idle event is dropped
      // under heavy AI agent event traffic (EventHub drops frames on full buffer).
      if (!this.finalizingTimer && this.subscriptions.length) {
        const session = this.session
        this.finalizingTimer = setInterval(() => {
          if (session === this.session && this.state.state === 'finalizing') {
            void this.syncState()
          }
        }, finalizingPollMs)
        ;(this.finalizingTimer as { unref?: () => void })?.unref?.()
      }
    } else if (this.finalizingTimer) {
      clearInterval(this.finalizingTimer)
      this.finalizingTimer = undefined
    }
    if (!changed) {
      if (next.state === 'recording' && next.takeId && !this.stopTelemetry && !this.stopping) {
        this.stopTelemetry = startTelemetry(next.takeId, rpc.SyncClock, rpc.IngestMarkers)
      }
      return
    }
    if (next.state === 'idle' && this.subscriptions.length) void this.loadTakes()
    if (this.stopTelemetry) {
      const stop = this.stopTelemetry
      this.stopTelemetry = undefined
      const stopped = stop(next.state === 'finalizing' ? this.mediaStartMs : undefined)
      this.draining = Promise.all([this.draining, stopped]).then(() => {}, () => {})
    }
    this.mediaStartMs = next.elapsedMs
    this.stopTelemetry = next.state === 'recording' && next.takeId && !this.stopping
      ? startTelemetry(next.takeId, rpc.SyncClock, rpc.IngestMarkers) : undefined
  }

  refreshCapabilities() {
    return this.run(async current => {
      const result = await rpc.GetCapabilities()
      if (current()) this.capabilities = result
      return result
    })
  }
  refreshPermissions() {
    return this.run(async current => {
      const result = await rpc.CheckPermissions()
      if (current()) this.permissions = result
      return result
    })
  }
  requestPermissions(req: Partial<PermissionRequest> = { screen: true }) {
    return this.run(async current => {
      const result = await rpc.RequestPermissions({
        screen: Boolean(req.screen),
        microphone: Boolean(req.microphone),
      })
      if (current()) this.permissions = result
      return result
    })
  }
  openPermissionsSettings(pane: 'screen' | 'microphone' = 'screen') {
    return this.run(async current => {
      await rpc.OpenPermissionSettings(pane)
      if (current()) await this.refreshPermissions()
    })
  }

  private control<T>(action: (current: () => boolean) => Promise<T>) {
    if (this.controlling) return
    this.controlling = true
    this.emitState()
    return this.run(async current => {
      try { return await action(current) }
      catch (cause) {
        if (current()) {
          // A focus snapshot started before the command cannot confirm its outcome.
          this.syncing = undefined
          await this.syncState()
        }
        throw cause
      } finally {
        if (current()) {
          this.controlling = false
          this.emitState()
        }
      }
    })
  }

  startRecording(opts: Partial<StartOptions> = {}) {
    if (!this.stateReady || this.state.state !== 'idle') return
    return this.control(async current => {
      const options = { ...this.preferences, ...opts }
      if (this.capabilities) {
        options.desktopAudio &&= this.capabilities.supportsDesktopAudio
        options.microphone &&= this.capabilities.supportsMicrophone
      }
      if (options.microphone && this.voiceMicActive) {
        throw new Error('Voice dictation is using the microphone. Finish dictation or turn Microphone off before recording.')
      }
      this.starting = true
      try {
        const revision = this.revision
        const take = await rpc.StartRecording(options)
        if (current() && this.state.state === 'idle') {
          if (revision !== this.revision) await this.syncState()
          else this.transition({ ...idle, state: 'recording', takeId: take.takeId, desktopAudio: take.desktopAudio,
            desktopAudioScope: take.desktopAudioScope, microphone: take.microphone, hideFloatingHud: options.hideFloatingHud })
        }
        return take
      } finally { if (current()) this.starting = false }
    })
  }

  private changePause(action: () => Promise<RecorderState>) {
    return this.control(async current => {
      const revision = this.revision
      const state = await action()
      if (!current()) return
      if (revision === this.revision) this.transition(state)
      else if (this.state.state !== state.state) await this.syncState()
    })
  }
  pauseRecording() { return this.changePause(rpc.PauseRecording) }
  resumeRecording() { return this.changePause(rpc.ResumeRecording) }
  stopRecording() {
    return this.control(async current => {
      const before = this.state
      const stopTelemetry = this.stopTelemetry
      this.stopTelemetry = undefined
      this.stopping = true
      this.emitState()
      try {
        // Immediately detach listeners and bound the telemetry drain wait so
        // slow or backed-up IngestMarkers calls under heavy AI agent activity
        // can never hang or block StopRecording.
        const drain = Promise.all([this.draining, stopTelemetry?.()])
        this.draining = drain.then(() => {}, () => {})
        await waitBounded(drain, telemetryDrainTimeoutMs)
        if (!current()) return
        const take = await rpc.StopRecording()
        if (!current()) return
        if (this.state.takeId === before.takeId || this.state.state === 'finalizing') {
          this.transition(idle)
        }
        this.selection++
        this.activeTake = take
        return take
      } finally {
        if (current()) {
          this.stopping = false
          this.emitState()
        }
      }
    })
  }
  cancelRecording() {
    return this.control(async current => {
      const id = this.state.takeId
      await rpc.CancelRecording()
      if (!current()) return
      if (this.state.takeId === id) this.transition(idle)
    })
  }
  dropManualMarker(label = '') { return this.run(() => rpc.DropManualMarker(label)) }

  loadTakes() {
    return this.run(async current => {
      const result = await rpc.ListTakes() ?? []
      if (current()) this.takes = result
      return result
    })
  }
  selectTake(id: string) {
    const selection = ++this.selection
    return this.run(async current => {
      const draft = this.drafts.get(id)
      if (draft) await draft.saved
      if (!current() || selection !== this.selection) return
      const take = await rpc.GetTake(id)
      if (!current() || selection !== this.selection) return
      if (!take.previewUrl && take.meta.status === 'ready') take.previewUrl = await rpc.GetPreviewURL(id)
      if (!current() || selection !== this.selection) return
      this.activeTake = take
      return take
    })
  }

  async analyzeTakeActivity(id: string) {
    const take = this.activeTake
    const analysis = await rpc.AnalyzeTakeActivity(id)
    // A scan can finish after the user has switched takes or reopened this one.
    if (take && take === this.activeTake && take.meta.takeId === analysis.takeId && analysis.categories) {
      take.categories = analysis.categories
    }
    return analysis
  }

  private updateCuts(id: string, action: () => Promise<CutsSpec>) {
    return this.run(async current => {
      const cuts = await action()
      if (current() && this.activeTake?.meta.takeId === id) this.activeTake.cuts = cuts
      return cuts
    })
  }
  // Retain unsaved snapshots across sidebar selections and studio unmounts.
  private drafts = new Map<string, { snapshot: CutsSpec; saved: Promise<boolean> }>()
  private saves = Promise.resolve(true)
  draftFor(id: string) { return this.drafts.get(id) }
  queueSave(snapshot: CutsSpec) {
    const id = snapshot.takeId
    const session = this.session
    if (!this.subscriptions.length) return Promise.resolve(false)
    this.saves = this.saves.then(async () => {
      if (session !== this.session || this.drafts.get(id)?.snapshot !== snapshot) return false
      const saved = await this.saveCuts(id, snapshot)
      if (session !== this.session) return false
      if (saved && this.drafts.get(id)?.snapshot === snapshot) this.drafts.delete(id)
      return !!saved
    })
    this.drafts.set(id, { snapshot, saved: this.saves })
    return this.saves
  }
  saveCuts(id: string, cuts: CutsSpec) { return this.updateCuts(id, () => rpc.SaveCuts(id, cuts)) }
  autoTrim(id: string, opts: AutoTrimOptions = {}) { return this.updateCuts(id, () => rpc.AutoTrim(id, opts)) }
  generateCamera(id: string, aspectRatio: string, mode: string) {
    return this.run(async current => {
      const camera = await rpc.GenerateCamera(id, aspectRatio, mode)
      if (current() && this.activeTake?.meta.takeId === id) this.activeTake.cuts.camera = camera
      return camera
    })
  }
  startExport(req: ExportRequest) {
    return this.run(async current => {
      const job = await rpc.StartExport(req)
      if (current() && this.exportJob?.jobId !== job.jobId) this.exportJob = job
      return job
    })
  }
  cancelExport() {
    const job = this.exportJob
    if (job?.status === 'running') return this.run(() => rpc.CancelExport(job.jobId))
  }
  deleteTake(id: string) {
    return this.run(async current => {
      await rpc.DeleteTake(id)
      if (!current()) return
      this.drafts.delete(id)
      this.selection++
      if (this.activeTake?.meta.takeId === id) this.activeTake = null
      this.takes = this.takes.filter(take => take.takeId !== id)
    })
  }
  revealFile(path: string) { return this.run(() => rpc.RevealFile(path)) }
}

export const recorderStore = new RecorderStore()

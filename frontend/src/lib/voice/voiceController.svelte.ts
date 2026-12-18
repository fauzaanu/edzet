// Reactive Svelte 5 host controller for Voice Input: manages provider/model/
// language selection (persisted in localStorage), microphone capture lifecycle,
// batch and streaming provider sessions, voice:* hooks, plugin teardown aborts,
// and transcript recovery when a target locks or closes mid-transcription.
import { hooks } from '../plugins/core.svelte'
import { plugins } from '../plugins/runtime.svelte'
import {
  applyVoiceBeforeInsert,
  createVoiceAudioInput,
  prepareVoiceProvider,
  queryVoiceModels,
  queryVoiceStatus,
  startVoiceStreamSession,
  transcribeWithProvider,
  voiceErrorMessage,
  type RegisteredVoiceProvider,
} from '../plugins/voiceBridge'
import type {
  VoiceProviderModel,
  VoiceProviderStatus,
  VoiceState,
  VoiceStreamSession,
} from '../plugins/types'
import {
  MAX_CAPTURE_DURATION_MS,
  startAudioCapture,
  type AudioCaptureSession,
} from './audioCapture'
import {
  captureVoiceTarget,
  insertIntoVoiceTarget,
  smartSpaceText,
  type ExplicitVoiceTarget,
  type VoiceTargetKind,
  type VoiceTargetSnapshot,
} from './targets'

const STORAGE_KEY = 'edzet:voice-prefs'

interface VoicePrefs {
  providerKey: string
  models: Record<string, string>
  languages: Record<string, string>
  holdToTalk: boolean
}

export interface VoiceRecovery {
  text: string
  language: string
  reason: string
  target: VoiceTargetSnapshot
}

function loadPrefs(): VoicePrefs {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null') as Partial<VoicePrefs> | null
    if (raw && typeof raw === 'object') {
      return {
        providerKey: typeof raw.providerKey === 'string' ? raw.providerKey : '',
        models: raw.models && typeof raw.models === 'object' ? { ...raw.models } : {},
        languages: raw.languages && typeof raw.languages === 'object' ? { ...raw.languages } : {},
        holdToTalk: raw.holdToTalk === true,
      }
    }
  } catch {
    // Use defaults.
  }
  return { providerKey: '', models: {}, languages: {}, holdToTalk: false }
}

function savePrefs(prefs: VoicePrefs) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    // Keep preferences in memory only.
  }
}

export function formatElapsed(ms: number): string {
  const totalSeconds = Math.max(0, Math.floor(ms / 1000))
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return minutes + ':' + String(seconds).padStart(2, '0')
}

const wordContinuationRe = /[\p{L}\p{M}\p{N}_]/u

/**
 * Deduplicates a streaming provider's `finish().text` against utterances already
 * emitted via `ctx.emitFinal(...)` in the same session.
 */
export function dedupeStreamFinishText(finishText: string, emittedChunks: readonly string[]): string {
  const trimmed = finishText.trim()
  if (!trimmed || !emittedChunks.length) return trimmed
  const norm = (value: string) => value.trim().replace(/\s+/g, ' ')
  const candidateNorm = norm(trimmed)
  const combinedNorm = norm(emittedChunks.join(' '))
  const lastNorm = norm(emittedChunks[emittedChunks.length - 1] ?? '')
  if (candidateNorm === combinedNorm || candidateNorm === lastNorm) return ''

  let pos = 0
  let matchedAll = true
  for (let c = 0; c < emittedChunks.length; c++) {
    const tokens = emittedChunks[c].trim().split(/\s+/).filter(Boolean)
    for (let t = 0; t < tokens.length; t++) {
      while (pos < trimmed.length && /\s/.test(trimmed[pos])) pos++
      const token = tokens[t]
      if (!trimmed.startsWith(token, pos)) {
        matchedAll = false
        break
      }
      pos += token.length
    }
    if (!matchedAll) break
  }
  if (!matchedAll) return trimmed
  if (pos >= trimmed.length) return ''
  if (wordContinuationRe.test(trimmed[pos])) return trimmed
  return trimmed.slice(pos).trim()
}

export class VoiceController {
  phase = $state<VoiceState['phase']>('idle')
  level = $state(0)
  elapsedMs = $state(0)
  interimText = $state('')
  progressMessage = $state('')
  progressFraction = $state<number | null>(null)
  error = $state('')
  recovery = $state.raw<VoiceRecovery | null>(null)
  copiedRecovery = $state(false)
  activeTargetKind = $state<VoiceTargetKind>('none')
  pickerOpenRequest = $state(0)
  statuses = $state.raw<Record<string, VoiceProviderStatus>>({})
  modelsByProvider = $state.raw<Record<string, VoiceProviderModel[]>>({})
  prefs = $state<VoicePrefs>(loadPrefs())

  private sessionId = 0
  private activeSessionPluginId: string | null = null
  private activeSessionProviderKey = $state<string | null>(null)
  private abortController: AbortController | null = null
  private capture: AudioCaptureSession | null = null
  private streamSession: VoiceStreamSession | null = null
  private target: VoiceTargetSnapshot | null = null
  private activeProviderRef = $state.raw<RegisteredVoiceProvider | null>(null)
  private activeModel: string | undefined = undefined
  private activeLanguage: string | undefined = undefined
  private elapsedTimer: ReturnType<typeof setInterval> | undefined
  private startedListeningAt = 0
  private streamedAnyFinal = false
  private emittedFinalChunks: string[] = []
  private commitQueue: Promise<void> = Promise.resolve()
  private recoverySessionId = 0
  private isComposing = false
  private copiedTimer: ReturnType<typeof setTimeout> | undefined
  private levelRaf = 0
  private pendingLevel = 0
  private lastLevelAt = 0

  constructor(attachHost = true) {
    if (attachHost) {
      plugins.attachVoiceHost({
        getState: () => this.state,
        abortPlugin: (pluginId, reason) => this.abortForPlugin(pluginId, reason),
        abortProvider: (providerKey, reason) => this.abortProvider(providerKey, reason),
      })
    }
  }

  get providers(): RegisteredVoiceProvider[] {
    return plugins.voiceProviders
  }

  get available(): boolean {
    return plugins.voiceProviders.length > 0
  }

  get active(): boolean {
    return this.phase !== 'idle'
  }

  get activeProvider(): RegisteredVoiceProvider | null {
    const list = plugins.voiceProviders
    if (!list.length) return null
    const chosen = this.prefs.providerKey
      ? list.find(item => item.key === this.prefs.providerKey)
      : undefined
    return (
      chosen ??
      list.find(item => item.local && this.statuses[item.key]?.ready) ??
      list.find(item => item.local) ??
      list.find(item => this.statuses[item.key]?.ready) ??
      list[0]
    )
  }

  /** The provider running the active dictation session, or the selected provider when idle. */
  get sessionProvider(): RegisteredVoiceProvider | null {
    if (this.phase !== 'idle') {
      if (this.activeSessionProviderKey) {
        const current = plugins.voiceProviders.find(item => item.key === this.activeSessionProviderKey)
        if (current) return current
      }
      if (this.activeProviderRef) return this.activeProviderRef
    }
    return this.activeProvider
  }

  get state(): VoiceState {
    return {
      active: this.phase !== 'idle',
      phase: this.phase,
      providerKey: this.phase !== 'idle'
        ? this.activeSessionProviderKey
        : (this.activeProvider?.key ?? null),
    }
  }

  get holdToTalk(): boolean {
    return this.prefs.holdToTalk
  }

  explicitModel(provider: RegisteredVoiceProvider | null = this.activeProvider): string | undefined {
    if (!provider) return undefined
    const value = this.prefs.models[provider.key]
    return value ? value : undefined
  }

  explicitLanguage(provider: RegisteredVoiceProvider | null = this.activeProvider): string | undefined {
    if (!provider) return undefined
    const value = this.prefs.languages[provider.key]
    return value ? value : undefined
  }

  selectedModel(provider: RegisteredVoiceProvider | null = this.activeProvider): string {
    if (!provider) return ''
    return this.prefs.models[provider.key] || provider.defaultModel || this.modelsByProvider[provider.key]?.[0]?.id || ''
  }

  selectedLanguage(provider: RegisteredVoiceProvider | null = this.activeProvider): string {
    if (!provider) return 'auto'
    return this.prefs.languages[provider.key] || provider.defaultLanguage || 'auto'
  }

  setProvider(providerKey: string) {
    this.prefs.providerKey = providerKey
    savePrefs($state.snapshot(this.prefs))
  }

  setModel(providerKey: string, modelId: string) {
    const next = { ...this.prefs.models }
    if (modelId) next[providerKey] = modelId
    else delete next[providerKey]
    this.prefs.models = next
    savePrefs($state.snapshot(this.prefs))
  }

  setLanguage(providerKey: string, language: string) {
    const next = { ...this.prefs.languages }
    if (language) next[providerKey] = language
    else delete next[providerKey]
    this.prefs.languages = next
    savePrefs($state.snapshot(this.prefs))
  }

  setHoldToTalk(enabled: boolean) {
    this.prefs.holdToTalk = enabled
    savePrefs($state.snapshot(this.prefs))
  }

  requestOpenPicker() {
    if (!this.available) return
    this.pickerOpenRequest++
  }

  /** Connects global IME composition & pagehide safety listeners. */
  connect(): () => void {
    if (typeof window === 'undefined') return () => {}
    const onCompStart = () => { this.isComposing = true }
    const onCompEnd = () => { this.isComposing = false }
    const onPageHide = () => { this.cancel('cancel') }
    window.addEventListener('compositionstart', onCompStart, true)
    window.addEventListener('compositionend', onCompEnd, true)
    window.addEventListener('pagehide', onPageHide)
    return () => {
      window.removeEventListener('compositionstart', onCompStart, true)
      window.removeEventListener('compositionend', onCompEnd, true)
      window.removeEventListener('pagehide', onPageHide)
      this.cancel('cancel')
    }
  }

  async refreshProviderInfo(provider: RegisteredVoiceProvider): Promise<void> {
    const [statusRes, modelsRes] = await Promise.allSettled([
      queryVoiceStatus(provider),
      provider.hasListModels ? queryVoiceModels(provider) : Promise.resolve<VoiceProviderModel[]>([]),
    ])
    if (statusRes.status === 'fulfilled') {
      this.statuses = { ...this.statuses, [provider.key]: statusRes.value }
    } else {
      this.statuses = {
        ...this.statuses,
        [provider.key]: { ready: false, message: voiceErrorMessage(statusRes.reason, 'Status check failed.') },
      }
    }
    if (modelsRes.status === 'fulfilled') {
      this.modelsByProvider = { ...this.modelsByProvider, [provider.key]: modelsRes.value }
    }
  }

  async refreshAllProviders(): Promise<void> {
    await Promise.allSettled(this.providers.map(provider => this.refreshProviderInfo(provider)))
  }

  async toggle(explicit?: ExplicitVoiceTarget): Promise<void> {
    if (this.phase === 'listening') {
      await this.stop('user')
      return
    }
    if (this.phase === 'preparing' || this.phase === 'transcribing') {
      this.cancel('cancel')
      return
    }
    await this.start(explicit)
  }

  async start(explicit?: ExplicitVoiceTarget): Promise<void> {
    if (this.phase !== 'idle') return
    const provider = this.activeProvider
    if (!provider) {
      this.error = 'No voice input provider is enabled.'
      return
    }

    const sid = ++this.sessionId
    const controller = new AbortController()
    const target = captureVoiceTarget(explicit)
    const explicitModel = this.explicitModel(provider)
    const explicitLanguage = this.explicitLanguage(provider)
    const resolvedModel = explicitModel || provider.defaultModel || ''

    this.abortController = controller
    this.activeSessionPluginId = provider.pluginId
    this.activeSessionProviderKey = provider.key
    this.activeProviderRef = provider
    this.activeModel = explicitModel
    this.activeLanguage = explicitLanguage
    this.target = target
    this.activeTargetKind = target.kind
    this.streamedAnyFinal = false
    this.emittedFinalChunks = []
    this.commitQueue = Promise.resolve()
    this.recoverySessionId = 0
    this.error = ''
    this.recovery = null
    this.interimText = ''
    this.progressMessage = 'Checking provider…'
    this.progressFraction = null
    this.level = 0
    this.elapsedMs = 0
    this.phase = 'preparing'

    const stale = () => sid !== this.sessionId || controller.signal.aborted

    try {
      const [status, modelsResult] = await Promise.all([
        queryVoiceStatus(provider, controller.signal),
        provider.hasListModels
          ? queryVoiceModels(provider, controller.signal).then(
              value => ({ ok: true as const, value }),
              () => ({ ok: false as const, value: undefined }),
            )
          : Promise.resolve({ ok: false as const, value: undefined }),
      ])
      if (stale()) return
      this.statuses = { ...this.statuses, [provider.key]: status }

      let models = this.modelsByProvider[provider.key]
      if (modelsResult.ok && modelsResult.value) {
        models = modelsResult.value
        this.modelsByProvider = { ...this.modelsByProvider, [provider.key]: models }
      }

      const targetModelId = resolvedModel || models?.[0]?.id || ''
      const targetModel = targetModelId ? models?.find(item => item.id === targetModelId) : undefined
      const modelUninstalled = targetModel?.installed === false

      if (!status.ready || modelUninstalled) {
        if (provider.hasPrepare) {
          this.progressMessage = !status.ready && status.message
            ? status.message
            : 'Preparing ' + (targetModel?.label || provider.name) + '…'
          const prepared = await prepareVoiceProvider(provider, {
            signal: controller.signal,
            model: explicitModel,
            progress: (message, fraction) => {
              if (stale()) return
              this.progressMessage = message
              this.progressFraction = fraction ?? null
            },
          })
          if (stale()) return
          if (!prepared) {
            this.resetToIdle()
            return
          }
          const recheck = await queryVoiceStatus(provider, controller.signal)
          if (stale()) return
          this.statuses = { ...this.statuses, [provider.key]: recheck }
          if (!recheck.ready) {
            this.error = recheck.message || provider.name + ' is not ready yet.'
            this.resetToIdle()
            return
          }
          if (provider.hasListModels) {
            try {
              const refreshedModels = await queryVoiceModels(provider, controller.signal)
              if (stale()) return
              this.modelsByProvider = { ...this.modelsByProvider, [provider.key]: refreshedModels }
              const refreshedTarget = targetModelId
                ? refreshedModels.find(item => item.id === targetModelId)
                : undefined
              if (refreshedTarget?.installed === false) {
                this.error = (refreshedTarget.label || targetModelId) + ' is not installed yet.'
                this.resetToIdle()
                return
              }
            } catch {
              if (stale()) return
            }
          }
        } else {
          this.error = !status.ready
            ? (status.message || provider.name + ' needs setup before dictating.')
            : ((targetModel?.label || targetModelId) + ' is not installed yet.')
          this.resetToIdle()
          return
        }
      }

      let streamSession: VoiceStreamSession | null = null
      if (provider.hasStartSession) {
        this.progressMessage = 'Connecting…'
        streamSession = await startVoiceStreamSession(
          provider,
          { model: explicitModel, language: explicitLanguage },
          {
            signal: controller.signal,
            progress: (message, fraction) => {
              if (stale()) return
              this.progressMessage = message
              this.progressFraction = fraction ?? null
            },
            emitInterim: text => {
              if (!stale()) this.interimText = text
            },
            emitFinal: text => {
              if (stale() || !text.trim()) return
              this.streamedAnyFinal = true
              this.emittedFinalChunks.push(text.trim())
              this.interimText = ''
              void this.enqueueCommit(sid, controller, text, explicitLanguage || 'auto', provider, target)
            },
          },
        )
        if (stale()) {
          streamSession.abort?.()
          return
        }
        this.streamSession = streamSession
      }

      this.progressMessage = 'Starting microphone…'
      this.lastLevelAt = 0
      const capture = await startAudioCapture({
        signal: controller.signal,
        maxDurationMs: MAX_CAPTURE_DURATION_MS,
        // Streaming sessions send audio via onChunk and discard stop().pcm.
        retainPcm: !streamSession,
        onLevel: rms => {
          if (stale()) return
          this.scheduleLevel(sid, controller, rms)
        },
        onChunk: streamSession
          ? chunk => {
              if (!stale()) {
                try {
                  void Promise.resolve(streamSession.pushAudio(chunk)).catch(cause => {
                    if (!stale()) {
                      this.error = voiceErrorMessage(cause, 'Streaming audio failed.')
                      this.cancel('error')
                    }
                  })
                } catch (cause) {
                  if (!stale()) {
                    this.error = voiceErrorMessage(cause, 'Streaming audio failed.')
                    this.cancel('error')
                  }
                }
              }
            }
          : undefined,
        onAutoStop: reason => {
          if (!stale() && this.phase === 'listening') {
            void this.stop(reason)
          }
        },
      })
      if (stale()) {
        capture.abort()
        streamSession?.abort?.()
        return
      }

      this.capture = capture
      this.startedListeningAt = Date.now()
      this.elapsedMs = 0
      this.progressMessage = ''
      this.progressFraction = null
      this.phase = 'listening'

      clearInterval(this.elapsedTimer)
      this.elapsedTimer = setInterval(() => {
        if (this.phase === 'listening') {
          this.elapsedMs = Date.now() - this.startedListeningAt
        }
      }, 200)

      void hooks.doAction('voice:start', {
        providerKey: provider.key,
        pluginId: provider.pluginId,
        providerId: provider.id,
        model: targetModelId || undefined,
        language: explicitLanguage || 'auto',
        target: target.kind,
      })
    } catch (cause) {
      if (!stale()) {
        this.error = voiceErrorMessage(cause, 'Could not start dictation.')
        this.cleanupSession(true)
      }
    }
  }

  async stop(reason: 'user' | 'silence' | 'maxDuration' = 'user'): Promise<void> {
    if (this.phase !== 'listening') return
    const sid = this.sessionId
    const provider = this.activeProviderRef
    const controller = this.abortController
    const target = this.target
    const capture = this.capture
    const streamSession = this.streamSession
    const language = this.activeLanguage
    const model = this.activeModel

    clearInterval(this.elapsedTimer)
    this.elapsedTimer = undefined
    this.clearLevelFrame()
    this.capture = null
    this.level = 0

    // Stop microphone tracks synchronously right here.
    const captured = capture ? capture.stop() : { pcm: new Float32Array(0), durationMs: 0, sampleRate: 16000 as const }
    this.elapsedMs = captured.durationMs

    if (provider) {
      void hooks.doAction('voice:stop', {
        providerKey: provider.key,
        pluginId: provider.pluginId,
        providerId: provider.id,
        durationMs: captured.durationMs,
        reason,
      })
    }

    if (!provider || !controller || !target || controller.signal.aborted) {
      this.resetToIdle()
      return
    }

    this.phase = 'transcribing'
    this.progressMessage = 'Transcribing…'
    this.progressFraction = null
    const stale = () => sid !== this.sessionId || controller.signal.aborted

    try {
      let text = ''
      let detectedLang = language || 'auto'
      if (streamSession) {
        let result
        try {
          result = await streamSession.finish()
        } finally {
          if (this.streamSession === streamSession) this.streamSession = null
        }
        if (stale()) return
        text = dedupeStreamFinishText(result.text ?? '', this.emittedFinalChunks)
        if (result.language) detectedLang = result.language
      } else {
        if (!captured.pcm.length || captured.durationMs < 150) {
          this.resetToIdle()
          return
        }
        const audio = createVoiceAudioInput(captured.pcm, captured.durationMs)
        const result = await transcribeWithProvider(
          provider,
          audio,
          { model, language },
          {
            signal: controller.signal,
            progress: (message, fraction) => {
              if (stale()) return
              this.progressMessage = message
              this.progressFraction = fraction ?? null
            },
            emitInterim: interim => {
              if (!stale()) this.interimText = interim
            },
          },
        )
        if (stale()) return
        text = result.text ?? ''
        if (result.language) detectedLang = result.language
      }

      if (text.trim()) {
        await this.enqueueCommit(sid, controller, text, detectedLang, provider, target)
      } else if (!this.streamedAnyFinal && reason !== 'silence') {
        this.error = 'No speech detected.'
      }
      await this.commitQueue
      if (!stale()) this.resetToIdle()
    } catch (cause) {
      if (!stale()) {
        this.error = voiceErrorMessage(cause, 'Transcription failed.')
        this.cleanupSession(true)
      }
    }
  }

  cancel(reason: 'cancel' | 'error' = 'cancel') {
    const wasListening = this.phase === 'listening'
    const provider = this.activeProviderRef
    const durationMs = wasListening && this.startedListeningAt ? Math.max(0, Date.now() - this.startedListeningAt) : 0
    this.sessionId++
    this.cleanupSession(true)
    if (wasListening && provider) {
      void hooks.doAction('voice:stop', {
        providerKey: provider.key,
        pluginId: provider.pluginId,
        providerId: provider.id,
        durationMs,
        reason,
      })
    }
  }

  /** Aborts any active dictation session owned by `pluginId` immediately. */
  abortForPlugin(pluginId: string, reason = 'The plugin was turned off.') {
    if (this.phase === 'idle' || this.activeSessionPluginId !== pluginId) return
    this.error = reason
    this.cancel('error')
  }

  /** Aborts any active dictation session owned by `providerKey` immediately. */
  abortProvider(providerKey: string, reason = 'The voice provider was unregistered.') {
    if (this.phase === 'idle' || this.activeSessionProviderKey !== providerKey) return
    this.error = reason
    this.cancel('error')
  }

  private enqueueCommit(
    sid: number,
    controller: AbortController,
    rawText: string,
    language: string,
    provider: RegisteredVoiceProvider,
    target: VoiceTargetSnapshot,
  ): Promise<void> {
    const run = this.commitQueue.then(() =>
      this.commitTranscript(sid, controller, rawText, language, provider, target),
    )
    this.commitQueue = run.catch(() => undefined)
    return run
  }

  private async commitTranscript(
    sid: number,
    controller: AbortController,
    rawText: string,
    language: string,
    provider: RegisteredVoiceProvider,
    target: VoiceTargetSnapshot,
  ) {
    const isStale = () => sid !== this.sessionId || controller.signal.aborted
    if (isStale()) return
    const filtered = await applyVoiceBeforeInsert(hooks, {
      text: rawText,
      language,
      providerKey: provider.key,
      pluginId: provider.pluginId,
      providerId: provider.id,
      target: target.kind,
    })
    if (isStale()) return
    if (!filtered || !filtered.text.trim()) {
      void hooks.doAction('voice:transcript', {
        text: rawText,
        language,
        providerKey: provider.key,
        pluginId: provider.pluginId,
        providerId: provider.id,
        target: target.kind,
        inserted: false,
      })
      return
    }

    const result = insertIntoVoiceTarget(target, filtered.text, { isComposing: this.isComposing })
    if (!result.inserted) {
      const chunk = filtered.text.trim()
      const existing = this.recovery && this.recoverySessionId === sid ? this.recovery.text : ''
      const combined = existing
        ? existing + smartSpaceText(existing.slice(-1), chunk, '')
        : chunk
      this.recoverySessionId = sid
      this.recovery = {
        text: combined,
        language: filtered.language || language,
        reason: result.reason || 'Could not insert into the target.',
        target,
      }
    }
    void hooks.doAction('voice:transcript', {
      text: filtered.text,
      language: filtered.language || language,
      providerKey: provider.key,
      pluginId: provider.pluginId,
      providerId: provider.id,
      target: target.kind,
      inserted: result.inserted,
    })
  }

  retryInsertRecovery(): boolean {
    const pending = this.recovery
    if (!pending) return false
    // Try original target first; if gone, try whatever target is currently active.
    let result = insertIntoVoiceTarget(pending.target, pending.text, { isComposing: this.isComposing })
    if (!result.inserted) {
      const fresh = captureVoiceTarget()
      if (fresh.kind !== 'none') {
        result = insertIntoVoiceTarget(fresh, pending.text, { isComposing: this.isComposing })
      }
    }
    if (result.inserted) {
      this.recovery = null
      this.recoverySessionId = 0
      return true
    }
    this.recovery = { ...pending, reason: result.reason || pending.reason }
    return false
  }

  async copyRecovery(): Promise<boolean> {
    const pending = this.recovery
    if (!pending || typeof navigator === 'undefined' || !navigator.clipboard?.writeText) return false
    try {
      await navigator.clipboard.writeText(pending.text)
      this.copiedRecovery = true
      clearTimeout(this.copiedTimer)
      this.copiedTimer = setTimeout(() => { this.copiedRecovery = false }, 2000)
      return true
    } catch {
      return false
    }
  }

  dismissRecovery() {
    this.recovery = null
    this.recoverySessionId = 0
    this.copiedRecovery = false
  }

  dismissError() {
    this.error = ''
  }

  private scheduleLevel(sid: number, controller: AbortController, rms: number) {
    this.pendingLevel = rms
    const now = typeof performance !== 'undefined' ? performance.now() : Date.now()
    const raf = (globalThis as { requestAnimationFrame?: (fn: () => void) => number }).requestAnimationFrame
    if (typeof raf === 'function') {
      if (this.levelRaf) return
      if (now - this.lastLevelAt >= 33) {
        this.lastLevelAt = now
        this.level = rms
        return
      }
      this.levelRaf = raf(() => {
        this.levelRaf = 0
        if (sid !== this.sessionId || controller.signal.aborted || this.phase !== 'listening') return
        this.lastLevelAt = typeof performance !== 'undefined' ? performance.now() : Date.now()
        this.level = this.pendingLevel
      })
      return
    }
    if (now - this.lastLevelAt >= 33) {
      this.lastLevelAt = now
      this.level = rms
    }
  }

  private clearLevelFrame() {
    if (this.levelRaf) {
      const cancel = (globalThis as { cancelAnimationFrame?: (id: number) => void }).cancelAnimationFrame
      cancel?.(this.levelRaf)
      this.levelRaf = 0
    }
  }

  private cleanupSession(abort: boolean) {
    clearInterval(this.elapsedTimer)
    this.elapsedTimer = undefined
    this.clearLevelFrame()
    const controller = this.abortController
    const capture = this.capture
    const streamSession = this.streamSession
    this.abortController = null
    this.capture = null
    this.streamSession = null
    if (abort && controller && !controller.signal.aborted) {
      controller.abort(new DOMException('Dictation cancelled.', 'AbortError'))
    }
    try {
      capture?.abort()
    } finally {
      try {
        streamSession?.abort?.()
      } catch {
        // Ignore stream abort errors.
      }
      this.resetToIdle()
    }
  }

  private resetToIdle() {
    clearInterval(this.elapsedTimer)
    this.elapsedTimer = undefined
    this.phase = 'idle'
    this.level = 0
    this.elapsedMs = 0
    this.interimText = ''
    this.progressMessage = ''
    this.progressFraction = null
    this.activeSessionPluginId = null
    this.activeSessionProviderKey = null
    this.activeProviderRef = null
    this.activeModel = undefined
    this.activeLanguage = undefined
    this.target = null
    this.activeTargetKind = 'none'
    this.abortController = null
    this.capture = null
    this.streamSession = null
    this.emittedFinalChunks = []
    this.commitQueue = Promise.resolve()
  }
}

export const voice = new VoiceController()

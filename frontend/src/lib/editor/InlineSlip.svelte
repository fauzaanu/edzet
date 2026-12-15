<script module lang="ts">
  import type { Sparkles as Glyph } from '@lucide/svelte'
  import type { DiffSegment, LastAction, ScopeKind } from './inlineActions'

  export type SlipTarget = {
    /** The document text the slip was opened on. A run only applies to this exact text. */
    source: string
    kind: ScopeKind
    scope: { start: number; end: number; text: string }
    /** Where new text is inserted. */
    caret: number
    /** The scope sits inside the block the slip is anchored to, so its diff can show in the page. */
    inBlock: boolean
    /** An instruction carried over from an earlier attempt. */
    initial?: string
  }
  export type SlipReview = { segments: DiffSegment[]; kept: boolean[] }
  export type SlipBlock = { token: string; label: string; icon?: typeof Glyph }

  // "Again" repeats the last action for as long as the app stays open.
  let last = $state.raw<LastAction | null>(null)
</script>

<script lang="ts">
  import {
    ArrowLeftRight, ArrowRight, Braces, Check, ChevronDown, ChevronUp, ImagePlus, Languages, LoaderCircle, MessageCircle, Mic, Palette, PenLine, Plus,
    Repeat, RotateCcw, Sparkles, SpellCheck, Square, TextCursorInput, TriangleAlert, X,
  } from '@lucide/svelte'
  import { onMount, tick, untrack } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import { dhivehi, containsThaana } from '../stores/dhivehi.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { ai, type InlineRequest } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import { imageProviders, providers, type HarnessId } from '../ai/providers'
  import ModelPicker from '../components/ModelPicker.svelte'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { translationLanguages, t } from '../i18n.svelte'
  import { hooks, pluginDocument } from '../plugins/core.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins, type InlineActionEntry } from '../plugins/runtime.svelte'
  import type { InlineActionContext } from '../plugins/types'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'
  import { voice } from '../voice/voiceController.svelte'
  import {
    actionOptions, changeCount, diffWords, insertPadding, jobLabel, mostlyRewritten, resultText, scopeLabel,
    verbLabels, verbRequest, type ActionOption, type InlineActionName, type Verb,
  } from './inlineActions'
  import { replaceSelectionWithMergeField, suggestFieldName, suggestFieldOptions } from './mergeFields'
  import { validMergeFieldName } from '../docmodel'

  let { documentId, target, body, docDir = 'ltr', allowMergeField = true, blocks, review = $bindable(), busy = $bindable(), onclose, onsetup, onblock, onreopen }: {
    documentId: string
    target: SlipTarget
    /** The current document text. */
    body: string
    /** Resolved direction of the active document. */
    docDir?: 'rtl' | 'ltr'
    /** Whether "Make Dynamic Field" is offered on text selections (off in Presentations). */
    allowMergeField?: boolean
    blocks: SlipBlock[]
    review: SlipReview | null
    busy: boolean
    onclose: (applied: boolean, refocus: boolean) => void
    onsetup: () => void
    ondesign?: () => void
    onblock: (token: string) => void
    onreopen: (instruction: string) => void
  } = $props()

  type Mode = 'ask' | 'merge-field' | 'thinking' | 'review' | 'preview' | 'none' | 'error'
  type Job = {
    verb: Verb; label: string; instruction: string; language: string; action: InlineActionName; prompt: string
    /** The plugin action this job runs, if any. */
    plugin?: InlineActionEntry
    /** The plugin produces the result itself, without an AI run. */
    local?: boolean
  }

  const id = $props.id()
  let root: HTMLElement
  let askInput = $state<HTMLInputElement>()
  let mode = $state<Mode>('ask')
  const hasVoice = $derived(plugins.voiceProviders.length > 0)
  const slipVoiceActive = $derived(voice.active && voice.activeTargetKind === 'inline')
  let query = $state(untrack(() => target.initial ?? ''))
  let prompting = $state<'draft' | 'image' | null>(null)
  let active = $state(0)
  let job = $state.raw<Job | null>(null)
  let harnessChoice = $state<HarnessId>()
  let usedHarness = $state<HarnessId>()
  let runId = $state('')
  let starting = $state(false)
  let applying = $state(false)
  let failure = $state.raw<{ title: string; message: string; stale?: boolean } | null>(null)
  let previewKind = $state<'replace' | 'insert' | 'image'>('replace')
  let proposed = $state('')
  let mergeFieldName = $state('')
  let mergeFieldFormat = $state('')
  let mergeFieldLTR = $state(false)
  let mergeFieldSample = $state<string | undefined>(undefined)

  const baseMergeFormats = [
    { value: '', label: 'Auto / Plain' },
    { value: 'date:dv', label: 'Dhivehi Date (date:dv)' },
    { value: 'date:long', label: 'Long Date (date:long)' },
    { value: 'currency:MVR', label: 'Currency (MVR)' },
    { value: 'currency:USD', label: 'Currency (USD)' },
    { value: 'number:2', label: 'Number (2dp)' },
    { value: 'percent', label: 'Percent' },
  ] as const

  const mergeFormatOptions = $derived(
    mergeFieldFormat && !baseMergeFormats.some(item => item.value === mergeFieldFormat)
      ? [...baseMergeFormats, { value: mergeFieldFormat, label: mergeFieldFormat }]
      : baseMergeFormats,
  )

  const mergePreviewField = $derived.by(() => {
    const trimmed = mergeFieldName.trim()
    if (!trimmed) return 'field'
    return validMergeFieldName(trimmed) ? trimmed : suggestFieldName(trimmed)
  })
  type ReviewWarning = { word?: string; message: string; severity?: 'error' | 'warning' | 'info' }
  let reviewWarnings = $state.raw<ReviewWarning[]>([])
  let reviewWarningsSummary = $state('')
  let warningsOpen = $state(false)
  let warningCheckSeq = 0

  function formatReviewSummary(issues: ReviewWarning[], orthographyCount: number, unknownCount: number, extraCount: number): string {
    const parts: string[] = []
    const thaanaCount = orthographyCount + extraCount
    if (thaanaCount > 0) parts.push(`${thaanaCount} Thaana ${thaanaCount === 1 ? 'issue' : 'issues'}`)
    if (unknownCount > 0) parts.push(`${unknownCount} unknown ${unknownCount === 1 ? 'word' : 'words'}`)
    if (!parts.length && issues.length > 0) parts.push(`${issues.length} ${issues.length === 1 ? 'warning' : 'warnings'}`)
    return parts.join(' · ')
  }

  $effect(() => {
    if (!dhivehi.prefs.checkAIOutput || (mode !== 'preview' && mode !== 'review') || (mode === 'preview' && previewKind === 'image')) {
      reviewWarnings = []
      reviewWarningsSummary = ''
      warningsOpen = false
      return
    }
    const textToCheck = mode === 'review' && review ? resultText(review.segments, review.kept) : proposed
    if (!textToCheck || !containsThaana(textToCheck)) {
      reviewWarnings = []
      reviewWarningsSummary = ''
      warningsOpen = false
      return
    }
    const seq = ++warningCheckSeq
    const projectId = studio.project?.id ?? ''
    const action = job?.action ?? 'ask'
    const harness = request?.harness ?? ''
    void (async () => {
      const result = await dhivehi.checkText(textToCheck, projectId)
      if (seq !== warningCheckSeq) return
      const items: ReviewWarning[] = (result.issues ?? []).map(issue => ({
        word: issue.word,
        message: issue.message,
        severity: issue.severity === 'error' ? 'error' : issue.severity === 'warning' ? 'warning' : 'info',
      }))
      let extraCount = 0
      if (hooks.hasFilter('ai:reviewWarnings')) {
        const extra = await hooks.applyFilters('ai:reviewWarnings', [], { text: textToCheck, action, harness })
        if (seq !== warningCheckSeq) return
        if (Array.isArray(extra)) {
          for (const item of extra) {
            if (item && typeof item === 'object' && typeof (item as ReviewWarning).message === 'string') {
              items.push({
                word: typeof (item as ReviewWarning).word === 'string' ? (item as ReviewWarning).word : undefined,
                message: (item as ReviewWarning).message,
                severity: (item as ReviewWarning).severity ?? 'warning',
              })
              extraCount++
            }
          }
        }
      }
      reviewWarnings = items
      reviewWarningsSummary = formatReviewSummary(
        items,
        result.summary.orthographyIssues,
        result.summary.unknownWords,
        extraCount,
      )
      if (!items.length) warningsOpen = false
    })()
  })
  let refine = $state('')
  let request: InlineRequest | undefined
  let localAbort: AbortController | undefined
  let localContext: InlineActionContext | undefined
  let settledRun = ''
  // Stopping or restarting abandons a start that is still in flight.
  let attempt = 0
  let disposed = false
  let paused = false

  const harness = $derived(harnessChoice ?? assistant.defaultProvider)
  const run = $derived(assistant.runs[runId])
  const provider = $derived(providers.find(item => item.id === (usedHarness ?? harness)))
  const image = $derived(job?.action === 'imagine')
  const others = $derived((image ? imageProviders : providers)
    .filter(item => image ? assistant.imageAvailable(item.id) : assistant.available(item.id)))
  const nextProvider = $derived.by(() => {
    const index = others.findIndex(item => item.id === usedHarness)
    return others.length > 1 || index < 0 ? others[(index + 1) % others.length] : undefined
  })
  const options = $derived(prompting ? [] : actionOptions({
    query, kind: target.kind, text: target.scope.text, last, design: false,
    allowMergeField,
    image: imageProviders.some(item => assistant.imageAvailable(item.id)) || !assistant.harnesses,
    languages: translationLanguages, blocks,
    pluginActions: plugins.inlineActions.filter(entry => plugins.isVisible(entry)),
  }))
  const current = $derived(Math.min(active, options.length - 1))
  const title = $derived(job ? jobLabel(job.label, job.instruction) : '')
  const kept = $derived(review ? review.kept.filter(Boolean).length : 0)
  // One live line: the newest thought, else what the run is doing.
  const thought = $derived(run?.activity.filter(item => item.kind === 'thinking').at(-1)?.text.trim().split('\n').at(-1) ?? '')
  const calls = $derived(run?.activity.filter(item => item.kind === 'mcp') ?? [])
  const status = $derived(job?.local ? 'Running ' + job.label : thought || (run?.text ? t('writing') : t('waitingProvider')))
  const callsTitle = $derived(calls.map(call => call.toolName + ' · ' + call.status).join('\n'))
  const previewNote = $derived(previewKind === 'replace' ? target.kind === 'selection' ? 'Replaces selection' : 'Replaces paragraph'
    : previewKind === 'image' ? 'Adds image' : 'Adds text')

  $effect(() => { busy = mode !== 'ask' })

  $effect(() => {
    if (harness) void assistant.discover(harness)
  })

  // Each view hands the keyboard to its main control.
  $effect(() => {
    void mode
    void prompting
    void tick().then(() => {
      if (disposed) return
      root.querySelector<HTMLElement>('[data-focus]')?.focus({ preventScroll: true })
      root.scrollIntoView({ block: 'nearest' })
    })
  })

  $effect(() => {
    const live = run
    if (mode !== 'thinking' || !live?.settled || settledRun === runId) return
    settledRun = runId
    untrack(() => void settle(runId, live.status, live.text, live.error || live.connectionError))
  })

  // "No changes suggested" has nothing to act on, so it clears itself.
  $effect(() => {
    if (mode !== 'none') return
    const timer = setTimeout(() => { if (!disposed) onclose(false, true) }, 1800)
    return () => clearTimeout(timer)
  })

  onMount(() => () => {
    disposed = true
    localAbort?.abort()
    if (runId) assistant.discardInline(runId)
    if (paused) editor.resumeAfterInline()
  })

  export function toggle(index: number) {
    if (!review || applying) return
    review = { segments: review.segments, kept: review.kept.map((value, at) => at === index ? !value : value) }
  }

  function icon(option: ActionOption) {
    if (option.kind === 'again') return Repeat
    if (option.kind === 'design') return Palette
    if (option.kind === 'merge-field') return Braces
    if (option.kind === 'block') return blocks.find(block => block.token === option.token)?.icon
    if (option.kind === 'plugin') return resolvePluginIcon(option.icon)
    return { polish: Sparkles, grammar: SpellCheck, translate: Languages, continue: ArrowRight, ask: MessageCircle,
      insert: TextCursorInput, draft: Plus, image: ImagePlus }[option.verb!]
  }

  function openMergeFieldBuilder() {
    if (!allowMergeField) return
    const suggested = suggestFieldOptions(target.scope.text, docDir)
    mergeFieldName = suggested.field
    mergeFieldFormat = suggested.format ?? ''
    mergeFieldLTR = suggested.dir === 'ltr'
    mergeFieldSample = suggested.sample
    mode = 'merge-field'
  }

  function applyMergeField(event?: SubmitEvent) {
    event?.preventDefault()
    if (applying) return
    const document = editor.draft?.document
    if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== target.source || editor.locked) {
      return fail('Text changed', 'This text was edited, so nothing was applied. Run it again on the current text.', true)
    }
    const name = mergeFieldName.trim()
    if (!name) return
    const replaced = replaceSelectionWithMergeField(
      target.source,
      target.scope.start,
      target.scope.end,
      name,
      {
        ...(mergeFieldFormat ? { format: mergeFieldFormat } : {}),
        ...(docDir === 'rtl' && mergeFieldLTR ? { dir: 'ltr' } : {}),
        ...(mergeFieldSample ? { sample: mergeFieldSample } : {}),
      },
    )
    if (paused) {
      editor.resumeAfterInline()
      paused = false
    }
    if (replaced.text === target.source) {
      onclose(false, true)
      return
    }
    if (!editor.applyChange({ body: replaced.text })) {
      return fail('Not applied', 'Could not insert merge field right now. Try again.', true)
    }
    onclose(true, true)
  }

  function choose(index: number) {
    const option = options[index]
    if (!option) return
    if (option.kind === 'merge-field') return openMergeFieldBuilder()
    if (option.kind === 'block') return onblock(option.token!)
    if (option.kind === 'plugin') {
      const entry = plugins.inlineActions.find(item => item.key === option.id)
      if (entry) runPlugin(entry, query.trim())
      return
    }
    const verb = option.verb!
    if (option.needsPrompt && (verb === 'draft' || verb === 'image')) {
      prompting = verb
      query = ''
      return
    }
    const label = option.kind === 'again' ? last!.label : option.id.startsWith('to-') ? option.label : verbLabels[verb]
    launch(verb, label, option.instruction ?? '', option.language ?? '')
  }

  function launch(verb: Verb, label: string, instruction: string, language: string) {
    const built = verbRequest(verb, target.kind, instruction)
    job = { verb, label, instruction, language, action: built.action, prompt: built.instruction }
    last = { verb, label, instruction, language }
    request = undefined
    void start()
  }

  /** Runs a plugin inline action: its own `run`, or an AI run with the plugin's prompt. */
  function runPlugin(entry: InlineActionEntry, instruction: string) {
    const line = target.kind === 'line'
    const built = verbRequest(line ? 'draft' : 'ask', target.kind, instruction)
    job = { verb: line ? 'draft' : 'ask', label: entry.label, instruction, language: '',
      action: line ? 'insert' : 'rewrite', prompt: built.instruction, plugin: entry, local: !!entry.run }
    request = undefined
    if (entry.run) void startLocal()
    else void start()
  }

  function pluginContext(task: Job): InlineActionContext {
    const document = editor.draft?.document
    const inserts = task.action === 'insert'
    return {
      text: inserts ? '' : target.scope.text,
      selection: inserts ? { start: target.caret, end: target.caret, text: '' } : { ...target.scope },
      document: document ? pluginDocument(document) : null,
      instruction: task.instruction,
    }
  }

  async function startLocal() {
    const task = job
    if (!task?.plugin || applying) return
    const mine = ++attempt
    const abandoned = () => disposed || mine !== attempt
    resetRun()
    localAbort?.abort()
    const controller = new AbortController()
    localAbort = controller
    mode = 'thinking'
    starting = true
    usedHarness = undefined
    const document = editor.draft?.document
    if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== target.source) {
      starting = false
      return fail('Text changed', 'This text was edited, so nothing was run. Run it again on the current text.', true)
    }
    const context = { ...pluginContext(task), signal: controller.signal }
    try {
      const result: unknown = await plugins.runInlineAction(task.plugin, context)
      if (abandoned() || controller.signal.aborted) return
      const text = typeof result === 'string' ? result
        : result && typeof result === 'object' && typeof (result as { text?: unknown }).text === 'string'
          ? (result as { text: string }).text : null
      if (text === null) {
        // Actions such as opening a view finish on their own.
        onclose(false, false)
        return
      }
      localContext = context
      showResult(task, text.replace(/\r\n?/g, '\n').trim())
    } catch (cause) {
      if (!abandoned() && !controller.signal.aborted) fail('Run failed', errorMessage(cause))
    } finally {
      if (mine === attempt) starting = false
    }
  }

  function resetRun() {
    if (runId) assistant.discardInline(runId)
    runId = ''
    review = null
    failure = null
  }

  async function start() {
    if (!job || applying) return
    const task = job
    const mine = ++attempt
    const abandoned = () => disposed || mine !== attempt
    resetRun()
    mode = 'thinking'
    starting = true
    try {
      const forImage = task.action === 'imagine'
      if (!assistant.harnesses || !(forImage ? assistant.defaultImageProvider : assistant.defaultProvider)) await assistant.detect()
      if (abandoned()) return
      const chosen = forImage
        ? harnessChoice && assistant.imageAvailable(harnessChoice) ? harnessChoice : assistant.defaultImageProvider
        : harnessChoice ?? assistant.defaultProvider
      if (!chosen || !(forImage ? assistant.imageAvailable(chosen) : assistant.available(chosen))) {
        onclose(false, false)
        onsetup()
        return
      }
      usedHarness = chosen
      if (!forImage && assistant.preference.models[chosen]) await assistant.discover(chosen)
      if (abandoned()) return
      if (!paused) {
        paused = await editor.pauseForInline(documentId)
        if (disposed) {
          if (paused) editor.resumeAfterInline()
          paused = false
          return
        }
        if (!paused) throw new Error(editor.error || t('resolveFirst'))
        if (abandoned()) return
      }
      const document = editor.draft?.document
      if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== target.source) {
        return fail('Text changed', 'This text was edited, so nothing was run. Run it again on the current text.', true)
      }
      const inserts = task.action === 'insert' || task.action === 'imagine'
      const selection = inserts ? { start: target.caret, end: target.caret, text: '' } : { ...target.scope }
      const chosenModel = forImage ? assistant.selectedImageModel(chosen)
        : assistant.selectedModel(chosen)
      request = {
        target: { documentId, version: document.version, selection },
        scope: { projectId: document.projectId, documentId },
        action: task.action,
        language: task.action === 'translate' ? task.language : '',
        instruction: task.prompt,
        harness: chosen,
        model: chosenModel,
        effort: forImage ? '' : modelPicker.effortFor(chosen, chosenModel),
        ...(task.plugin ? plugins.inlineRequestFields(task.plugin) : {}),
      }
      const started = await assistant.startInline(request)
      if (abandoned()) return assistant.discardInline(started)
      runId = started
    } catch (cause) {
      if (!abandoned()) fail('Could not start', errorMessage(cause))
    } finally {
      if (mine === attempt) starting = false
    }
  }

  function fail(title: string, message: string, stale = false) {
    review = null
    failure = { title, message, stale }
    mode = 'error'
  }

  async function settle(finished: string, state: string, text: string, problem: string) {
    const task = job
    if (!task || !request) return
    if (state === 'cancelled') return backToAsk()
    if (problem) return fail('Run failed', problem)
    let output = text
    if (output.trim() && hooks.hasFilter('ai:response')) {
      // Plugins may transform the finished output, so the review shows exactly what will be applied.
      const filtered: unknown = await hooks.applyFilters('ai:response', output, { action: task.action, harness: request.harness,
        model: request.model, documentId, instruction: task.action === 'translate' ? '' : task.prompt })
      if (disposed || finished !== runId || mode !== 'thinking') return
      if (typeof filtered === 'string' && filtered.trim()) output = filtered
    }
    output = output.replace(/\r\n?/g, '\n').trim()
    showResult(task, output)
  }

  /** Shows a finished result for review. Nothing is applied until the user confirms. */
  function showResult(task: Job, output: string) {
    if (!output) {
      return fail('No usable response', (task.local ? task.label : provider?.label ?? 'The AI') +
        ' returned an empty reply. Your text is unchanged and your request is kept.')
    }
    if (task.action === 'insert' || task.action === 'imagine') {
      previewKind = task.action === 'imagine' ? 'image' : 'insert'
      proposed = output
      mode = 'preview'
      return
    }
    if (output === target.scope.text.trim()) {
      mode = 'none'
      return
    }
    const segments = diffWords(target.scope.text, output)
    if (task.action === 'translate' || !target.inBlock || mostlyRewritten(segments)) {
      previewKind = 'replace'
      proposed = output
      mode = 'preview'
      return
    }
    review = { segments, kept: Array<boolean>(changeCount(segments)).fill(true) }
    mode = 'review'
  }

  function backToAsk() {
    localAbort?.abort()
    localAbort = undefined
    const instruction = job && (job.verb === 'ask' || job.verb === 'insert') ? job.instruction : ''
    const prompted = job && (job.verb === 'draft' || job.verb === 'image') ? job.verb : null
    const kept = job?.instruction ?? ''
    attempt++
    starting = false
    resetRun()
    prompting = prompted
    query = prompted ? kept : instruction
    active = 0
    mode = 'ask'
  }

  function stop() {
    if (job?.local) return backToAsk()
    if (runId && run && activeRun(run.status)) void assistant.stop(runId)
    else backToAsk()
  }

  function retry() {
    if (failure?.stale || body !== target.source) return onreopen(job?.instruction ?? '')
    if (job?.local) void startLocal()
    else void start()
  }

  function swap() {
    if (!nextProvider || job?.local) return
    harnessChoice = nextProvider.id
    void start()
  }

  function rerun(event: SubmitEvent) {
    event.preventDefault()
    const instruction = refine.trim()
    if (!instruction || !job) return
    refine = ''
    if (job.plugin) return runPlugin(job.plugin, instruction)
    if (job.action === 'insert') launch(job.verb === 'continue' ? 'draft' : job.verb, verbLabels[job.verb === 'continue' ? 'draft' : job.verb], instruction, '')
    else if (job.action === 'imagine') launch('image', verbLabels.image, instruction, '')
    else launch('ask', verbLabels.ask, instruction, '')
  }

  async function apply() {
    const local = !!job?.local
    if (applying || (!local && (!request || !runId)) || (mode !== 'review' && mode !== 'preview')) return
    if (body !== target.source) {
      return fail('Text changed', 'This text was edited after the review, so nothing was applied. Run it again on the current text.', true)
    }
    let text: string
    if (mode === 'review' && review) {
      if (!kept) return onclose(false, true)
      text = resultText(review.segments, review.kept)
    } else if (previewKind === 'replace') {
      text = proposed
    } else {
      const padding = insertPadding(target.source, target.caret)
      text = padding.before + proposed.trim() + padding.after
    }
    // Nothing left to apply: close instead of leaving the bar behind.
    if (!text.trim()) return onclose(false, true)
    const task = job
    if (local && task) return applyLocal(task, text)
    const { version } = request!.target
    applying = true
    try {
      const applied = await editor.applyInline(document => {
        // A newer version with the reviewed text unchanged (the run's own snapshot) still applies; the backend has the last word.
        if (document.id !== documentId || (document.version !== version && document.body.replace(/\r\n?/g, '\n') !== target.source)) {
          throw new Error(t('inlinePreviewChanged'))
        }
        return ai.ApplyInlineAction({ runId, text, replaceBody: false })
      })
      if (disposed) return
      if (!applied) return fail('Not applied', editor.error || t('inlinePreviewChanged'), true)
      // An accepted apply always closes at once, whatever a plugin's own follow-up does.
      try {
        if (task?.plugin) plugins.applyInlineAction(task.plugin, text, localContext ?? pluginContext(task))
      } catch (cause) {
        console.error(cause)
      }
      onclose(true, true)
    } catch (cause) {
      if (!disposed) fail('Not applied', errorMessage(cause))
    } finally {
      applying = false
    }
  }

  /** Applies a plugin's own result against the exact text the user reviewed. */
  async function applyLocal(task: Job, text: string) {
    const document = editor.draft?.document
    if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== target.source || editor.locked) {
      return fail('Text changed', 'This text was edited after the review, so nothing was applied. Run it again on the current text.', true)
    }
    const inserts = task.action === 'insert'
    const from = inserts ? target.caret : target.scope.start
    const to = inserts ? target.caret : target.scope.end
    applying = true
    try {
      editor.editDocument({ body: target.source.slice(0, from) + text + target.source.slice(to) })
      try {
        plugins.applyInlineAction(task.plugin!, text, localContext ?? pluginContext(task))
      } catch (cause) {
        console.error(cause)
      }
      if (!disposed) onclose(true, true)
    } finally {
      applying = false
    }
  }

  const composing = (event: KeyboardEvent) => event.isComposing || event.keyCode === 229

  function askKey(event: KeyboardEvent) {
    if (composing(event)) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      if (!options.length) return
      event.preventDefault()
      active = (current + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
      void tick().then(() => root?.querySelector('.option[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
    } else if (event.key === 'Enter' && !event.shiftKey && !event.metaKey && !event.ctrlKey && !event.altKey) {
      event.preventDefault()
      if (event.repeat) return
      if (prompting) {
        if (query.trim()) launch(prompting, verbLabels[prompting], query.trim(), '')
      } else choose(current)
    } else if (event.key === 'Backspace' && prompting && !query) {
      event.preventDefault()
      prompting = null
    }
  }

  function shortcuts(event: KeyboardEvent) {
    if (event.defaultPrevented || composing(event) || event.repeat ||
        (event.target instanceof Element && event.target.closest('dialog, .context-menu'))) return
    if (event.key === 'Escape') {
      if (voice.active) return
      event.preventDefault()
      if (!applying) onclose(false, true)
    } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && (mode === 'review' || mode === 'preview')) {
      event.preventDefault()
      void apply()
    }
  }

</script>

<svelte:window onkeydown={shortcuts} />

{#snippet close(label: string)}
  <button type="button" class="ghost sm icon close" disabled={applying} aria-label={label} title={label + ' (Esc)'}
    aria-keyshortcuts="Escape" onclick={() => onclose(false, true)}><X size={14} strokeWidth={1.75} /></button>
{/snippet}

<!-- One action bar for a finished result: what it is, Apply, Retry, an adjust field and one close. -->
{#snippet bar(note: string)}
  <div class="row bar-row">
    <span class="chip" aria-live="polite">{note}</span>
    <form class="ask adjust" onsubmit={rerun}>
      <PenLine size={14} strokeWidth={1.75} />
      <input bind:value={refine} type="text" dir="auto" autocomplete="off" spellcheck="false" disabled={applying}
        aria-label="Adjust and rerun" title={title} placeholder="Refine the result" />
      {#if refine.trim()}<button class="ghost sm" disabled={applying}>Refine</button>{/if}
    </form>
    <button type="button" class="ghost sm icon" disabled={applying} aria-label={t('retry')} title={t('retry')} onclick={retry}>
      <RotateCcw size={14} strokeWidth={1.9} />
    </button>
    <button type="button" class="ghost sm" disabled={applying} aria-keyshortcuts="Escape"
      title="Discard (Esc)" onclick={() => onclose(false, true)}>Discard</button>
    <button type="button" class="primary sm" data-focus disabled={applying} aria-keyshortcuts="Meta+Enter Control+Enter"
      title="Apply (⌘Enter / Ctrl+Enter)" onclick={() => void apply()}><Check size={14} strokeWidth={1.9} />Apply</button>
  </div>
{/snippet}

<section class="inline-slip" class:bad={mode === 'error'} data-mode={mode} bind:this={root} aria-label="Inline action">
  <div class="slip-body" lang="en" dir="ltr">
    {#if mode === 'ask'}
      <div class="ask">
        <span class="chip scope">{scopeLabel(target.kind, target.scope.text)}</span>
        {#if prompting}<span class="chip verb">{verbLabels[prompting]}</span>{/if}
        <input bind:value={query} bind:this={askInput} data-focus type="text" dir="auto" autocomplete="off" spellcheck="false" role="combobox"
          aria-expanded={!!options.length} aria-controls={id + '-options'} aria-autocomplete="list"
          aria-activedescendant={options.length ? id + '-option-' + current : undefined}
          aria-label={prompting ? 'Prompt' : 'Ask, or pick an action'}
          placeholder={prompting === 'image' ? 'Describe an image' : prompting ? 'Describe what to write' : 'Ask, or pick an action'}
          oninput={() => { active = 0 }} onkeydown={askKey} />
        {#if hasVoice}
          <button
            type="button"
            class="ghost sm icon slip-voice"
            class:listening={slipVoiceActive && voice.phase === 'listening'}
            aria-label={slipVoiceActive ? 'Stop dictation' : 'Dictate instruction'}
            aria-pressed={slipVoiceActive && voice.phase === 'listening'}
            title={slipVoiceActive ? 'Stop dictation' : 'Dictate instruction'}
            disabled={voice.active && !slipVoiceActive}
            onpointerdown={e => e.preventDefault()}
            onclick={() => void voice.toggle({ kind: 'inline', element: askInput ?? null, canInsert: () => mode === 'ask' && !applying })}
          >
            {#if slipVoiceActive && voice.phase === 'listening'}
              <Square size={10} fill="currentColor" strokeWidth={2} aria-hidden="true" />
            {:else if slipVoiceActive && (voice.phase === 'preparing' || voice.phase === 'transcribing')}
              <LoaderCircle size={13} strokeWidth={2} class="voice-spin" aria-hidden="true" />
            {:else}
              <Mic size={14} strokeWidth={1.85} aria-hidden="true" />
            {/if}
          </button>
        {/if}
        <ModelPicker variant="slip" {onsetup} onpick={() => { harnessChoice = undefined }} />
        {@render close('Close')}
      </div>
      <div class="options" id={id + '-options'} role="listbox" aria-label="Actions">
        {#each options as option, index (option.id)}
          {@const Glyph = icon(option)}
          <button type="button" class="option" role="option" id={id + '-option-' + index} tabindex="-1"
            aria-selected={index === current} onpointermove={() => { active = index }}
            onmousedown={event => event.preventDefault()} onclick={() => choose(index)}>
            <span class="glyph" aria-hidden="true">{#if Glyph}<Glyph size={14} strokeWidth={1.75} />{/if}</span>
            <span class="name" dir="auto">{option.label}</span>
            <span class="hint" dir="auto">{option.hint}</span>
          </button>
        {/each}
      </div>
    {:else if mode === 'merge-field'}
      <form class="merge-form" onsubmit={applyMergeField}>
        <span class="chip verb"><Braces size={12} strokeWidth={2} />Field</span>
        <div class="merge-input-wrap">
          <input
            bind:value={mergeFieldName}
            data-focus
            type="text"
            dir="auto"
            autocomplete="off"
            spellcheck="false"
            aria-label="Merge field name"
            placeholder="field_name"
          />
        </div>
        <select
          class="merge-format"
          bind:value={mergeFieldFormat}
          aria-label="Field format"
        >
          {#each mergeFormatOptions as fmt (fmt.value)}
            <option value={fmt.value}>{fmt.label}</option>
          {/each}
        </select>
        {#if docDir === 'rtl'}
          <button
            type="button"
            class="ghost sm"
            aria-pressed={mergeFieldLTR}
            title="Isolate field value left-to-right inside RTL text"
            onclick={() => { mergeFieldLTR = !mergeFieldLTR }}
          >LTR</button>
        {/if}
        <div class="merge-actions">
          <button type="button" class="ghost sm" onclick={() => { mode = 'ask' }}>Back</button>
          <button type="submit" class="primary sm" disabled={!mergeFieldName.trim()}>
            <Braces size={13} strokeWidth={1.9} />Insert <code dir="auto">{`{{${mergePreviewField}}}`}</code>
          </button>
          {@render close('Close')}
        </div>
      </form>
    {:else if mode === 'thinking'}
      <div class="bar" aria-hidden="true"></div>
      <div class="row strip">
        {#if usedHarness}<span class="provider" title={provider?.label}><ProviderIcon provider={usedHarness} size={14} /></span>{/if}
        <span class="title" dir="auto" title={title}>{job?.label ?? ''}</span>
        <span class="status" role="log" aria-live="polite" aria-label={t('thinking')} dir="auto">{status}</span>
        {#if calls.length}
          <span class="chip" title={callsTitle} aria-label={t('mcpActivity') + ': ' + calls.length}>{calls.length} {calls.length === 1 ? 'call' : 'calls'}</span>
        {/if}
        <button type="button" class="sm" data-focus disabled={run?.stopRequested} onclick={stop}>
          <Square size={11} strokeWidth={2} />{t('stop')}
        </button>
      </div>
    {:else if mode === 'review' && review}
      {#if reviewWarnings.length}
        {@render warningBanner()}
      {/if}
      {@render bar(kept + '/' + review.kept.length + ' kept')}
    {:else if mode === 'preview'}
      {#if previewKind === 'image'}
        <div class="proposed image"><MarkdownContent text={proposed} vaultMedia /></div>
      {:else}
        <div class="grow-text proposed" dir="auto">
          <div class="text-measure" aria-hidden="true">{proposed + '​'}</div>
          <textarea bind:value={proposed} dir="auto" spellcheck="false" aria-label="Proposed text" disabled={applying}></textarea>
        </div>
        {#if reviewWarnings.length}
          {@render warningBanner()}
        {/if}
      {/if}
      {@render bar(previewNote)}
    {:else if mode === 'none'}
      <div class="row strip" role="status">
        <span class="title"><Check size={14} strokeWidth={1.9} />No changes suggested</span>
        <span class="grow"></span>
        <button type="button" class="sm" data-focus onclick={backToAsk}>Ask again</button>
        {@render close('Close')}
      </div>
    {:else if failure}
      <div class="row strip" role="alert">
        <span class="title warn"><TriangleAlert size={14} strokeWidth={1.9} />{failure.title}</span>
        <span class="status" dir="auto" title={failure.message + (title ? '\n' + title : '')}>{failure.message}</span>
        <button type="button" class="primary sm" data-focus onclick={retry}>
          <RotateCcw size={14} strokeWidth={1.9} />{failure.stale ? 'Rerun' : t('retry')}
        </button>
        {#if nextProvider && !failure.stale}
          <button type="button" class="sm" title={'Run the same request with ' + nextProvider.label} onclick={swap}>
            <ArrowLeftRight size={14} strokeWidth={1.9} />Try {nextProvider.label}
          </button>
        {/if}
        {#if !failure.stale}<button type="button" class="ghost sm" title="Your request is kept" onclick={backToAsk}>Edit request</button>{/if}
        {@render close('Discard')}
      </div>
    {/if}
  </div>
</section>

{#snippet warningBanner()}
  <div class="dhivehi-warnings">
    <button
      type="button"
      class="dhivehi-warn-pill"
      aria-expanded={warningsOpen}
      onclick={() => { warningsOpen = !warningsOpen }}
    >
      <TriangleAlert size={13} strokeWidth={2} />
      <span>{reviewWarningsSummary}</span>
      {#if warningsOpen}
        <ChevronUp size={13} strokeWidth={2} />
      {:else}
        <ChevronDown size={13} strokeWidth={2} />
      {/if}
    </button>
    {#if warningsOpen}
      <ul class="dhivehi-warn-list">
        {#each reviewWarnings as item}
          <li>
            {#if item.word}<strong dir="auto">{item.word}</strong>{/if}
            <span dir="auto">{item.message}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
{/snippet}

<style>
  /* The slip sits in the page flow under the text it works on, joined to it by
     the rule in the margin. It never covers the text, and every state is one
     compact bar (plus the action list while asking, or the proposed text). */
  .inline-slip {
    --slip-ring: inset 0 -1px var(--focus-ring);
    position: relative;
    flex: none;
    border-inline-start: 2px solid var(--accent-solid);
    border-start-end-radius: 10px;
    border-end-end-radius: 10px;
    background: var(--elevated);
    box-shadow: var(--raise-2), 0 7px 16px -6px light-dark(rgb(16 24 40 / 12%), rgb(0 0 0 / 32%));
    container: slip / inline-size;
    color: var(--ink);
    font-family: var(--ui-font);
    font-size: var(--fs-13);
    line-height: 1.4;
  }
  /* Outranks the block rhythm of the page, so the slip stays close to its text. */
  section.inline-slip { margin-block-start: 6px; }
  .inline-slip.bad { border-inline-start-color: var(--danger); background: color-mix(in srgb, var(--danger-tint) 55%, var(--surface)); }
  .slip-body {
    display: flex; flex-direction: column; gap: 5px; padding: 6px;
    text-align: start; user-select: none;
  }
  .slip-body > * { flex: none; min-inline-size: 0; }
  .row { display: flex; align-items: center; gap: 6px; min-inline-size: 0; min-block-size: 30px; }
  .row > :global(*) { min-inline-size: 0; }
  .row.strip { padding-inline-start: 6px; flex-wrap: wrap; }
  .row[role='alert'] .status { flex-basis: 12rem; white-space: normal; overflow-wrap: anywhere; }
  .bar-row { gap: 4px; padding-inline-start: 3px; }
  .bar-row .chip { margin-inline-end: 4px; }
  .inline-slip[data-mode='review'] .chip { background: var(--success-tint); color: color-mix(in srgb, var(--success) 80%, var(--ink)); }
  .grow { flex: 1 1 0; min-inline-size: 0; }
  .provider { display: inline-flex; align-items: center; flex: none; }
  .chip {
    flex: none;
    padding: 3px 7px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 550;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .chip.scope { max-inline-size: 38%; overflow: hidden; text-overflow: ellipsis; box-shadow: inset 0 0 0 1px var(--hover); }
  .chip.verb { background: var(--accent-tint); color: var(--accent); display: inline-flex; align-items: center; gap: 4px; }
  .merge-form {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    min-inline-size: 0;
    min-block-size: 34px;
    padding-inline-start: 3px;
  }
  .merge-input-wrap {
    flex: 1 1 6rem;
    min-inline-size: 90px;
    display: flex;
    align-items: center;
    padding-inline: 8px;
    border-radius: 6px;
    background: var(--surface);
  }
  .merge-input-wrap:focus-within { box-shadow: var(--slip-ring); }
  .merge-input-wrap input {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--ink);
    font-family: var(--mono-font);
    font-size: var(--fs-12);
  }
  .merge-input-wrap input:is(:focus, :focus-visible, :hover) { outline: none; border: 0; box-shadow: none; }
  .merge-format {
    flex: 0 1 auto;
    max-inline-size: 150px;
    min-block-size: 28px;
    padding: 2px 8px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--paper);
    color: var(--ink);
    font-size: var(--fs-12);
  }
  .merge-actions {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-inline-start: auto;
    flex: none;
  }
  .merge-form button code {
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    font-weight: 500;
  }
  .title { display: inline-flex; align-items: center; flex: 0 1 auto; gap: 6px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .title :global(svg) { flex: none; }
  .title.warn { flex: none; }
  .title.warn :global(svg) { color: var(--danger); }
  .status { flex: 1 1 0; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font-size: var(--fs-12); }
  .row button { flex: none; }
  .row button:not(.primary, .ghost) { border-color: var(--line); background: var(--paper); }
  .close { color: var(--muted); }

  /* One field filters the actions and takes a free instruction. */
  .ask {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    min-block-size: 36px;
    padding-block: 1px 6px;
    padding-inline: 3px 0;
    box-shadow: inset 0 -1px var(--line);
    color: var(--muted);
  }
  .ask:focus-within { box-shadow: var(--slip-ring); }
  .ask > :global(svg) { flex: none; }
  .ask :global(.picker-trigger.slip) { block-size: 26px; background: var(--surface); border-color: transparent; }
  .ask :global(.picker-trigger.slip:is(:hover, [aria-expanded="true"])) { background: var(--selection); }
  .ask .close { flex: none; }
  .ask .slip-voice { flex: none; color: var(--muted); }
  .ask .slip-voice:hover:not(:disabled) { color: var(--ink); }
  .ask .slip-voice.listening { background: var(--selection); color: var(--accent); }
  .ask .slip-voice :global(.voice-spin) { animation: slip-voice-spin 900ms linear infinite; }
  @keyframes slip-voice-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .ask .slip-voice :global(.voice-spin) { animation: none; }
  }
  .ask input {
    flex: 1 1 6rem;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 0 2px;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--ink);
    font-family: var(--ui-font);
    font-size: var(--fs-13);
  }
  /* The field's container shows focus, so the input itself draws nothing. */
  .ask input:is(:focus, :focus-visible, :hover) { outline: none; border: 0; box-shadow: none; }
  .ask.adjust { flex: 1 1 10rem; min-block-size: 28px; padding-block: 0; padding-inline: 8px 2px; border-radius: 6px; background: var(--surface); }
  .ask.adjust button { color: var(--accent); }
  .ask.adjust input { min-block-size: 26px; }

  .options { display: flex; flex-direction: column; gap: 1px; max-block-size: 185px; overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin; }
  .options:empty { display: none; }
  .option {
    display: flex;
    flex: none;
    justify-content: flex-start;
    gap: 9px;
    inline-size: 100%;
    min-block-size: 30px;
    padding: 4px 9px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    box-shadow: none;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 450;
    text-align: start;
  }
  .option:hover:not(:disabled) { background: transparent; }
  .option[aria-selected='true'], .option[aria-selected='true']:hover {
    background: var(--selection); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 10%, transparent);
    font-weight: 550;
  }
  .glyph { display: grid; place-items: center; flex: none; inline-size: 16px; color: var(--muted); }
  .option[aria-selected='true'] .glyph { color: var(--accent); }
  .name { flex: none; max-inline-size: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .hint { min-inline-size: 0; margin-inline-start: auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font-size: var(--fs-12); font-weight: 400; }

  /* Running: a thin progress line over one status row. */
  .bar { position: absolute; inset: 0 0 auto; block-size: 2px; overflow: hidden; }
  .bar::before {
    content: '';
    position: absolute;
    inset: 0;
    inline-size: 35%;
    background: var(--accent-solid);
    animation: slide 1.3s ease-in-out infinite;
  }
  @keyframes slide { from { translate: -100%; } to { translate: 300%; } }

  /* Proposed text that replaces or joins the page. It stays editable. */
  .proposed {
    border-radius: 7px;
    background: var(--success-tint);
    font-family: var(--writing-font);
    font-size: var(--writing-size);
    line-height: var(--writing-leading);
    text-align: start;
  }
  .proposed:focus-within { box-shadow: var(--slip-ring); }
  .proposed.image { padding: 6px 10px; }
  .proposed textarea, .proposed .text-measure { margin: 0; padding: 6px 10px; border: 0; }
  .proposed textarea { overflow: hidden; border-radius: 7px; background: transparent; color: var(--ink); }
  .proposed textarea:is(:focus, :focus-visible, :hover) { outline: none; border: 0; box-shadow: none; }

  .dhivehi-warnings {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 4px 2px 2px;
  }
  .dhivehi-warn-pill {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 24px;
    padding: 3px 9px;
    border: 1px solid color-mix(in srgb, var(--warning, #c8891a) 35%, var(--line));
    border-radius: var(--r-pill, 999px);
    background: color-mix(in srgb, var(--warning, #c8891a) 10%, var(--surface));
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    cursor: pointer;
    outline: none;
  }
  .dhivehi-warn-pill:hover {
    background: color-mix(in srgb, var(--warning, #c8891a) 16%, var(--surface));
  }
  .dhivehi-warn-pill:focus-visible {
    box-shadow: 0 0 0 2px var(--line);
  }
  .dhivehi-warn-list {
    margin: 0;
    padding: 6px 10px;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
    max-block-size: 140px;
    overflow-y: auto;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: var(--surface);
    font-size: var(--fs-12);
    color: var(--muted);
  }
  .dhivehi-warn-list li {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
  }
  .dhivehi-warn-list strong {
    color: var(--ink);
    font-weight: 600;
  }

  @media (prefers-reduced-motion: reduce) {
    .bar::before { animation: none; inline-size: 100%; opacity: .5; }
  }
  @container slip (max-width: 460px) {
    .hint { display: none; }
    .bar-row { flex-wrap: wrap; }
    .bar-row .chip { margin-inline-end: auto; }
    .ask.adjust { order: -1; flex-basis: 100%; }
  }
  @container slip (max-width: 380px) {
    .ask { gap: 4px; }
    .ask :global(.picker-trigger.slip:has(.trigger-icon) .trigger-model) { display: none; }
  }
  @container slip (max-width: 335px) {
    .chip.scope { display: none; }
  }
  @media print {
    .inline-slip { display: none; }
  }
</style>

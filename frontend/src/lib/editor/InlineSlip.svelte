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
    ArrowLeftRight, ArrowRight, Check, CornerDownLeft, ImagePlus, Languages, MessageCircle, Palette, PenLine, Plus,
    Repeat, RotateCcw, Sparkles, SpellCheck, Square, TextCursorInput, TriangleAlert, X,
  } from '@lucide/svelte'
  import { onMount, tick, untrack } from 'svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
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
  import { studio } from '../stores/workspace.svelte'
  import {
    actionOptions, changeCount, diffWords, insertPadding, jobLabel, mostlyRewritten, resultText, scopeLabel,
    toneInstruction, verbLabels, verbRequest, type ActionOption, type InlineActionName, type Verb,
  } from './inlineActions'
  import { addsInstructions, registers, tone } from './registers'

  let { documentId, target, body, blocks, review = $bindable(), busy = $bindable(), onclose, onsetup, onblock, onreopen }: {
    documentId: string
    target: SlipTarget
    /** The current document text. */
    body: string
    blocks: SlipBlock[]
    review: SlipReview | null
    busy: boolean
    onclose: (applied: boolean, refocus: boolean) => void
    onsetup: () => void
    ondesign?: () => void
    onblock: (token: string) => void
    onreopen: (instruction: string) => void
  } = $props()

  type Mode = 'ask' | 'thinking' | 'review' | 'preview' | 'none' | 'error'
  type Job = {
    verb: Verb; label: string; instruction: string; language: string; register: string; action: InlineActionName; prompt: string
    /** The plugin action this job runs, if any. */
    plugin?: InlineActionEntry
    /** The plugin produces the result itself, without an AI run. */
    local?: boolean
  }

  const id = $props.id()
  let root: HTMLElement
  let mode = $state<Mode>('ask')
  let query = $state(untrack(() => target.initial ?? ''))
  let prompting = $state<'draft' | 'image' | null>(null)
  let active = $state(0)
  let register = $state('keep')
  let job = $state.raw<Job | null>(null)
  let harnessChoice = $state<HarnessId>()
  let usedHarness = $state<HarnessId>()
  let runId = $state('')
  let starting = $state(false)
  let applying = $state(false)
  let failure = $state.raw<{ title: string; message: string; stale?: boolean } | null>(null)
  let previewKind = $state<'replace' | 'insert' | 'image'>('replace')
  let proposed = $state('')
  let refine = $state('')
  let request: InlineRequest | undefined
  let localAbort: AbortController | undefined
  let localContext: InlineActionContext | undefined
  let settledRun = ''
  // Stopping or restarting abandons a start that is still in flight.
  let attempt = 0
  let disposed = false
  let paused = false

  const profiles = $derived(studio.styles.filter(addsInstructions))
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
    image: imageProviders.some(item => assistant.imageAvailable(item.id)) || !assistant.harnesses,
    languages: translationLanguages, blocks,
    pluginActions: plugins.inlineActions.filter(entry => plugins.isVisible(entry)),
  }))
  const current = $derived(Math.min(active, options.length - 1))
  const registerChoice = $derived.by(() => {
    if (register.startsWith('profile:')) {
      const profile = profiles.find(item => item.id === register.slice(8))
      if (!profile) return null
      const style = tone(profile.register)
      return { label: profile.name, instruction: 'Use the style profile ' + profile.name +
        ' in place of the document’s default style.' + (style ? ' Use ' + style.tone + '.' : '') +
        (profile.instructions.trim() ? '\n' + profile.instructions : '') }
    }
    const item = registers.find(entry => entry.id === register)
    return item ? { label: item.label, instruction: toneInstruction(item.tone) } : null
  })
  const title = $derived(job ? jobLabel(job.label, job.instruction, job.register) : '')
  const kept = $derived(review ? review.kept.filter(Boolean).length : 0)
  const thoughts = $derived(run?.activity.filter(item => item.kind === 'thinking').slice(-4) ?? [])
  const calls = $derived(run?.activity.filter(item => item.kind === 'mcp') ?? [])
  const status = $derived(job?.local ? 'Running ' + job.label : thoughts.length ? '' : run?.text ? t('writing') : t('waitingProvider'))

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
    if (option.kind === 'block') return blocks.find(block => block.token === option.token)?.icon
    if (option.kind === 'plugin') return resolvePluginIcon(option.icon)
    return { polish: Sparkles, grammar: SpellCheck, translate: Languages, continue: ArrowRight, ask: MessageCircle,
      insert: TextCursorInput, draft: Plus, image: ImagePlus }[option.verb!]
  }

  function choose(index: number) {
    const option = options[index]
    if (!option) return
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
    const style = verb === 'image' || target.kind === 'line' ? null : registerChoice
    const built = verbRequest(verb, target.kind, instruction, style?.instruction ?? '')
    job = { verb, label, instruction, language, register: style?.label ?? '', action: built.action, prompt: built.instruction }
    last = { verb, label, instruction, language }
    request = undefined
    void start()
  }

  /** Runs a plugin inline action: its own `run`, or an AI run with the plugin's prompt. */
  function runPlugin(entry: InlineActionEntry, instruction: string) {
    const style = entry.supportsRegister === false || target.kind === 'line' ? null : registerChoice
    const line = target.kind === 'line'
    const built = verbRequest(line ? 'draft' : 'ask', target.kind, instruction, style?.instruction ?? '')
    job = { verb: line ? 'draft' : 'ask', label: entry.label, instruction, language: '', register: style?.label ?? '',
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
      register: task.register,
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
    if (!text.trim()) return
    const task = job
    if (local && task) return applyLocal(task, text)
    const { version } = request!.target
    applying = true
    try {
      const applied = await editor.applyInline(document => {
        if (document.id !== documentId || document.version !== version) throw new Error(t('inlinePreviewChanged'))
        return ai.ApplyInlineAction({ runId, text, replaceBody: false })
      })
      if (disposed) return
      if (applied && task?.plugin) {
        plugins.applyInlineAction(task.plugin, text, localContext ?? pluginContext(task))
      }
      if (applied) onclose(true, true)
      else fail('Not applied', editor.error || t('inlinePreviewChanged'), true)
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
      plugins.applyInlineAction(task.plugin!, text, localContext ?? pluginContext(task))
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
      event.preventDefault()
      if (!applying) onclose(false, true)
    } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && (mode === 'review' || mode === 'preview')) {
      event.preventDefault()
      void apply()
    }
  }

  function formatArguments(value: string) {
    try { return JSON.stringify(JSON.parse(value), null, 2) }
    catch { return value }
  }
</script>

<svelte:window onkeydown={shortcuts} />

{#snippet actions()}
  <button type="button" class="primary sm" data-focus disabled={applying} aria-keyshortcuts="Meta+Enter Control+Enter"
    title="Apply (⌘Enter)" onclick={() => void apply()}><Check size={14} strokeWidth={1.9} />Apply</button>
  <button type="button" class="sm" disabled={applying} onclick={retry}><RotateCcw size={14} strokeWidth={1.9} />{t('retry')}</button>
  <button type="button" class="ghost sm" disabled={applying} title="Discard (Esc)" aria-keyshortcuts="Escape"
    onclick={() => onclose(false, true)}>{t('discard')}</button>
{/snippet}

{#snippet adjust()}
  <form class="ask adjust" onsubmit={rerun}>
    <PenLine size={15} strokeWidth={1.75} />
    <input bind:value={refine} type="text" dir="auto" autocomplete="off" spellcheck="false" disabled={applying}
      aria-label="Adjust and rerun" placeholder="Adjust, for example shorter" />
  </form>
{/snippet}

<section class="inline-slip" class:bad={mode === 'error'} bind:this={root} aria-label="Inline action">
  <div class="slip-body" lang="en" dir="ltr">
    {#if mode === 'ask'}
      <div class="row head">
        <span class="chip">{scopeLabel(target.kind, target.scope.text)}</span>
        <span class="grow"></span>
        <button type="button" class="ghost sm icon" aria-label="Close" title="Close (Esc)" onclick={() => onclose(false, true)}>
          <X size={15} strokeWidth={1.75} />
        </button>
      </div>
      <div class="ask">
        <PenLine size={15} strokeWidth={1.75} />
        {#if prompting}<span class="chip verb">{verbLabels[prompting]}</span>{/if}
        <input bind:value={query} data-focus type="text" dir="auto" autocomplete="off" spellcheck="false" role="combobox"
          aria-expanded={!!options.length} aria-controls={id + '-options'} aria-autocomplete="list"
          aria-activedescendant={options.length ? id + '-option-' + current : undefined}
          aria-label={prompting ? 'Prompt' : 'Ask, or pick an action'}
          placeholder={prompting === 'image' ? 'Describe an image' : prompting ? 'Describe what to write' : 'Ask, or pick an action'}
          oninput={() => { active = 0 }} onkeydown={askKey} />
      </div>
      <div class="options" id={id + '-options'} role="listbox" aria-label="Actions">
        {#each options as option, index (option.id)}
          {@const Glyph = icon(option)}
          <button type="button" class="option" role="option" id={id + '-option-' + index} tabindex="-1"
            aria-selected={index === current} onpointermove={() => { active = index }}
            onmousedown={event => event.preventDefault()} onclick={() => choose(index)}>
            <span class="glyph" aria-hidden="true">{#if Glyph}<Glyph size={15} strokeWidth={1.75} />{/if}</span>
            <span class="name" dir="auto">{option.label}</span>
            <span class="hint" dir="auto">{option.hint}</span>
            <span class="enter" aria-hidden="true"><CornerDownLeft size={13} strokeWidth={1.75} /></span>
          </button>
        {/each}
      </div>
      {#if target.kind !== 'line'}
        <fieldset class="dial">
          <legend>Register</legend>
          <label title="Keep the document’s style">
            <input type="radio" name={id + '-register'} value="keep" bind:group={register} /><span>Keep</span>
          </label>
          {#each registers as item (item.id)}
            <label title={item.tone}>
              <input type="radio" name={id + '-register'} value={item.id} bind:group={register} /><span>{item.label}</span>
            </label>
          {/each}
          {#each profiles as profile (profile.id)}
            <label title={profile.name}>
              <input type="radio" name={id + '-register'} value={'profile:' + profile.id} bind:group={register} />
              <span dir="auto">{profile.name}</span>
            </label>
          {/each}
        </fieldset>
      {/if}
      <div class="row foot">
        <ModelPicker variant="slip" {onsetup} onpick={() => { harnessChoice = undefined }} />
        <span class="keys"><kbd>↑</kbd><kbd>↓</kbd> choose <kbd>Enter</kbd> run <kbd>Esc</kbd> close</span>
      </div>
    {:else if mode === 'thinking'}
      <div class="bar" aria-hidden="true"></div>
      <div class="row">
        <span class="title grow" dir="auto">{title}</span>
        <span class="meta provider">{#if usedHarness}<ProviderIcon provider={usedHarness} size={14} />{/if}{provider?.label ?? ''}</span>
        <button type="button" class="sm" data-focus disabled={run?.stopRequested} onclick={stop}>
          <Square size={12} strokeWidth={2} />{t('stop')}
        </button>
      </div>
      <div class="log" role="log" aria-live="polite" aria-label={t('thinking')}>
        {#each thoughts as thought}<p dir="auto">{thought.text}</p>{/each}
        {#if status}<p>{status}</p>{/if}
      </div>
      {#if calls.length}
        <ul class="calls" aria-label={t('mcpActivity')}>
          {#each calls as call (call.callId)}
            <li title={formatArguments(call.arguments)}><code>{call.toolName}</code> <span>{call.status}</span></li>
          {/each}
        </ul>
      {/if}
    {:else if mode === 'review' && review}
      <div class="row">
        <span class="grow">
          <span class="title" dir="auto">{title}</span>
          <span class="meta block" aria-live="polite">{kept} of {review.kept.length} {review.kept.length === 1 ? 'change' : 'changes'} kept. Click a change in the text to keep or revert it.</span>
        </span>
        {@render actions()}
      </div>
      {@render adjust()}
    {:else if mode === 'preview'}
      <div class="row">
        <span class="title grow" dir="auto">{title}</span>
        <span class="chip">{previewKind === 'replace' ? target.kind === 'selection' ? 'Replaces the selection' : 'Replaces the paragraph'
          : previewKind === 'image' ? 'Adds an image' : 'Adds text here'}</span>
      </div>
      {#if previewKind === 'image'}
        <div class="proposed image"><MarkdownContent text={proposed} vaultMedia /></div>
      {:else}
        <div class="grow-text proposed" dir="auto">
          <div class="text-measure" aria-hidden="true">{proposed + '​'}</div>
          <textarea bind:value={proposed} dir="auto" spellcheck="false" aria-label="Proposed text" disabled={applying}></textarea>
        </div>
      {/if}
      <div class="row"><span class="grow"></span>{@render actions()}</div>
      {@render adjust()}
    {:else if mode === 'none'}
      <div class="row">
        <span class="grow">
          <span class="title"><Check size={15} strokeWidth={1.9} />No changes suggested</span>
          <span class="meta block">Nothing was changed.</span>
        </span>
        <button type="button" class="sm" onclick={backToAsk}>Ask again</button>
        <button type="button" class="primary sm" data-focus onclick={() => onclose(false, true)}>Done</button>
      </div>
    {:else if failure}
      <div class="row top" role="alert">
        <span class="grow">
          <span class="title warn"><TriangleAlert size={15} strokeWidth={1.9} />{failure.title}</span>
          <span class="meta block" dir="auto">{failure.message}</span>
          {#if title}<span class="chip kept" dir="auto" title="Your request is kept">{title}</span>{/if}
        </span>
        <button type="button" class="primary sm" data-focus onclick={retry}>
          <RotateCcw size={14} strokeWidth={1.9} />{failure.stale ? 'Rerun' : t('retry')}
        </button>
        {#if nextProvider && !failure.stale}
          <button type="button" class="sm" title={'Run the same request with ' + nextProvider.label} onclick={swap}>
            <ArrowLeftRight size={14} strokeWidth={1.9} />Try {nextProvider.label}
          </button>
        {/if}
        {#if !failure.stale}<button type="button" class="ghost sm" onclick={backToAsk}>Edit request</button>{/if}
        <button type="button" class="ghost sm" onclick={() => onclose(false, true)}>{t('discard')}</button>
      </div>
    {/if}
  </div>
</section>

<style>
  /* The slip sits in the page flow under the text it works on, joined to it by
     the rule in the margin. It never covers the text. */
  .inline-slip {
    --slip-ring: 0 0 0 2px var(--focus-ring);
    position: relative;
    flex: none;
    border-inline-start: 2px solid var(--accent-solid);
    border-radius: 0 10px 10px 0;
    background: color-mix(in srgb, var(--surface) 55%, var(--paper));
    box-shadow: 0 0 0 1px var(--line);
    color: var(--ink);
    font-family: var(--ui-font);
    font-size: var(--fs-control);
    line-height: 1.45;
    overflow: hidden;
  }
  /* Outranks the block rhythm of the page, so the slip stays close to its text. */
  section.inline-slip { margin-block-start: 6px; }
  .inline-slip:dir(rtl) { border-radius: 10px 0 0 10px; }
  .inline-slip.bad { border-inline-start-color: var(--danger); background: color-mix(in srgb, var(--danger-tint) 55%, var(--surface)); }
  .slip-body { display: grid; gap: 8px; padding: 10px 12px; text-align: start; }
  .row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; min-inline-size: 0; }
  .row > :global(*) { min-inline-size: 0; max-inline-size: 100%; }
  .row.top { align-items: flex-start; }
  .grow { flex: 1 1 140px; min-inline-size: 0; }
  .meta { color: var(--muted); font-size: var(--fs-12); }
  .meta.block { display: block; margin-block-start: 2px; }
  .provider { display: inline-flex; align-items: center; gap: 6px; }
  .chip {
    padding: 2px 8px;
    border-radius: var(--r-chip);
    background: var(--hover);
    color: var(--muted);
    font-size: var(--fs-12);
    white-space: nowrap;
  }
  .chip.verb { flex: none; background: var(--accent-tint); color: var(--accent); }
  .chip.kept { display: inline-block; max-inline-size: 100%; margin-block-start: 8px; overflow: hidden; text-overflow: ellipsis; vertical-align: top; }
  .title { display: flex; align-items: center; gap: 7px; font-weight: 600; overflow-wrap: anywhere; }
  .title.warn :global(svg) { flex: none; color: var(--danger); }
  .row button { flex: none; }
  .row button:not(.primary, .ghost) { border-color: var(--line); background: var(--paper); }

  /* One field filters the actions and takes a free instruction. */
  .ask {
    display: flex;
    align-items: center;
    gap: 8px;
    min-block-size: 34px;
    padding-inline: 10px;
    border-radius: 8px;
    background: var(--paper);
    box-shadow: 0 0 0 1px var(--line);
    color: var(--muted);
  }
  .ask:focus-within { box-shadow: var(--slip-ring); }
  .ask > :global(svg) { flex: none; }
  .ask input {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 30px;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--ink);
    font-family: var(--ui-font);
    font-size: 14px;
  }
  /* The field's container shows focus, so the input itself draws nothing. */
  .ask input:is(:focus, :focus-visible, :hover) { outline: none; border: 0; box-shadow: none; }

  .options { display: grid; gap: 1px; max-block-size: 264px; overflow: auto; overscroll-behavior: contain; scrollbar-width: thin; }
  .options:empty { display: none; }
  .option {
    display: flex;
    justify-content: start;
    gap: 9px;
    inline-size: 100%;
    min-block-size: 32px;
    padding: 4px 8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    box-shadow: none;
    color: var(--ink);
    font-weight: 450;
    text-align: start;
  }
  .option:hover:not(:disabled) { background: transparent; }
  .option[aria-selected='true'], .option[aria-selected='true']:hover { background: var(--accent-tint); }
  .glyph { display: grid; place-items: center; flex: none; inline-size: 16px; color: var(--muted); }
  .option[aria-selected='true'] .glyph { color: var(--accent); }
  .name { flex: none; max-inline-size: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .hint { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font-size: 12.5px; font-weight: 400; }
  .enter { display: none; margin-inline-start: auto; color: var(--muted); }
  .option[aria-selected='true'] .enter { display: grid; }

  /* Register dial. */
  .dial {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
    margin: 0;
    padding: 8px 0 0;
    border: 0;
    border-block-start: 1px solid var(--line);
  }
  .dial legend { float: inline-start; margin-inline-end: 4px; padding: 0; color: var(--muted); font-size: var(--fs-12); line-height: 26px; }
  .dial label { position: relative; display: block; min-inline-size: 0; max-inline-size: 100%; font-weight: 400; }
  .dial input { position: absolute; inset: 0; inline-size: 100%; block-size: 100%; margin: 0; padding: 0; opacity: 0; cursor: pointer; }
  .dial span {
    display: block;
    block-size: 26px;
    padding-inline: 9px;
    border: 1px solid var(--line);
    border-radius: 7px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 24px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dial input:checked + span { border-color: transparent; background: var(--accent-tint); color: var(--accent); font-weight: 550; }
  .dial input:focus-visible + span { outline: 2px solid var(--focus-ring); outline-offset: 2px; }

  .foot { justify-content: space-between; color: var(--muted); font-size: var(--fs-12); }
  .keys { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 4px; }
  kbd {
    padding: 2px 5px;
    border: 1px solid color-mix(in srgb, currentColor 26%, transparent);
    border-radius: 5px;
    font: 11px/1 var(--ui-font);
    white-space: nowrap;
  }
  .keys kbd:not(:first-child) { margin-inline-start: 6px; }
  .keys kbd + kbd { margin-inline-start: 0; }

  /* Running. */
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
  .log { display: grid; gap: 2px; max-block-size: 6lh; overflow: auto; scrollbar-width: thin; color: var(--muted); font-size: var(--fs-13); }
  .log p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  .log p:last-child { color: var(--ink); }
  .calls { display: flex; flex-wrap: wrap; gap: 4px; max-block-size: 4lh; margin: 0; padding: 0; overflow: auto; list-style: none; font-size: var(--fs-12); }
  .calls li { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; padding: 2px 7px; border-radius: var(--r-chip); background: var(--hover); }
  .calls code { overflow-wrap: anywhere; font-size: var(--fs-11); }
  .calls span { color: var(--muted); }

  /* Proposed text that replaces or joins the page. It stays editable. */
  .proposed {
    border-radius: 8px;
    background: var(--success-tint);
    font-family: var(--writing-font);
    font-size: var(--writing-size);
    line-height: var(--writing-leading);
    text-align: start;
  }
  .proposed:focus-within { box-shadow: var(--slip-ring); }
  .proposed.image { padding: 6px 10px; }
  .proposed textarea, .proposed .text-measure { margin: 0; padding: 6px 10px; border: 0; }
  .proposed textarea { overflow: hidden; border-radius: 8px; background: transparent; color: var(--ink); }
  .proposed textarea:is(:focus, :focus-visible, :hover) { outline: none; border: 0; box-shadow: none; }

  @media (prefers-reduced-motion: reduce) {
    .bar::before { animation: none; inline-size: 100%; opacity: .5; }
  }
  @container desk (max-width: 540px) {
    .hint, .keys { display: none; }
  }
  @media (max-width: 520px) {
    .hint, .keys { display: none; }
  }
  @media print {
    .inline-slip { display: none; }
  }
</style>

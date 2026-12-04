<script module lang="ts">
  import type { AIChoice } from './providers'

  export type SelectionAction = { action: 'rewrite'; instruction: string } |
    { action: 'translate'; language: string }
  export type InlineCommand = AIChoice & (SelectionAction | { action: 'insert' | 'imagine'; instruction: string })
</script>

<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import { cubicInOut } from 'svelte/easing'
  import { Sparkles } from '@lucide/svelte'
  import { ai, type InlineRequest, type InlineSelection } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import { t } from '../i18n.svelte'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { hooks } from '../plugins/core.svelte'
  import { providers } from './providers'

  let { documentId, selection, command, source, preview, editable = $bindable(),
    onstream, onclose }: {
    documentId: string
    selection: InlineSelection
    command: InlineCommand
    source: string
    preview: string | null
    editable: boolean
    onstream: (body: string, caret: number) => void
    onclose: (kept: boolean) => void
  } = $props()

  let runId = $state('')
  let starting = $state(false)
  let applying = $state(false)
  let error = $state('')
  let prepared = $state.raw<{ request: InlineRequest; prefix: string; suffix: string }>()
  let disposed = false
  let paused = false
  let run = $derived(assistant.runs[runId])
  let running = $derived(starting || (run ? !run.settled : !error))
  // Plugins may transform the finished output through the ai:response filter.
  // The review waits for them, so the user confirms exactly what will be applied.
  let filtered = $state.raw<{ runId: string; text: string }>()
  let outputReady = $derived(!!run?.settled && !!run.text.trim() &&
    (run.status === 'done' || run.status === 'cancelled'))
  let output = $derived(filtered && filtered.runId === runId ? filtered.text : run?.text)
  let reviewable = $derived(outputReady && (filtered?.runId === runId || !hooks.hasFilter('ai:response')))
  let provider = $derived(providers.find(item => item.id === command.harness))
  let choiceLabel = $derived([provider?.label, command.model || t('defaultModel')].join(' · '))
  // The reviewed replacement, including any edits the user made in place.
  let replacement = $derived.by(() => {
    if (!prepared || preview === null) return output ?? ''
    const { prefix, suffix } = prepared
    return preview.length >= prefix.length + suffix.length && preview.startsWith(prefix) && preview.endsWith(suffix)
      ? preview.slice(prefix.length, preview.length - suffix.length)
      : output ?? ''
  })
  let showDiff = $derived(reviewable && command.action !== 'imagine' && !!replacement.trim())
  let removed = $derived(command.action === 'insert' ? '' : selection.text)
  let thoughts = $derived(run?.activity.filter(item => item.kind === 'thinking') ?? [])
  let calls = $derived(run?.activity.filter(item => item.kind === 'mcp') ?? [])
  let feed = $state<HTMLDivElement>()
  let followThinking = true
  const reduceMotion = matchMedia('(prefers-reduced-motion: reduce)').matches

  $effect(() => {
    if (feed && run?.thinking && followThinking) feed.scrollTop = feed.scrollHeight
  })
  let notice = $derived(error || run?.error || run?.connectionError || (!running && !outputReady
    ? (run?.status === 'cancelled' ? t('stopped') : t('noGeneratedText')) : ''))

  $effect(() => { editable = command.action !== 'imagine' && reviewable && !applying })

  $effect(() => {
    if (!outputReady || !run || filtered?.runId === runId || !hooks.hasFilter('ai:response')) return
    const id = runId
    const text = run.text
    void hooks.applyFilters('ai:response', text, { action: command.action, harness: command.harness,
      model: command.model, documentId, instruction: command.action === 'translate' ? '' : command.instruction,
    }).then((result: unknown) => {
      if (!disposed && id === runId) filtered = { runId: id, text: typeof result === 'string' && result.trim() ? result : text }
    })
  })

  $effect(() => {
    const text = output
    if (!prepared || !text) return
    const { prefix, suffix } = prepared
    let replacement = text.replace(/\r\n?/g, '\n')
    if (command.action === 'imagine') {
      const before = prefix.trim() ? '\n'.repeat(Math.max(0, 2 - (prefix.match(/\n+$/)?.[0].length ?? 0))) : ''
      const after = suffix.trim() ? '\n'.repeat(Math.max(0, 2 - (suffix.match(/^\n+/)?.[0].length ?? 0))) : ''
      replacement = before + replacement + after
    }
    untrack(() => onstream(prefix + replacement + suffix, prefix.length + replacement.length))
  })

  onMount(() => {
    void start()
    return () => {
      disposed = true
      if (runId) assistant.discardInline(runId)
      if (paused) editor.resumeAfterInline()
    }
  })

  async function start() {
    if (starting || applying) return
    starting = true
    error = ''
    try {
      if (!paused) {
        paused = await editor.pauseForInline(documentId)
        if (disposed) {
          if (paused) editor.resumeAfterInline()
          return
        }
        if (!paused) throw new Error(editor.error || t('resolveFirst'))
      }
      const document = editor.draft?.document
      if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== source) {
        throw new Error(t('inlineSelectionChanged'))
      }
      if (!prepared) {
        const { start, end, text } = selection
        const request = {
          target: { documentId, version: document.version, selection: { start, end, text } },
          scope: { projectId: document.projectId, documentId },
          action: command.action,
          language: command.action === 'translate' ? command.language : '',
          instruction: command.action === 'translate' ? '' : command.instruction,
          harness: command.harness,
          model: command.model,
        }
        prepared = { request, prefix: source.slice(0, start), suffix: source.slice(end) }
      }
      if (editor.conflict || document.version !== prepared.request.target.version) {
        throw new Error(t('inlinePreviewChanged'))
      }
      const id = await assistant.startInline(prepared.request)
      if (disposed) { assistant.discardInline(id); return }
      runId = id
    } catch (cause) {
      if (!disposed) error = errorMessage(cause)
    } finally {
      starting = false
    }
  }

  async function keep() {
    if (!prepared || !reviewable || applying || preview === null) return
    const { request, prefix, suffix } = prepared
    const onlyRange = preview.length >= prefix.length + suffix.length &&
      preview.startsWith(prefix) && preview.endsWith(suffix)
    if (!onlyRange && command.action !== 'insert') return
    const text = onlyRange ? preview.slice(prefix.length, preview.length - suffix.length) : preview
    applying = true
    error = ''
    try {
      const applied = await editor.applyInline(document => {
        if (document.id !== documentId || document.version !== request.target.version) {
          throw new Error(t('inlinePreviewChanged'))
        }
        return ai.ApplyInlineAction({ runId, text, replaceBody: !onlyRange })
      })
      if (disposed) return
      if (applied) onclose(true)
      else error = editor.error || t('inlinePreviewChanged')
    } finally {
      applying = false
    }
  }

  function retry() {
    if (runId) assistant.discardInline(runId)
    runId = ''
    followThinking = true
    onstream(source, selection.end)
    void start()
  }

  function formatArguments(value: string) {
    try { return JSON.stringify(JSON.parse(value), null, 2) }
    catch { return value }
  }

  function shortcuts(event: KeyboardEvent) {
    if (applying || event.defaultPrevented || event.isComposing || event.repeat ||
        (event.target instanceof Element && event.target.closest('dialog'))) return
    if (event.key === 'Escape') {
      event.preventDefault()
      onclose(false)
    } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && reviewable) {
      event.preventDefault()
      void keep()
    }
  }
</script>

<svelte:window onkeydown={shortcuts} />

<div class="inline-pill" class:running class:review={showDiff} role="group" aria-label={t('inlineAI')}>
  {#if showDiff}
    <div class="diff" role="group" aria-label={t('reviewChanges')}>
      {#if removed.trim()}<p class="del" dir="auto"><span class="sr-only">−</span>{removed.trim()}</p>{/if}
      <p class="ins" dir="auto"><span class="sr-only">+</span>{replacement.trim()}</p>
    </div>
  {/if}
  <div class="controls">
    {#if running || (outputReady && !reviewable)}
      <span class="pulse" aria-hidden="true"></span>
      <span class="provider" title={choiceLabel}>{choiceLabel}</span>
      <button type="button" class="ghost" disabled={run?.stopRequested || (!!run && !activeRun(run.status))}
        onclick={() => runId ? void assistant.stop(runId) : onclose(false)}>{t('stop')}</button>
    {:else}
      <Sparkles size={14} strokeWidth={1.75} />
      {#if showDiff}<span class="provider quiet" title={choiceLabel}>{choiceLabel}</span>{/if}
      <span class="actions">
        <button type="button" class="ghost" disabled={applying} onclick={retry}>{t('retry')}</button>
        <button type="button" class="secondary" disabled={applying} aria-keyshortcuts="Escape"
          title={t('discard') + ' (Esc)'} onclick={() => onclose(false)}>{t('discard')}</button>
        {#if reviewable}
          <button type="button" class="primary" disabled={applying} aria-keyshortcuts="Meta+Enter Control+Enter"
            title={t('keep') + ' (⌘Enter)'} onclick={() => void keep()}>{t(applying ? 'keeping' : 'keep')}</button>
        {/if}
      </span>
    {/if}
    {#if notice}<span class="notice" role="status" title={notice}>{notice}</span>{/if}
  </div>
  {#if running}
    <div class="progress" transition:slide={{ duration: reduceMotion ? 0 : 220, easing: cubicInOut }}>
      <div class="thinking-heading">{t('thinking')}</div>
      <div class="thinking-feed" role="log" aria-label={t('thinking')} aria-live="off" bind:this={feed}
        onscroll={event => {
          const node = event.currentTarget
          followThinking = node.scrollHeight - node.scrollTop - node.clientHeight < 8
        }}>
        {#if thoughts.length}
          {#each thoughts as thought}<p dir="auto">{thought.text}</p>{/each}
        {:else}<p class="waiting" role="status">{t(run?.text ? 'writing' : 'waitingProvider')}</p>{/if}
      </div>
      {#if calls.length}
        <ul class="calls" aria-label={t('mcpActivity')}>
          {#each calls as call (call.callId)}
            <li title={formatArguments(call.arguments)}><code>{call.toolName}</code> <span>{call.status}</span></li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>

<style>
  .inline-pill {
    position: sticky;
    inset-block-end: 16px;
    z-index: 2;
    align-self: center;
    display: grid;
    gap: 6px;
    inline-size: fit-content;
    max-inline-size: 100%;
    margin-block-start: 12px;
    padding: 4px 4px 4px 12px;
    border-radius: 999px;
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    font-family: var(--ui-font);
    font-size: var(--fs-12);
    line-height: 1.4;
    transition: border-radius 180ms ease;
  }
  .inline-pill:is(.running, .review, :has(.progress)) { inline-size: min(34rem, 100%); border-radius: var(--r-card); }
  .inline-pill.review { padding: 8px; }
  .controls { display: flex; align-items: center; gap: 6px; min-inline-size: 0; white-space: nowrap; }
  .review .controls { padding-inline-start: 4px; }
  .controls button { flex: none; min-block-size: 28px; padding-inline: 10px; border-radius: 7px; font-size: var(--fs-13); }
  .controls > :global(svg) { flex: none; color: var(--accent); }
  .actions { display: flex; align-items: center; gap: 6px; margin-inline-start: auto; }
  .provider, .notice { overflow: hidden; text-overflow: ellipsis; color: var(--quiet); }
  .provider { flex: 1; font-weight: 600; color: var(--ink); }
  .provider.quiet { flex: 0 1 auto; font-weight: 500; color: var(--quiet); }
  .notice { max-inline-size: 18rem; }

  /* Diff: removed and added text, each on a tinted row with a 2px start bar. */
  .diff {
    display: grid;
    gap: 2px;
    max-block-size: 9lh;
    overflow: auto;
    overscroll-behavior: contain;
    font-family: var(--writing-font);
    font-size: var(--fs-13);
    line-height: 1.55;
  }
  .diff p {
    margin: 0;
    padding: 5px 10px;
    border-inline-start: 2px solid;
    border-radius: 2px 6px 6px 2px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    text-align: start;
  }
  .diff p:dir(rtl) { border-radius: 6px 2px 2px 6px; }
  .del {
    border-color: var(--danger);
    background: light-dark(rgb(217 48 37 / 12%), rgb(242 139 130 / 12%));
    color: var(--muted);
    text-decoration: line-through;
    text-decoration-color: color-mix(in srgb, var(--danger) 55%, transparent);
  }
  .ins { border-color: var(--success); background: light-dark(rgb(24 128 56 / 12%), rgb(91 185 116 / 12%)); color: var(--ink); }

  .pulse {
    flex: none;
    inline-size: 7px;
    block-size: 7px;
    margin-inline: 2px 3px;
    border-radius: 50%;
    background: var(--accent-solid);
    animation: pulse 1.7s ease-in-out infinite;
  }
  @keyframes pulse { 50% { opacity: .35; transform: scale(.8); } }
  .progress { min-inline-size: 0; padding: 6px 4px 6px; border-block-start: 1px solid var(--line); }
  .thinking-heading { font-weight: 600; color: var(--quiet); margin-block-end: 3px; }
  .thinking-feed {
    min-block-size: 3lh;
    max-block-size: 4lh;
    overflow: auto;
    overscroll-behavior: contain;
    scrollbar-width: thin;
    color: var(--muted);
  }
  .thinking-feed p { white-space: pre-wrap; overflow-wrap: anywhere; margin: 0; }
  .waiting { color: var(--quiet); }
  .calls { display: flex; flex-wrap: wrap; gap: 4px; max-block-size: 4lh; overflow: auto; list-style: none; margin: 6px 0 0; padding: 0; }
  .calls li { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; border-radius: var(--r-chip); background: var(--surface); padding: 2px 7px; }
  .calls code { overflow-wrap: anywhere; font-size: var(--fs-11); }
  .calls span { color: var(--quiet); }
  @media (prefers-reduced-motion: reduce) { .pulse { animation: none; } .inline-pill { transition: none; } }
</style>

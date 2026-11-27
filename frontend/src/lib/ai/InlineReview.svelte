<script module lang="ts">
  import type { AIChoice } from './providers'

  export type SelectionAction = { action: 'rewrite'; instruction: string } |
    { action: 'translate'; language: 'Dhivehi' | 'English'; instruction: string }
  export type InlineCommand = AIChoice & (SelectionAction | { action: 'insert'; instruction: string })
</script>

<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { Sparkles } from '@lucide/svelte'
  import { ai, type InlineRequest, type InlineSelection } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import { t } from '../i18n.svelte'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { providers } from './providers'

  let { documentId, selection, command, source, preview, editable = $bindable(),
    onstream, onclose }: {
    documentId: string
    selection: InlineSelection
    command: InlineCommand
    source: string
    preview: string | null
    editable: boolean
    onstream: (body: string, caret?: number) => void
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
  let running = $derived(starting || !!run && !run.settled)
  let reviewable = $derived(!!run?.settled && !!run.text.trim() &&
    (run.status === 'done' || run.status === 'cancelled'))
  let provider = $derived(providers.find(item => item.id === command.harness))
  let choiceLabel = $derived([provider?.label, command.model || t('defaultModel', 'en')].join(' · '))
  let calls = $derived(run?.activity.filter(item => item.kind === 'mcp') ?? [])
  let badge = $derived(calls.filter(item => item.status === 'Running').at(-1) ?? calls.at(-1))
  let notice = $derived(error || run?.error || run?.connectionError || (!running && !reviewable
    ? (run?.status === 'cancelled' ? t('stopped', 'en') : 'No text was generated.') : ''))

  $effect(() => { editable = reviewable && !applying })

  $effect(() => {
    const text = run?.text
    if (!prepared || !text) return
    const replacement = text.replace(/\r\n?/g, '\n')
    const { prefix, suffix } = prepared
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
        if (!paused) throw new Error(editor.error || t('resolveFirst', 'en'))
      }
      const document = editor.draft?.document
      if (!document || document.id !== documentId || document.body.replace(/\r\n?/g, '\n') !== source) {
        throw new Error(t('inlineSelectionChanged', 'en'))
      }
      if (!prepared) {
        const { start, end, text } = selection
        const request = {
          target: { documentId, sectionId: '', version: document.version, selection: { start, end, text } },
          scope: { projectId: document.projectId, documentId },
          action: command.action,
          language: command.action === 'translate' ? command.language : '',
          instruction: command.instruction,
          harness: command.harness,
          model: command.model,
        }
        prepared = { request, prefix: source.slice(0, start), suffix: source.slice(end) }
      }
      if (editor.conflict || document.version !== prepared.request.target.version) {
        throw new Error(t('inlinePreviewChanged', 'en'))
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
          throw new Error(t('inlinePreviewChanged', 'en'))
        }
        return ai.ApplyInlineAction({ runId, text, replaceBody: !onlyRange })
      })
      if (disposed) return
      if (applied) onclose(true)
      else error = editor.error || t('inlinePreviewChanged', 'en')
    } finally {
      applying = false
    }
  }

  function retry() {
    if (runId) assistant.discardInline(runId)
    runId = ''
    onstream(source)
    void start()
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

<div class="inline-pill" dir="ltr" lang="en" role="group" aria-label="Inline AI">
  <Sparkles size={14} strokeWidth={1.75} />
  {#if running}
    <span class="phase" role="status">{run?.text ? 'Writing…' : 'Thinking…'}</span>
    <span class="provider" title={choiceLabel}>{choiceLabel}</span>
    {#if badge?.kind === 'mcp'}
      <span class="badge" title={badge.arguments}>{badge.toolName} · {badge.status}</span>
    {/if}
    <button type="button" class="ghost" disabled={run?.stopRequested || (!!run && !activeRun(run.status))}
      onclick={() => runId ? void assistant.stop(runId) : onclose(false)}>Stop</button>
  {:else}
    {#if reviewable}
      <button type="button" class="primary" disabled={applying} aria-keyshortcuts="Meta+Enter Control+Enter" onclick={() => void keep()}>
        {applying ? 'Keeping…' : 'Keep'}
      </button>
    {/if}
    <button type="button" class="ghost" disabled={applying} onclick={retry}>Retry</button>
    <button type="button" class="ghost" disabled={applying} aria-keyshortcuts="Escape" onclick={() => onclose(false)}>Discard</button>
  {/if}
  {#if notice}<span class="notice" role="status" title={notice}>{notice}</span>{/if}
</div>

<style>
  .inline-pill {
    position: sticky;
    inset-block-start: 6px;
    z-index: 2;
    align-self: center;
    display: flex;
    align-items: center;
    gap: 6px;
    max-inline-size: 100%;
    padding: 3px 6px 3px 9px;
    border: 1px solid var(--bezel);
    border-radius: 999px;
    background: var(--glass);
    backdrop-filter: blur(20px) saturate(160%);
    box-shadow: var(--glass-shadow);
    font-size: 12px;
    white-space: nowrap;
  }
  .inline-pill :is(button, .phase) { flex: none; }
  .inline-pill button { min-block-size: 24px; padding-inline: 8px; border-radius: 999px; }
  .inline-pill :global(svg) { flex: none; color: var(--accent); }
  .provider, .badge, .notice { overflow: hidden; text-overflow: ellipsis; color: var(--quiet); }
  .badge { padding: 2px 6px; border-radius: 999px; background: var(--pill); }
  .notice { max-inline-size: 18rem; }
</style>

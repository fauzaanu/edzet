<script module lang="ts">
  export const inlineActions = [
    { id: 'draft', label: 'draftAction', title: 'draftActionTitle' },
    { id: 'rewrite', label: 'rewriteAction', title: 'rewriteActionTitle' },
    { id: 'translate', label: 'translateAction', title: 'translateActionTitle' },
    { id: 'grammar', label: 'grammarAction', title: 'grammarActionTitle' },
    { id: 'continue', label: 'continueAction', title: 'continueActionTitle' },
  ] as const
  export type InlineAction = typeof inlineActions[number]['id']
</script>

<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { Sparkles } from '@lucide/svelte'
  import { ai, type InlineRequest, type InlineSelection } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import Modal from '../components/Modal.svelte'
  import type { SlashRequest } from '../editor/slash'
  import { t } from '../i18n.svelte'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { providers } from './providers'

  let { documentId, selection, initialAction, source, slashRequest, preview, editable = $bindable(),
    onstream, onclose }: {
    documentId: string
    selection: InlineSelection | null
    initialAction: InlineAction
    source: string
    slashRequest?: SlashRequest
    preview: string | null
    editable: boolean
    onstream: (body: string, caret?: number) => void
    onclose: (kept: boolean) => void
  } = $props()

  let action = $state(untrack(() => initialAction))
  let configuring = $state(untrack(() => !slashRequest))
  let language = $state('Dhivehi')
  let instruction = $state('')
  let whole = $state(false)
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
  let harness = $derived(prepared?.request.harness ?? slashRequest?.harness ?? assistant.defaultProvider)
  let provider = $derived(providers.find(item => item.id === harness))
  let ready = $derived(!!provider && assistant.available(provider.id))
  let choiceLabel = $derived([provider?.label, prepared?.request.model ||
    (slashRequest ? slashRequest.model : provider && assistant.selectedModel(provider.id)) ||
    t('defaultModel', 'en')].filter(Boolean).join(' · '))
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
    if (slashRequest) void start()
    else if (provider) void assistant.discover(provider.id)
    return () => {
      disposed = true
      if (runId) assistant.discardInline(runId)
      if (paused) editor.resumeAfterInline()
    }
  })

  async function start(event?: SubmitEvent) {
    event?.preventDefault()
    const selectedProvider = provider
    if (!selectedProvider || !ready || starting || applying) return
    configuring = false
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
        if (!slashRequest && assistant.preference.models[selectedProvider.id]) {
          await assistant.discover(selectedProvider.id)
          if (disposed) return
        }
        const selected = !whole && selection
          ? { start: selection.start, end: selection.end, text: selection.text } : null
        const request = {
          target: { documentId, sectionId: '', version: document.version, selection: selected },
          scope: { projectId: document.projectId, documentId },
          action: slashRequest ? 'insert' : action,
          language: action === 'translate' ? language : '',
          instruction: slashRequest?.prompt ?? instruction,
          harness: selectedProvider.id,
          model: slashRequest?.model ?? assistant.selectedModel(selectedProvider.id),
        }
        prepared = { request, prefix: source.slice(0, selected?.start ?? 0),
          suffix: source.slice(selected?.end ?? source.length) }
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
    if (configuring || applying || event.defaultPrevented || event.isComposing || event.repeat ||
        (event.target instanceof Element && event.target.closest('dialog'))) return
    if (event.key === 'Escape') {
      event.preventDefault()
      onclose(false)
    } else if (event.key === 'Enter' && event.metaKey && reviewable) {
      event.preventDefault()
      void keep()
    }
  }
</script>

<svelte:window onkeydown={shortcuts} />

{#if configuring}
  <Modal title={t('inlineAI')} onclose={() => onclose(false)}>
    <form class="form" onsubmit={start}>
      <label>{t('action')}
        <select bind:value={action}>
          {#each inlineActions as item}
            <option value={item.id} title={t(item.title)}>{t(item.label)}</option>
          {/each}
        </select>
      </label>
      {#if action === 'translate'}
        <label>{t('translateTo')}
          <select bind:value={language}>
            <option value="Dhivehi">{t('dhivehi')}</option>
            <option value="English">{t('english')}</option>
          </select>
        </label>
      {/if}
      {#if selection}
        <label>{t('scope')}
          <select bind:value={whole}>
            <option value={false}>{t('selectedText')}</option>
            <option value={true}>{t('entireDocument')}</option>
          </select>
        </label>
      {:else}
        <p>{t('entireDocument')}</p>
      {/if}
      <label>{t('instructions')}
        <textarea dir="auto" rows="3" bind:value={instruction} placeholder={t('optional')}></textarea>
      </label>
      <div class="toolbar">
        <button class="primary" disabled={!ready}>{t('generate')}</button>
        <button type="button" class="ghost" onclick={() => onclose(false)}>{t('cancel')}</button>
      </div>
    </form>
  </Modal>
{:else}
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
        <button type="button" class="primary" disabled={applying} onclick={() => void keep()}>
          {applying ? 'Keeping…' : 'Keep'}
        </button>
      {/if}
      <button type="button" class="ghost" disabled={applying} onclick={retry}>Retry</button>
      <button type="button" class="ghost" disabled={applying} onclick={() => onclose(false)}>Discard</button>
    {/if}
    {#if notice}<span class="notice" role="status" title={notice}>{notice}</span>{/if}
  </div>
{/if}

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

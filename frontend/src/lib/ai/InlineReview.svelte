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
  import { t as translate } from '../i18n.svelte'
  import { onMount, tick, untrack } from 'svelte'
  import { ai, type InlineSelection, type InlineTarget } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import Modal from '../components/Modal.svelte'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { reviewDiff } from './diff'
  import { providers } from './providers'
  import type { SlashRequest } from '../editor/slash'
  import { Sparkles } from '@lucide/svelte'
  import RunActivity from './RunActivity.svelte'

  let { documentId, sectionId, selection, initialAction, slashRequest, slashSource, onclose }: {
    documentId: string
    sectionId: string
    selection: InlineSelection | null
    initialAction: InlineAction
    slashRequest?: SlashRequest
    slashSource?: string
    onclose: (inserted?: number) => void
  } = $props()

  let action = $state(untrack(() => initialAction))
  let language = $state('Dhivehi')
  let instruction = $state('')
  let whole = $state(false)
  let runId = $state('')
  let starting = $state(false)
  let applying = $state(false)
  let target = $state<InlineTarget | null>(null)
  let original = $state('')
  let edited = $state<string | null>(null)
  let showingDiff = $state(false)
  let error = $state('')
  let disposed = false
  let run = $derived(assistant.runs[runId])
  let replacement = $derived(edited ?? run?.text ?? '')
  let diff = $derived(showingDiff ? reviewDiff(original, replacement) : [])
  let harness = $derived(slashRequest?.harness ?? assistant.defaultProvider)
  let provider = $derived(providers.find(item => item.id === harness))
  let ready = $derived(!!harness && assistant.available(harness))
  let choiceLabel = $derived([provider?.label,
    slashRequest?.model || (harness && !slashRequest ? assistant.selectedModel(harness) : '') || t('defaultModel')].join(' · '))
  let reviewHeading = $state<HTMLElement>()
  const heading = $props.id()
  let reviewable = $derived(run?.settled && run.status === 'done')

  function t(key: Parameters<typeof translate>[0]) {
    return translate(key, slashRequest ? 'en' : undefined)
  }

  function focusHeading() {
    void tick().then(() => reviewHeading?.focus({ preventScroll: true }))
  }

  onMount(() => {
    if (slashRequest) {
      focusHeading()
      void start()
    } else if (harness) void assistant.discover(harness)
    return () => {
      disposed = true
      if (runId) assistant.discardInline(runId)
    }
  })

  async function start(event?: SubmitEvent) {
    event?.preventDefault()
    const selectedHarness = harness
    if (!selectedHarness || !ready || starting || runId) return
    error = ''
    starting = true
    try {
      if (!await editor.flush()) throw new Error(editor.error || t('resolveFirst'))
      if (disposed) return
      const document = editor.draft?.document
      const section = editor.draft?.sections.find(item => item.id === sectionId)
      if (!document || document.id !== documentId || (sectionId && !section)) {
        throw new Error(t('inlineChanged'))
      }
      const selected = whole && !slashRequest ? null : selection
      const source = section?.body ?? document.body
      const normalized = source.replace(/\r\n?/g, '\n')
      if ((slashRequest && normalized !== slashSource) ||
          (selected && normalized.slice(selected.start, selected.end) !== selected.text)) {
        throw new Error(t('inlineSelectionChanged'))
      }
      const captured = { documentId, sectionId, version: document.version, selection: selected }
      if (!slashRequest && assistant.preference.models[selectedHarness]) {
        await assistant.discover(selectedHarness)
        if (disposed) return
      }
      const id = await assistant.startInline({
        target: captured, scope: { projectId: document.projectId, documentId },
        action: slashRequest ? 'insert' : action, language: action === 'translate' ? language : '',
        instruction: slashRequest?.prompt ?? instruction, harness: selectedHarness,
        model: slashRequest?.model ?? assistant.selectedModel(selectedHarness),
      })
      if (disposed) { assistant.discardInline(id); return }
      target = captured
      original = selected?.text ?? source
      runId = id
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      starting = false
    }
  }

  async function apply() {
    if (!target || !reviewable || applying) return
    const captured = target
    const text = replacement
    applying = true
    error = ''
    try {
      const applied = await editor.mutate(document => {
        if (document.id !== captured.documentId || document.version !== captured.version) {
          throw new Error(t('inlinePreviewChanged'))
        }
        return ai.ApplyInlineAction({ runId, text })
      }, true)
      if (applied) onclose(slashRequest ? text.length : undefined)
      else error = editor.error || t('resolveFirst')
    } finally {
      applying = false
    }
  }

  function retry() {
    assistant.discardInline(runId)
    runId = ''
    edited = null
    showingDiff = false
    error = ''
    if (slashRequest) {
      focusHeading()
      void start()
    }
  }

  async function focusPreview() {
    await tick()
    reviewHeading?.parentElement?.querySelector('textarea')?.focus({ preventScroll: true })
  }
</script>

{#snippet review()}
  {#if !runId && slashRequest}
    {#if starting}<RunActivity items={[]} live />{/if}
    <div class="toolbar">
      {#if !starting}<button onclick={retry}>{t('retry')}</button>{/if}
      <button class="ghost" onclick={() => onclose()}>{t('cancel')}</button>
    </div>
  {:else if !runId}
    <form class="form" onsubmit={start}>
      {#if provider}<p class="choice" dir="auto">{choiceLabel}</p>{/if}
      <label>{t('action')}
        <select bind:value={action} disabled={starting}>
          {#each inlineActions as item}
            <option value={item.id} title={t(item.title)}>{t(item.label)}</option>
          {/each}
        </select>
      </label>
      {#if action === 'translate'}
        <label>{t('translateTo')}
          <select bind:value={language} disabled={starting}>
            <option value="Dhivehi">{t('dhivehi')}</option>
            <option value="English">{t('english')}</option>
          </select>
        </label>
      {/if}
      {#if selection}
        <label>{t('scope')}
          <select bind:value={whole} disabled={starting}>
            <option value={false}>{t('selectedText')}</option>
            <option value={true}>{sectionId ? t('entireSection') : t('entireDocument')}</option>
          </select>
        </label>
      {:else}
        <p>{sectionId ? t('entireSection') : t('entireDocument')}</p>
      {/if}
      <label>{t('instructions')}
        <textarea dir="auto" rows="3" bind:value={instruction} placeholder={t('optional')} disabled={starting}></textarea>
      </label>
      {#if !ready}<p>{t('chooseInstalledCLI')}</p>{/if}
      {#if editor.dirty}<p>{t('saveBeforeGeneration')}</p>{/if}
      <div class="toolbar">
        <button class="primary" disabled={starting || !ready}>{starting ? t('starting') : t('generate')}</button>
        <button type="button" class="ghost" onclick={() => onclose()}>{t('cancel')}</button>
      </div>
    </form>
  {:else if run}
    <div class="review">
      <RunActivity localized={!slashRequest} items={run.activity} live={activeRun(run.status) && !run.text} />
      {#if run.status === 'cancelled'}<p role="status">{t('stopped')}</p>{/if}
      {#if run.error || run.connectionError}<p role="alert">{run.error || run.connectionError}</p>{/if}
      {#if slashRequest || reviewable || run.text || edited !== null}
        <div class="toolbar">
          <button aria-pressed={showingDiff} title={t('compareText')} disabled={applying}
            onclick={() => { showingDiff = !showingDiff }}>{t('changes')}</button>
          {#if edited !== null}
            <button title={t('resetText')} disabled={applying} onclick={() => { edited = null }}>{t('reset')}</button>
          {/if}
        </div>
        {#if showingDiff}
          <div class="diff" aria-label={t('changes')}>
            {#each diff as part}
              {#if part.added}<ins dir="auto" aria-label={t('added')}>{part.value}</ins>
              {:else if part.removed}<del dir="auto" aria-label={t('removed')}>{part.value}</del>
              {:else}<div dir="auto">{part.value}</div>{/if}
            {/each}
          </div>
        {:else}
          <label>{t('proposedText')}
            <textarea lang="dv" dir="auto" rows={slashRequest ? 5 : 9} value={replacement} disabled={applying}
              oninput={event => { edited = event.currentTarget.value }}></textarea>
          </label>
        {/if}
        {#if reviewable && !run.text && edited === null}<p role="status">{t('noGeneratedText')}</p>{/if}
      {/if}
      <div class="toolbar">
        {#if activeRun(run.status)}
          <button disabled={run.stopRequested} onclick={() => void assistant.stop(runId)}>{t('stop')}</button>
        {:else if run.settled}
          <button disabled={applying} onclick={retry}>{t('retry')}</button>
          {#if reviewable}
            <button class="primary" disabled={applying || (slashRequest ? !replacement.trim() : !run.text && edited === null)} onclick={() => void apply()}>
              {applying ? t('applying') : t(slashRequest ? 'insert' : 'apply')}
            </button>
          {/if}
        {/if}
        <button class="ghost" disabled={applying} onclick={() => onclose()}>{t(slashRequest && run.settled ? 'discard' : 'cancel')}</button>
      </div>
    </div>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
{/snippet}

{#if slashRequest}
  <div role="dialog" tabindex="-1" aria-labelledby={heading} onkeydown={event => {
    if (event.key === 'Escape' && !event.isComposing && !applying) {
      event.preventDefault()
      onclose()
    } else if (event.key === 'Enter' && event.target === reviewHeading) {
      event.preventDefault()
      void focusPreview()
    }
  }}>
    <h2 id={heading} tabindex="-1" bind:this={reviewHeading}>
      <Sparkles size={16} strokeWidth={1.75} /> {t('inlineAI')} <small dir="auto">{choiceLabel}</small>
    </h2>
    {@render review()}
  </div>
{:else}
  <Modal title={t('inlineAI')} onclose={() => { if (!applying) onclose() }}>
    {@render review()}
  </Modal>
{/if}

<style>
  h2 { display: flex; align-items: center; gap: 7px; font-size: 1rem; margin: 0 0 10px; }
  small, .choice { color: var(--quiet); font-size: .8rem; font-weight: normal; overflow-wrap: anywhere; }
  small { margin-inline-start: auto; }
  textarea { inline-size: 100%; }
  .review { display: grid; gap: 14px; }
  textarea[lang="dv"], .diff { font-family: var(--writing-font); font-size: var(--writing-size); line-height: var(--writing-leading); }
  .diff { border: 1px solid var(--line); border-radius: 8px; padding: 12px; max-block-size: 36vh; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
  ins, del { display: block; padding-inline-start: 8px; border-inline-start: 3px solid; }
  ins { background: var(--selection); color: var(--ink); border-color: var(--accent); }
  del { background: var(--chrome); border-color: var(--danger); }
</style>

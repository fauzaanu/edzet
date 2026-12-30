<script lang="ts">
  import { Button, IconButton, Input, Textarea } from '../ui'
  import { CodeXml, RotateCcw, Sparkles } from '@lucide/svelte'
  import { onDestroy } from 'svelte'
  import { ai, type InlineRequest } from '../api/ai'
  import { errorCode, errorMessage } from '../api/errors'
  import { previewHTML } from '../api/exports'
  import { writing } from '../api/writing'
  import Thinking from '../ai/Thinking.svelte'
  import { t } from '../i18n.svelte'
  import { assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { modelPicker } from '../stores/modelPicker.svelte'
  import { filterPublicationCSS, hookState, hooks } from '../plugins/core.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { renderMarkdownWithPlugins } from '../markdown'
  import { canCorrect, correctionInstruction, designFeedback } from './repair'

  let { documentId, visible, onsetup }: { documentId: string; visible: boolean; onsetup: () => void } = $props()
  let prompt = $state('')
  let runId = $state('')
  let generating = $state(false)
  let saving = $state(false)
  let drawer = $state(false)
  let draftCss = $state<string | null>(null)
  let editVersion = $state<number>()
  let operationError = $state('')
  let previewError = $state('')
  let preview = $state<{ html: string; version: number; css: string | null }>()
  let promptInput = $state<HTMLInputElement>()
  let destroyed = false
  let generated: { request: InlineRequest; corrected: boolean } | undefined
  let feedback = ''

  const document = $derived(editor.draft?.document)
  const savedCss = $derived(document?.htmlCss ?? '')
  const version = $derived(document?.version)
  const run = $derived(assistant.runs[runId])
  const thinking = $derived(generating || !!run && !run.settled)
  const stale = $derived(draftCss !== null && editVersion !== version)
  const panelOpen = $derived(thinking || drawer || !!operationError || !!previewError || stale)
  const canKeep = $derived(draftCss !== null && !stale && !previewError &&
    preview?.css === draftCss && preview?.version === version)

  /** Whether plugins change how Markdown renders: block renderers or markdown:* filters. */
  function pluginRendering() {
    return plugins.blockRenderers.length > 0 || hooks.hasFilter('markdown:beforeRender') || hooks.hasFilter('markdown:afterRender')
  }

  /**
   * Puts the body rendered like the canvas (plugin blocks and markdown:*
   * filters, sanitized) into the publication page, keeping its header and CSS.
   */
  function withPluginRendering(html: string) {
    const current = editor.draft?.document
    if (!current || current.id !== documentId || !pluginRendering()) return html
    const start = html.indexOf('</header>')
    const end = html.lastIndexOf('</main>')
    if (start < 0 || end < start) return html
    const direction = current.direction === 'rtl' || current.direction === 'ltr' ? current.direction : 'auto'
    const body = renderMarkdownWithPlugins(current.body, direction, true)
    return html.slice(0, start + '</header>'.length) + '\n' + body + '\n' + html.slice(end)
  }

  $effect(() => {
    if (!visible || version === undefined) return
    const css = draftCss
    const currentVersion = version
    let active = true
    previewError = ''
    // Rerun when plugins add or remove an html:css, html:head or markdown:* filter.
    void hookState.htmlRevision
    const base = css ?? savedCss
    const timer = setTimeout(async () => {
      try {
        // Validate the original generated draft before plugins can change it.
        // Reuse the resulting preview unless a plugin supplies different CSS.
        let html: string | undefined
        if (generated && css !== null) {
          try {
            html = await previewHTML(documentId, css)
          } catch (cause) {
            if (!active) return
            feedback = designFeedback(errorCode(cause), errorMessage(cause))
            if (feedback && canCorrectDraft()) {
              await generate('repair')
              return
            }
            throw cause
          }
          if (!active) return
          feedback = ''
        }
        const filtered = await filterPublicationCSS(base, { documentId, purpose: 'preview' })
        if (!active) return
        if (html === undefined || filtered !== null) html = await previewHTML(documentId, filtered ?? css)
        if (active) preview = { html: withPluginRendering(html), version: currentVersion, css }
      } catch (cause) {
        if (active) previewError = errorMessage(cause)
      }
    }, css === null ? 0 : 180)
    return () => { active = false; clearTimeout(timer) }
  })

  $effect(() => {
    if (!run?.settled) return
    if (run.status === 'done') {
      const css = run.text.trim().replace(/^```(?:css)?[ \t]*\r?\n([\s\S]*?)\r?\n```$/i, '$1').trim()
      if (css) draftCss = css
      else {
        operationError = t('noGeneratedText')
        if (runId) assistant.discardInline(runId)
        runId = ''
        generated = undefined
      }
    } else {
      operationError = run.error || (run.status === 'cancelled' ? t('stopped') : t('noGeneratedText'))
      if (runId) assistant.discardInline(runId)
      runId = ''
      generated = undefined
    }
  })

  onDestroy(() => {
    destroyed = true
    if (runId) assistant.discardInline(runId)
  })

  function discard() {
    if (runId) assistant.discardInline(runId)
    runId = ''
    generated = undefined
    feedback = ''
    draftCss = null
    editVersion = undefined
    operationError = ''
  }

  function canCorrectDraft() {
    const harness = assistant.defaultProvider
    return !!generated && !!harness && visible && document?.id === documentId && canCorrect(generated.request, generated.corrected, {
      documentId, version: document.version, prompt: prompt.trim(), harness, model: assistant.selectedModel(harness),
      completed: run?.status === 'done' && !run.stopRequested,
    })
  }

  async function generate(mode: 'new' | 'repair' | 'retry' = 'new') {
    const harness = assistant.defaultProvider
    const diagnostic = mode === 'new' ? '' : feedback
    const instruction = correctionInstruction(prompt.trim(), diagnostic)
    if (!harness || !instruction || thinking || saving) return
    generating = true
    try {
      if (!await editor.flush()) {
        operationError = editor.error || t('resolveFirst')
        return
      }
      const current = editor.draft?.document
      if (destroyed || current?.id !== documentId) return
      if (mode === 'repair' && !canCorrectDraft()) {
        previewError = feedback
        return
      }
      discard()
      feedback = diagnostic
      editVersion = current.version
      const request: InlineRequest = {
        scope: { projectId: current.projectId, documentId }, harness, model: assistant.selectedModel(harness),
        effort: modelPicker.effortFor(harness, assistant.selectedModel(harness)),
        action: 'design_html', language: '', instruction,
        target: { documentId, version: current.version, selection: null },
      }
      const id = await assistant.startInline(request)
      if (destroyed) assistant.discardInline(id)
      else {
        generated = { request, corrected: !!diagnostic }
        runId = id
      }
    } catch (cause) {
      operationError = errorMessage(cause)
    } finally {
      generating = false
    }
  }

  /** With no prompt yet, the button invites the user to write one. */
  function designWithAI() {
    if (prompt.trim()) void generate()
    else promptInput?.focus()
  }

  function editCSS(value: string) {
    if (runId && run?.status !== 'done') {
      assistant.discardInline(runId)
      runId = ''
    }
    generated = undefined
    feedback = ''
    operationError = ''
    if (draftCss === null) editVersion = version
    draftCss = value
  }

  async function save(reset = false) {
    const css = reset ? '' : draftCss
    const reviewedVersion = reset ? version : editVersion
    const reviewedRun = reset || run?.status !== 'done' ? '' : runId
    if (saving || thinking || css === null || (!reset && !canKeep)) return
    saving = true
    operationError = ''
    try {
      let updated = false
      const ok = await editor.mutate(async current => {
        if (current.id !== documentId || current.version !== reviewedVersion) return
        const result = reviewedRun
          ? await ai.ApplyInlineAction({ runId: reviewedRun, text: css, replaceBody: false })
          : await writing.UpdateDocument({ ...current, htmlCss: css }, current.version)
        updated = true
        return result
      })
      if (ok && updated) discard()
      else operationError = editor.error || t('designChanged')
    } finally {
      saving = false
    }
  }
</script>

<section class="designer" hidden={!visible} aria-label={t('htmlDesignPreview')}>
  <div class="command-bar" role="group" aria-label={t('designWithAI')}>
    {#if assistant.defaultProvider}
      <form onsubmit={event => { event.preventDefault(); designWithAI() }}>
        <Sparkles size={16} strokeWidth={1.75} aria-hidden="true" />
        <Input bind:ref={promptInput} bind:value={prompt} dir="auto" maxlength={4000} aria-label={t('describeDesign')}
          placeholder={t('describeDesign')} disabled={thinking || saving} />
        {#if runId && thinking}
          <Button variant="ghost" size="sm" onclick={() => void assistant.stop(runId)} disabled={run?.stopRequested}>{t('cancel')}</Button>
        {/if}
        <Button variant={prompt.trim() ? 'primary' : 'secondary'} size="sm" type="submit" disabled={thinking || saving}
          title={prompt.trim() ? t('designWithAI') : t('describeDesign')}>{t('designWithAI')}</Button>
      </form>
    {:else}
      <Button variant="ghost" size="sm" class="setup" onclick={onsetup}><Sparkles size={15} strokeWidth={1.75} />{t('aiSetup')}</Button>
    {/if}
    {#if draftCss !== null || runId}
      <div class="review-actions">
        {#if draftCss !== null}
          <Button variant="primary" size="sm" disabled={!canKeep || saving || thinking} onclick={() => void save()}>{t('keep')}</Button>
        {/if}
        {#if runId && assistant.defaultProvider}
          <Button variant="ghost" size="sm" disabled={!prompt.trim() || thinking || saving} onclick={() => void generate('retry')}>{t('retry')}</Button>
        {/if}
        <Button variant="ghost" size="sm" disabled={saving || thinking} onclick={discard}>{t('discard')}</Button>
      </div>
    {/if}
    <span class="bar-divider" aria-hidden="true"></span>
    <IconButton size="sm" label={t('resetDesign')} disabled={!savedCss || thinking || saving}
      onclick={() => void save(true)}><RotateCcw size={15} strokeWidth={1.75} /></IconButton>
    <IconButton size="sm" aria-pressed={drawer} aria-expanded={drawer}
      aria-controls={panelOpen ? 'design-css' : undefined}
      label={t('editDesignCSS')}
      onclick={() => { drawer = !drawer }}><CodeXml size={15} strokeWidth={1.75} /></IconButton>
  </div>

  {#if panelOpen}
    <div class="design-panel">
      {#if thinking}
        <div class="design-progress" role="status">
          <Thinking text={run?.thinking ?? ''} live />
        </div>
      {/if}
      <Textarea id="design-css" dir="ltr" hidden={!drawer} spellcheck={false} disabled={saving || thinking}
        aria-label={t('editDesignCSS')} value={draftCss ?? savedCss}
        oninput={event => editCSS(event.currentTarget.value)}></Textarea>
      {#if operationError || previewError || stale}
        <p class="error" role="alert" dir="auto">{operationError || previewError || t('designChanged')}</p>
      {/if}
    </div>
  {/if}
  {#if preview}
    <iframe title={t('htmlDesignPreview')} sandbox="" srcdoc={preview.html}></iframe>
  {/if}
</section>

<style>
  .designer {
    flex: 1 1 auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    min-block-size: 0;
    padding: 16px 0 0;
  }
  .designer[hidden] { display: none; }

  /* One floating 40px command bar above the sheet. */
  .command-bar {
    position: sticky;
    inset-block-start: 0;
    z-index: var(--z-sticky);
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
    inline-size: min(816px, calc(100% - 48px));
    min-block-size: 40px;
    padding-block: 4px;
    padding-inline: 12px 4px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
  }
  form { flex: 1 1 19rem; display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  form > :global(svg) { flex: none; color: var(--accent); }
  form :global(input) {
    flex: 1;
    min-inline-size: 0;
    min-block-size: 30px;
    padding-inline: 0;
    border: 0;
    background: transparent;
    font-size: var(--fs-control);
  }
  form :global(input:focus-visible) { box-shadow: none; border-color: transparent; }
  .command-bar :global(.setup) { margin-inline-start: -8px; color: var(--accent); }
  .review-actions { display: flex; align-items: center; gap: 4px; }
  .bar-divider { inline-size: 1px; block-size: 18px; margin-inline: 4px; background: var(--line); }
  .command-bar :global(.icon) { color: var(--muted); }
  .command-bar :global(.icon:hover:not(:disabled)) { color: var(--ink); }
  .command-bar :global(.icon[aria-pressed="true"]) { color: var(--accent); }

  .design-panel {
    display: grid;
    gap: 8px;
    inline-size: min(816px, calc(100% - 48px));
    margin-block-start: 8px;
    padding: 8px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
  }
  .design-panel :global(textarea) {
    inline-size: 100%;
    min-block-size: 9rem;
    font: var(--fs-12-5)/1.55 var(--mono-font);
  }
  .error { padding-inline: 4px; font-size: var(--fs-13); }

  /* The preview is the paper: same sheet, same shadow as the editor. */
  iframe {
    flex: 1 1 240px;
    min-block-size: 240px;
    inline-size: min(816px, calc(100% - 48px));
    margin: 24px auto 48px;
    border: 0;
    border-radius: var(--r-paper);
    background: var(--control-white);
    box-shadow: var(--paper-shadow);
  }
  @container desk (max-width: 640px) {
    .command-bar, .design-panel, iframe { inline-size: min(816px, calc(100% - 24px)); }
    iframe { margin-block: 12px 24px; }
  }
</style>

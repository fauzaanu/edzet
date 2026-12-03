<script lang="ts">
  import { CodeXml, RotateCcw, Sparkles } from '@lucide/svelte'
  import { onDestroy } from 'svelte'
  import { ai } from '../api/ai'
  import { errorMessage } from '../api/errors'
  import { previewHTML } from '../api/exports'
  import { writing } from '../api/writing'
  import Thinking from '../ai/Thinking.svelte'
  import { t } from '../i18n.svelte'
  import { activeRun, assistant } from '../stores/assistant.svelte'
  import { editor } from '../stores/editor.svelte'
  import { filterPublicationCSS, hookState } from '../plugins/core.svelte'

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
  let destroyed = false

  const document = $derived(editor.draft?.document)
  const savedCss = $derived(document?.htmlCss ?? '')
  const version = $derived(document?.version)
  const run = $derived(assistant.runs[runId])
  const thinking = $derived(generating || !!run && !run.settled)
  const stale = $derived(draftCss !== null && editVersion !== version)
  const canKeep = $derived(draftCss !== null && !stale && !previewError &&
    preview?.css === draftCss && preview?.version === version)

  $effect(() => {
    if (!visible || version === undefined) return
    const css = draftCss
    const currentVersion = version
    let active = true
    previewError = ''
    // Rerun when plugins add or remove an html:css filter.
    void hookState.revision
    const base = css ?? savedCss
    const timer = setTimeout(() => {
      void filterPublicationCSS(base, { documentId, purpose: 'preview' })
        .then(filtered => previewHTML(documentId, filtered ?? css))
        .then(html => {
          if (active) preview = { html, version: currentVersion, css }
        }, cause => {
          if (active) previewError = errorMessage(cause)
        })
    }, css === null ? 0 : 180)
    return () => { active = false; clearTimeout(timer) }
  })

  $effect(() => {
    if (!run?.settled) return
    if (run.status === 'done') {
      const css = run.text.trim().replace(/^```(?:css)?[ \t]*\r?\n([\s\S]*?)\r?\n```$/i, '$1').trim()
      if (css) draftCss = css
      else operationError = t('noGeneratedText')
    } else {
      operationError = run.error || (run.status === 'cancelled' ? t('stopped') : t('noGeneratedText'))
    }
  })

  onDestroy(() => {
    destroyed = true
    if (runId) assistant.discardInline(runId)
  })

  function discard() {
    if (runId) assistant.discardInline(runId)
    runId = ''
    draftCss = null
    editVersion = undefined
    operationError = ''
  }

  async function generate() {
    const harness = assistant.defaultProvider
    const instruction = prompt.trim()
    if (!harness || !instruction || thinking || saving) return
    discard()
    generating = true
    try {
      if (!await editor.flush()) {
        operationError = editor.error || t('resolveFirst')
        return
      }
      const current = editor.draft?.document
      if (destroyed || current?.id !== documentId) return
      editVersion = current.version
      const id = await assistant.startInline({
        scope: { projectId: current.projectId, documentId }, harness, model: assistant.selectedModel(harness),
        action: 'design_html', language: '', instruction,
        target: { documentId, version: current.version, sectionId: '', selection: null },
      })
      if (destroyed) assistant.discardInline(id)
      else runId = id
    } catch (cause) {
      operationError = errorMessage(cause)
    } finally {
      generating = false
    }
  }

  function editCSS(value: string) {
    if (draftCss === null) editVersion = version
    draftCss = value
  }

  async function save(reset = false) {
    const css = reset ? '' : draftCss
    const reviewedVersion = reset ? version : editVersion
    const reviewedRun = reset ? '' : runId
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
  <div class="controls">
    {#if assistant.defaultProvider}
      <form onsubmit={event => { event.preventDefault(); void generate() }}>
        <input bind:value={prompt} dir="auto" maxlength="4000" aria-label={t('describeDesign')}
          placeholder={t('describeDesign')} disabled={thinking || saving} />
        <button class="primary" type="submit" disabled={!prompt.trim() || thinking || saving}>
          <Sparkles size={15} />{t('designWithAI')}
        </button>
        {#if runId && thinking}
          <button type="button" class="ghost" onclick={() => void assistant.stop(runId)} disabled={run?.stopRequested}>{t('cancel')}</button>
        {/if}
      </form>
    {:else}
      <button type="button" class="ghost" onclick={onsetup}><Sparkles size={15} />{t('aiSetup')}</button>
    {/if}

    <div class="design-actions">
      {#if draftCss !== null}
        <button type="button" class="primary" disabled={!canKeep || saving || thinking} onclick={() => void save()}>{t('keep')}</button>
      {/if}
      {#if runId && assistant.defaultProvider}
        <button type="button" class="ghost" disabled={!prompt.trim() || thinking || saving} onclick={() => void generate()}>{t('retry')}</button>
      {/if}
      {#if draftCss !== null || runId}
        <button type="button" class="ghost" disabled={saving || thinking} onclick={discard}>{t('discard')}</button>
      {/if}
      <button type="button" class="ghost" title={t('resetDesign')} aria-label={t('resetDesign')} disabled={!savedCss || thinking || saving}
        onclick={() => void save(true)}><RotateCcw size={16} />{t('reset')}</button>
      <button type="button" class="ghost" aria-expanded={drawer} aria-controls="design-css" title={t('editDesignCSS')}
        onclick={() => { drawer = !drawer }}><CodeXml size={16} />CSS</button>
    </div>

    {#if thinking}
      <div class="design-progress" role="status">
        <Thinking text={run?.thinking ?? ''} live />
      </div>
    {/if}
    <textarea id="design-css" dir="ltr" hidden={!drawer} spellcheck={false} disabled={saving || thinking}
      aria-label={t('editDesignCSS')} value={draftCss ?? savedCss}
      oninput={event => editCSS(event.currentTarget.value)}></textarea>
    {#if operationError || previewError || stale}
      <p class="error" role="alert" dir="auto">{operationError || previewError || t('designChanged')}</p>
    {/if}
  </div>
  {#if preview}
    <iframe title={t('htmlDesignPreview')} sandbox="" srcdoc={preview.html}></iframe>
  {/if}
</section>

<style>
  .designer { display: flex; flex: 1; flex-direction: column; min-block-size: 0; padding: clamp(8px, 2vw, 22px); gap: 12px; background: var(--frame); }
  .controls {
    display: grid;
    gap: 8px;
    padding: 10px;
    background: var(--glass);
    backdrop-filter: blur(16px);
    border: 1px solid var(--bezel);
    border-radius: 10px;
    box-shadow: var(--sheen);
  }
  form, .design-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  form input { flex: 1 1 12rem; }
  .controls > button { justify-self: start; }
  textarea { inline-size: 100%; min-block-size: 8rem; font: .88rem/1.5 ui-monospace, monospace; }
  iframe { flex: 1; min-block-size: 220px; inline-size: 100%; border: 1px solid var(--bezel); border-radius: 8px; background: white; }
</style>

<script lang="ts">
  import { Button, Textarea } from '../ui'
  import { errorMessage } from '../api/errors'
  import { previewHTML } from '../api/exports'
  import { writing } from '../api/writing'
  import { t } from '../i18n.svelte'
  import { editor } from '../stores/editor.svelte'
  import { filterPublicationCSS, hookState, hooks } from '../plugins/core.svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { renderMarkdownWithPlugins } from '../markdown'
  import { htmlDesign, type HostViewProps } from './feature.svelte'

  let { documentId, visible }: HostViewProps = $props()
  let saving = $state(false)
  let drawer = $state(false)
  let draftCss = $state<string | null>(null)
  let editVersion = $state<number>()
  let operationError = $state('')
  let previewError = $state('')
  let preview = $state<{ html: string; version: number; css: string | null }>()

  const document = $derived(editor.draft?.document)
  const savedCss = $derived(document?.htmlCss ?? '')
  const version = $derived(document?.version)
  const stale = $derived(draftCss !== null && editVersion !== version)
  const canKeep = $derived(draftCss !== null && !stale && !previewError &&
    preview?.css === draftCss && preview?.version === version)

  $effect(() => {
    if (!visible) return
    return htmlDesign.attachRail({
      get expanded() { return drawer },
      get canReset() { return !!savedCss && !saving },
      toggle: () => { drawer = !drawer },
      reset: () => void save(true),
    })
  })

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
    // Collapsing the editor restores the saved design without losing the draft.
    const css = drawer ? draftCss : null
    const currentVersion = version
    let active = true
    previewError = ''
    // Rerun when plugins add or remove an html:css, html:head or markdown:* filter.
    void hookState.htmlRevision
    const base = css ?? savedCss
    const timer = setTimeout(async () => {
      try {
        const filtered = await filterPublicationCSS(base, { documentId, purpose: 'preview' })
        if (!active) return
        const html = await previewHTML(documentId, filtered ?? css)
        if (active) preview = { html: withPluginRendering(html), version: currentVersion, css }
      } catch (cause) {
        if (active) previewError = errorMessage(cause)
      }
    }, css === null ? 0 : 180)
    return () => { active = false; clearTimeout(timer) }
  })

  function discard() {
    draftCss = null
    editVersion = undefined
    operationError = ''
    drawer = false
  }

  function editCSS(value: string) {
    operationError = ''
    if (draftCss === null) editVersion = version
    draftCss = value
  }

  async function save(reset = false) {
    const css = reset ? '' : draftCss
    const reviewedVersion = reset ? version : editVersion
    if (saving || css === null || (reset ? !savedCss : !canKeep)) return
    saving = true
    operationError = ''
    try {
      let updated = false
      const ok = await editor.mutate(async current => {
        if (current.id !== documentId || current.version !== reviewedVersion) return
        const result = await writing.UpdateDocument({ ...current, htmlCss: css }, current.version)
        updated = true
        return result
      })
      if (ok && updated) discard()
      else {
        operationError = editor.error || t('designChanged')
        drawer = true
      }
    } finally {
      saving = false
    }
  }
</script>

<section class="designer" hidden={!visible} aria-label={t('htmlDesignPreview')}>
  {#if drawer}
    <div class="design-panel" id="design-css">
      <header>
        <label for="design-css-input">{t('editDesignCSS')}</label>
        <Button variant="ghost" size="sm" disabled={saving} onclick={discard}>{t('discard')}</Button>
        <Button variant="primary" size="sm" disabled={!canKeep || saving} onclick={() => void save()}>{t('keep')}</Button>
      </header>
      <Textarea id="design-css-input" dir="ltr" spellcheck={false} disabled={saving}
        value={draftCss ?? savedCss} oninput={event => editCSS(event.currentTarget.value)} />
    </div>
  {/if}
  {#if (drawer && (operationError || stale)) || previewError}
    <p class="error" role="alert" dir="auto">{operationError || previewError || t('designChanged')}</p>
  {/if}
  {#if preview}
    <iframe title={t('htmlDesignPreview')} sandbox="" srcdoc={preview.html}></iframe>
  {/if}
</section>

<style>
  .designer, iframe {
    flex: 1 1 auto;
    inline-size: 100%;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    padding: 0;
    margin: 0;
    border: 0;
    border-radius: 0;
    box-shadow: none;
    background: var(--paper);
  }
  .designer { display: flex; flex-direction: column; }
  .designer[hidden] { display: none; }

  .design-panel {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 8px 12px 12px;
    max-block-size: 50%;
    border-block-end: 1px solid var(--line);
    background: var(--elevated);
  }
  header { display: flex; align-items: center; gap: 6px; }
  label { margin-inline-end: auto; font-size: var(--fs-control); font-weight: 600; }
  .design-panel :global(textarea) {
    inline-size: 100%;
    block-size: 9rem;
    min-block-size: 0;
    resize: none;
    font: var(--fs-12-5)/1.55 var(--mono-font);
  }
  .error { margin: 0; padding: 8px 12px; font-size: var(--fs-13); }
</style>

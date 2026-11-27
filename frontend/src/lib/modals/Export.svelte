<script lang="ts">
  import { t } from '../i18n.svelte'
  import { Code, FileDown, FileText, Printer } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { exportDocument, printDocument } from '../api/exports'
  import { ExportFormat } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'

  let busy = $state(false)
  let error = $state('')
  let status = $state('')

  async function run(format?: ExportFormat) {
    if (busy || !editor.draft) return
    const id = editor.draft.document.id
    busy = true
    error = status = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveBeforeExport')
        return
      }
      if (format) {
        const result = await exportDocument(id, format)
        if (!result.cancelled) status = result.filename + " " + t('saved')
      } else {
        await printDocument(id)
      }
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<p class="export-title" dir="auto" lang="dv">{editor.draft?.document.title || t('untitled')}</p>
<div class="save-formats" role="group" aria-label={t('saveDocument')}>
  <button disabled={busy} onclick={() => void run(ExportFormat.ExportMarkdown)} title={t('saveMarkdownTitle')}>
    <FileDown size={16} strokeWidth={1.75} />
    <span>{t('saveMarkdown')} <small>Markdown</small></span>
  </button>
  <button disabled={busy} onclick={() => void run(ExportFormat.ExportDOCX)} title={t('saveWordTitle')}>
    <FileText size={16} strokeWidth={1.75} />
    <span>{t('saveWord')} <small>Word</small></span>
  </button>
</div>
<div class="toolbar">
  <button class="ghost" disabled={busy} onclick={() => void run(ExportFormat.ExportPDF)} title={t('savePDF')}>
    <FileText size={15} strokeWidth={1.75} /> PDF
  </button>
  <button class="ghost" disabled={busy} onclick={() => void run(ExportFormat.ExportHTML)} title={t('saveHTML')}>
    <Code size={15} strokeWidth={1.75} /> HTML
  </button>
  <button class="ghost" disabled={busy} onclick={() => void run()} title={t('printDocument')}>
    <Printer size={15} strokeWidth={1.75} /> {t('print')}
  </button>
</div>
{#if status}<p role="status" dir="auto">{status}</p>{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
  .export-title { color: var(--muted); overflow-wrap: anywhere; }
  .save-formats { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
  .save-formats button {
    justify-content: flex-start;
    gap: 10px;
    padding: 12px;
    background: var(--chrome);
    border-radius: 8px;
    text-align: start;
    font-weight: 650;
  }
  .save-formats button:hover:not(:disabled) { background: var(--selection); color: var(--accent); }
  small { display: block; margin-block-start: 3px; color: var(--muted); font-weight: 400; }
</style>

<script lang="ts">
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
        error = editor.error || 'އެކްސްޕޯޓްކުރުމުގެ ކުރިން ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'
        return
      }
      if (format) {
        const result = await exportDocument(id, format)
        if (!result.cancelled) status = result.filename + ' ރައްކާކުރެވިއްޖެ'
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

<p class="export-title" dir="auto" lang="dv">{editor.draft?.document.title || 'ސުރުޚީއެއް ނެތް'}</p>
<div class="save-formats" role="group" aria-label="ލިޔުން ރައްކާކުރުން">
  <button disabled={busy} onclick={() => void run(ExportFormat.ExportMarkdown)} title="Markdown (.md) އަށް ރައްކާކުރޭ">
    <FileDown size={16} strokeWidth={1.75} />
    <span>.md ރައްކާކުރޭ <small>Markdown</small></span>
  </button>
  <button disabled={busy} onclick={() => void run(ExportFormat.ExportDOCX)} title="Microsoft Word (.docx) އަށް ރައްކާކުރޭ">
    <FileText size={16} strokeWidth={1.75} />
    <span>.docx ރައްކާކުރޭ <small>Word</small></span>
  </button>
</div>
<div class="toolbar">
  <button class="ghost" disabled={busy} onclick={() => void run(ExportFormat.ExportPDF)} title="PDF އަށް ރައްކާކުރޭ">
    <FileText size={15} strokeWidth={1.75} /> PDF
  </button>
  <button class="ghost" disabled={busy} onclick={() => void run(ExportFormat.ExportHTML)} title="HTML އަށް ރައްކާކުރޭ">
    <Code size={15} strokeWidth={1.75} /> HTML
  </button>
  <button class="ghost" disabled={busy} onclick={() => void run()} title="ލިޔުން ޕްރިންޓްކުރޭ">
    <Printer size={15} strokeWidth={1.75} /> ޕްރިންޓް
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

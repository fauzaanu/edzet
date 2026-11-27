<script lang="ts">
  import { errorMessage } from '../api/errors'
  import { exportDocument, printDocument } from '../api/exports'
  import { ExportFormat } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'

  const formats = [
    [ExportFormat.ExportPDF, 'PDF'],
    [ExportFormat.ExportDOCX, 'DOCX'],
    [ExportFormat.ExportMarkdown, 'Markdown'],
    [ExportFormat.ExportHTML, 'HTML'],
  ] as const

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
        error = editor.error || 'Resolve the document conflict before exporting.'
        return
      }
      if (format) {
        const result = await exportDocument(id, format)
        if (!result.cancelled) status = 'Exported ' + result.filename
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

<p dir="auto" lang="dv">{editor.draft?.document.title}</p>
<div class="toolbar">
  {#each formats as [format, label]}
    <button disabled={busy} onclick={() => void run(format)} title={'Export to ' + label}>{label}</button>
  {/each}
  <button disabled={busy} onclick={() => void run()}>Print</button>
</div>
{#if status}<p role="status" dir="auto">{status}</p>{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

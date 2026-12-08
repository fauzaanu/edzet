<script lang="ts">
  import { FileUp, Plus, Sheet } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import { createSpreadsheet, importSpreadsheet, listSpreadsheets } from './api'

  let { onopen }: { onopen: (id: string) => void } = $props()

  type Item = Awaited<ReturnType<typeof listSpreadsheets>>[number]
  let items = $state.raw<Item[]>([])
  let title = $state('')
  let rtl = $state(false)
  let busy = $state(false)
  let problem = $state('')
  let picker = $state<HTMLInputElement>()

  // Reload when the vault's documents change.
  $effect(() => {
    void studio.documents
    const project = studio.projectId ?? ''
    if (!studio.folder) return
    listSpreadsheets(project).then(list => { items = list }).catch(cause => { problem = errorMessage(cause) })
  })

  async function create(event: SubmitEvent) {
    event.preventDefault()
    if (busy || !studio.folder) return
    busy = true
    problem = ''
    try {
      const created = await createSpreadsheet({ title: title.trim() || 'Untitled spreadsheet', rtl })
      title = ''
      await studio.refresh()
      onopen(created.id)
    } catch (cause) {
      problem = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  async function importFile(file: File) {
    if (!/\.(csv|tsv|txt|xlsx)$/i.test(file.name)) {
      problem = 'Choose a .csv, .tsv or .xlsx file'
      return
    }
    if (file.size > 32 * 1024 * 1024) {
      problem = 'The file is larger than 32 MiB'
      return
    }
    busy = true
    problem = ''
    try {
      const encoded = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result).split(',', 2)[1] ?? '')
        reader.onerror = () => reject(new Error('The file could not be read'))
        reader.readAsDataURL(file)
      })
      const created = await importSpreadsheet('', file.name, encoded)
      await studio.refresh()
      onopen(created.id)
    } catch (cause) {
      problem = file.name + ' · ' + errorMessage(cause)
    } finally {
      busy = false
      if (picker) picker.value = ''
    }
  }

  const when = (value: string) => {
    const date = new Date(value)
    return Number.isNaN(date.getTime()) ? '' : date.toLocaleDateString('en', { day: 'numeric', month: 'short', year: 'numeric' })
  }
</script>

<section class="home" aria-labelledby="sheets-heading">
  <header>
    <h1 id="sheets-heading">Spreadsheets</h1>
    <p>Workbooks with formulas, stored as .edzet files in this folder. Sheets can run right to left for Dhivehi.</p>
  </header>

  <form class="create" onsubmit={create}>
    <input dir="auto" placeholder="New spreadsheet title" aria-label="New spreadsheet title" bind:value={title} disabled={busy || !studio.folder} />
    <label title="Column A on the right, for Dhivehi"><input type="checkbox" bind:checked={rtl} /> Right to left</label>
    <button type="submit" class="primary" disabled={busy || !studio.folder}><Plus size={15} strokeWidth={1.75} /> Create</button>
    <button type="button" disabled={busy || !studio.folder} title="Import a .csv, .tsv or .xlsx file" onclick={() => picker?.click()}>
      <FileUp size={15} strokeWidth={1.75} /> Import
    </button>
    <input bind:this={picker} type="file" accept=".csv,.tsv,.txt,.xlsx" hidden
      onchange={event => { const file = event.currentTarget.files?.[0]; if (file) void importFile(file) }} />
  </form>
  {#if problem}<p class="error" role="alert" dir="auto">{problem}</p>{/if}

  {#if items.length}
    <ul class="list">
      {#each items as item (item.id)}
        <li>
          <button type="button" class="ghost" onclick={() => onopen(item.id)}>
            <Sheet size={16} strokeWidth={1.75} aria-hidden="true" />
            <span class="name" dir="auto">{item.title || 'Untitled spreadsheet'}</span>
            <span class="meta" dir="auto">{(item.sheets ?? []).slice(0, 4).join(' · ')}{(item.sheets?.length ?? 0) > 4 ? ' …' : ''}</span>
            <span class="meta">{when(item.updatedAt)}</span>
          </button>
        </li>
      {/each}
    </ul>
  {:else if studio.folder}
    <p class="empty">No spreadsheets in this folder yet.</p>
  {/if}
</section>

<style>
  .home { display: grid; gap: 16px; max-inline-size: 46rem; margin: 0 auto; padding: 48px 24px; }
  h1 { margin: 0; font-size: var(--fs-22); }
  header p { margin: 4px 0 0; color: var(--muted); }
  .create { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .create input:not([type]), .create input[dir] { flex: 1; min-inline-size: 12rem; }
  .create label { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-13); }
  .create button { display: inline-flex; align-items: center; gap: 6px; }
  .list { display: grid; gap: 2px; margin: 0; padding: 0; list-style: none; }
  .list button { display: flex; align-items: center; gap: 10px; inline-size: 100%; padding: 8px 10px; text-align: start; }
  .name { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--writing-font, var(--ui-font)); }
  .meta { color: var(--muted); font-size: var(--fs-12); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-inline-size: 14rem; }
  .empty { color: var(--muted); }
</style>

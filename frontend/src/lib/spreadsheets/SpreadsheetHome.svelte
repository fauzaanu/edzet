<script lang="ts">
  import { FileUp, Sheet } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import HomeSection from '../components/HomeSection.svelte'
  import HomeShell from '../components/HomeShell.svelte'
  import RecentGrid from '../components/RecentGrid.svelte'
  import StarterStrip from '../components/StarterStrip.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { createSpreadsheet, importSpreadsheet, saveWorkbook } from './api'
  import { gridOf, previewOf } from './preview'
  import SheetThumbnail from './SheetThumbnail.svelte'
  import { SHEET_STARTERS, applyStarter, starterCells, type SheetStarter } from './starters'

  let { onopen, onopenSetup }: {
    onopen: (id: string) => void
    onopenSetup?: (harnessId?: string) => void
  } = $props()

  let busy = $state(false)
  let problem = $state('')
  let picker = $state<HTMLInputElement>()

  // Each workbook is read once per change, for its thumbnail and sheet count.
  const books = $derived(studio.documents.filter(item => item.kind === 'spreadsheet')
    .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt))
    .map(item => ({ ...item, preview: previewOf(item.body) })))
  const starters = SHEET_STARTERS.map(starter => ({ ...starter, grid: gridOf(starterCells(starter)) }))
  const ready = $derived(!busy && !studio.switching && !!studio.folder)

  async function create(starter: SheetStarter) {
    if (!ready) return
    busy = true
    problem = ''
    try {
      const created = await createSpreadsheet({ title: starter.title, sheetName: starter.sheetName, rtl: !!starter.rtl })
      try {
        if (created.workbook && applyStarter(created.workbook, starter)) await saveWorkbook(created.id, created.version, created.workbook)
      } finally {
        await studio.refresh()
      }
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
</script>

<HomeShell count={books.length} noun={['spreadsheet', 'spreadsheets']} {onopenSetup}>
  {#snippet children({ columns, now })}
    <HomeSection id="sheets-recent" title="Recent spreadsheets">
      <RecentGrid items={books.slice(0, columns * 2)} {columns} {now} icon={Sheet} untitled="Untitled spreadsheet"
        empty="No spreadsheets in this folder yet. Pick a starter below or import a file; workbooks are saved as .edzet files beside your documents."
        detail={item => `${item.preview.sheets} ${item.preview.sheets === 1 ? 'sheet' : 'sheets'}`}
        onopen={item => onopen(item.id)}>
        {#snippet thumbnail(item)}<SheetThumbnail rows={item.preview.rows} rtl={item.preview.rtl} />{/snippet}
      </RecentGrid>
    </HomeSection>

    <HomeSection id="sheets-start" title="Start a new spreadsheet">
      {#snippet actions()}
        <button type="button" class="ghost sm" disabled={!ready} title="Import a .csv, .tsv or .xlsx file" onclick={() => picker?.click()}>
          <FileUp size={14} strokeWidth={1.75} />Import
        </button>
      {/snippet}
      <StarterStrip items={starters} ratio="4 / 3" width={184} label="Spreadsheet starters" {busy} disabled={!ready}
        onpick={starter => void create(starter)}>
        {#snippet preview(starter)}<SheetThumbnail rows={starter.grid} rtl={starter.rtl} framed={false} />{/snippet}
      </StarterStrip>
      <input bind:this={picker} type="file" accept=".csv,.tsv,.txt,.xlsx" hidden
        onchange={event => { const file = event.currentTarget.files?.[0]; if (file) void importFile(file) }} />
      {#if problem}<p class="error" role="alert" dir="auto">{problem}</p>{/if}
    </HomeSection>
  {/snippet}
</HomeShell>

<style>
  .error { margin: 0; font-size: var(--fs-13); }
</style>

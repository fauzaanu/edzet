<script lang="ts">
  import { Button, Checkbox, IconButton, Input, Modal, Radio, Select, Textarea } from '../../ui'
  import { Download, ExternalLink, ImagePlus, Languages, Play, Trash2 } from '@lucide/svelte'
  import { Browser } from '../../core/runtime'
  import { ai } from '../../api/ai'
  import {
    addCustomOCR, deleteCustomOCR, downloadFenvaru, pickOCRImage, type Catalog, type PickedImage, type Target, RunSize, TaskKind,
  } from '../../api/benchmark'
  import { errorMessage } from '../../api/errors'
  import { THINKING_LABELS, dhivehiFit, pickInitialLevel, type ModelEntry, type ThinkingLevel } from '../../ai/modelPicker'
  import type { HarnessId } from '../../ai/providers'
  import { FENVARU_TASKS, FENVARU_URL, MAX_TARGETS, SUITE_NAMES, SUITE_ORDER, TASK_ORDER, benchmarkEntries, type BenchmarkSuite, benchmarkTarget, itemsPerTarget, totalTurns } from '../../benchmark/helpers'
  import ProviderIcon from '../ProviderIcon.svelte'

  let { catalog = $bindable(), busy = false, onstart }: {
    catalog: Catalog
    busy?: boolean
    onstart: (cfg: { name: string; targets: Target[]; tasks: TaskKind[]; size: RunSize; autoDownloadFenvaru: boolean }) => void
  } = $props()

  const id = $props.id()
  type Row = { entry: ModelEntry; key: string }
  let models = $state<Record<string, Row[]>>({})
  let modelLoading = $state<Record<string, boolean>>({})
  let modelErrors = $state<Record<string, string>>({})
  /** Selected target keys (`harness|baseId`) mapped to the chosen Thinking Level. */
  let selected = $state<Record<string, ThinkingLevel>>({})
  let suite = $state<BenchmarkSuite>('fenvaru')
  let fenvaruTasks = $state<TaskKind[]>([TaskKind.TaskMT, TaskKind.TaskClassification, TaskKind.TaskNER, TaskKind.TaskQA])
  /** Only the selected benchmark's tasks: one run is one benchmark. */
  const tasks = $derived<TaskKind[]>(suite === 'fenvaru' ? fenvaruTasks : suite === 'ocr' ? [TaskKind.TaskOCR] : [TaskKind.TaskWriting])
  let size = $state<RunSize>(RunSize.SizeQuick)
  let name = $state('')
  let downloading = $state(false)
  let downloadError = $state('')
  let adding = $state(false)
  let picked = $state<PickedImage>()
  let ocrTitle = $state('')
  let ocrReference = $state('')
  let ocrError = $state('')
  let ocrBusy = $state(false)
  let removeError = $state('')

  const harnesses = $derived(catalog.harnesses ?? [])
  const fenvaru = $derived(catalog.fenvaru)
  const rowKey = (harness: string, model: string) => harness + '|' + model

  $effect(() => {
    for (const harness of harnesses) {
      if (!harness.available || harness.id in models || modelLoading[harness.id] || modelErrors[harness.id]) continue
      modelLoading[harness.id] = true
      ai.ListModels(harness.id).then(list => {
        models[harness.id] = benchmarkEntries(harness.id as HarnessId, list)
          .map(entry => ({ entry, key: rowKey(harness.id, entry.baseId) }))
      }, cause => {
        modelErrors[harness.id] = errorMessage(cause)
      }).finally(() => {
        modelLoading[harness.id] = false
      })
    }
  })

  const count = $derived(Object.keys(selected).length)
  const fenvaruSelected = $derived(suite === 'fenvaru')
  /** Standard and Full run the same OCR images and writing prompts, so those suites offer Quick and Full. */
  const sizeOptions = $derived((catalog.sizes ?? []).filter(info => suite === 'fenvaru' || info.id !== RunSize.SizeStandard))
  $effect(() => { if (!sizeOptions.some(info => info.id === size) && sizeOptions[0]) size = sizeOptions[0].id })
  const suiteBy: Record<BenchmarkSuite, string> = { fenvaru: 'by Mohamed Jailam', ocr: 'Edzet', writing: 'Edzet' }
  function sizeHint(info: { label: string; perTask: number; writing: number; ocr?: number }): string {
    if (suite === 'writing') return `${info.label} (${info.writing} prompts)`
    return info.label
  }
  const customOcr = $derived(catalog.customOcr ?? [])
  const available = $derived(fenvaru.downloaded ? fenvaru.taskCounts ?? {} : {})
  const builtInOcr = $derived(catalog.sizes?.find(info => info.id === size)?.ocr ?? 6)
  const perTarget = $derived(itemsPerTarget(size, tasks, catalog.sizes ?? [], available, customOcr.length))
  const turns = $derived(totalTurns(count, perTarget))

  const fit = (entry: ModelEntry) => dhivehiFit(entry)

  function toggle(row: Row, on: boolean) {
    if (on) {
      if (count >= MAX_TARGETS) return
      selected[row.key] = pickInitialLevel(row.entry)
    } else delete selected[row.key]
  }

  function toggleHarness(id: string, on: boolean) {
    for (const row of models[id] ?? []) {
      if (on && !(row.key in selected) && count < MAX_TARGETS) selected[row.key] = pickInitialLevel(row.entry)
      if (!on) delete selected[row.key]
    }
  }

  function selectOnePerCLI() {
    // One concrete model per available CLI: its best Dhivehi pick, else its first model.
    const next: Record<string, ThinkingLevel> = {}
    for (const harness of harnesses) {
      if (!harness.available || Object.keys(next).length >= MAX_TARGETS) continue
      const rows = models[harness.id] ?? []
      const row = rows.find(item => fit(item.entry).rank === 'best') ?? rows.find(item => fit(item.entry).great) ?? rows[0]
      if (row) next[row.key] = pickInitialLevel(row.entry)
    }
    selected = next
  }

  function selectPicks() {
    // Every model marked great at Dhivehi, Best and Cheapest first so the cap never drops them.
    const great = harnesses.filter(harness => harness.available)
      .flatMap(harness => (models[harness.id] ?? []).map(row => ({ row, fit: fit(row.entry) })))
      .filter(item => item.fit.great)
      .sort((a, b) => Number(!a.fit.rank) - Number(!b.fit.rank))
    selected = Object.fromEntries(great.slice(0, MAX_TARGETS).map(({ row }) => [row.key, pickInitialLevel(row.entry)]))
  }

  function toggleTask(task: TaskKind, on: boolean) {
    fenvaruTasks = on ? [...fenvaruTasks, task] : fenvaruTasks.filter(item => item !== task)
  }

  async function download() {
    downloading = true
    downloadError = ''
    try {
      catalog.fenvaru = await downloadFenvaru()
    } catch (cause) {
      downloadError = errorMessage(cause)
    } finally {
      downloading = false
    }
  }

  function openAdd() {
    picked = undefined; ocrTitle = ''; ocrReference = ''; ocrError = ''
    adding = true
  }

  async function choose() {
    ocrError = ''
    try {
      const image = await pickOCRImage()
      if (image.base64 || image.dataUrl) picked = image
    } catch (cause) { ocrError = errorMessage(cause) }
  }

  async function addPair() {
    if (!picked) { ocrError = 'Choose an image first.'; return }
    if (!ocrReference.trim()) { ocrError = 'Enter the exact text in the image.'; return }
    ocrBusy = true
    ocrError = ''
    try {
      const item = await addCustomOCR({ title: ocrTitle.trim(), imageName: picked.name,
        imageBase64: picked.base64 || picked.dataUrl, reference: ocrReference })
      catalog.customOcr = [...customOcr, item]
      adding = false
    } catch (cause) { ocrError = errorMessage(cause) } finally { ocrBusy = false }
  }

  async function removePair(id: string) {
    removeError = ''
    try {
      await deleteCustomOCR(id)
      catalog.customOcr = customOcr.filter(item => item.id !== id)
    } catch (cause) { removeError = errorMessage(cause) }
  }

  function start() {
    const targets: Target[] = []
    for (const harness of harnesses) {
      for (const row of models[harness.id] ?? []) {
        if (!(row.key in selected)) continue
        const level = selected[row.key]
        const { model, effort } = benchmarkTarget(row.entry, level)
        targets.push({ harness: harness.id, harnessLabel: harness.label, model,
          modelLabel: row.entry.label || model, effort })
      }
    }
    onstart({ name: name.trim(), targets, tasks: [...tasks].sort((a, b) => TASK_ORDER.indexOf(a) - TASK_ORDER.indexOf(b)),
      size, autoDownloadFenvaru: fenvaruSelected })
  }

  const taskInfo = (id: string) => catalog.tasks?.find(task => task.id === id)
  const shortTask: Record<string, string> = { mt: 'Translation', classification: 'Classification', ner: 'NER', qa: 'QA' }
</script>

<div class="setup">
  <section class="card" aria-labelledby="bench-models">
    <header class="card-head">
      <h2 id="bench-models">Models</h2>
      <span class="count" class:full={count >= MAX_TARGETS}>{count} / {MAX_TARGETS} selected</span>
      <div class="quick">
        <Button variant="ghost" size="sm" title="One model per available CLI, its Dhivehi pick when it has one" onclick={selectOnePerCLI}>One per CLI</Button>
        <Button variant="ghost" size="sm" title="Models marked great at Dhivehi" onclick={selectPicks}>Dhivehi picks</Button>
        <Button variant="ghost" size="sm" title="Clear the selection" onclick={() => { selected = {} }}>Clear</Button>
      </div>
    </header>
    {#each harnesses as harness (harness.id)}
      {@const rows = models[harness.id] ?? []}
      {@const chosen = rows.filter(row => row.key in selected).length}
      <div class="harness" class:off={!harness.available}>
        <label class="harness-head">
          <Checkbox disabled={!harness.available || !rows.length}
            checked={rows.length > 0 && chosen === rows.length} indeterminate={chosen > 0 && chosen < rows.length}
            onchange={event => toggleHarness(harness.id, event.currentTarget.checked)} />
          <ProviderIcon provider={harness.id as HarnessId} size={16} />
          <span class="harness-name">{harness.label}</span>
          {#if !harness.available}<span class="note">Unavailable</span>
          {:else if modelErrors[harness.id]}<span class="note error" title={modelErrors[harness.id]}>Models unavailable</span>
          {:else if modelLoading[harness.id] || !(harness.id in models)}<span class="note">Loading models</span>
          {:else if !rows.length}<span class="note">No models available</span>{/if}
        </label>
        {#if harness.available && rows.length}
          <ul class="models">
            {#each rows as row (row.key)}
              {@const f = fit(row.entry)}
              {@const on = row.key in selected}
              <li>
                <label class="model">
                  <Checkbox checked={on} disabled={!on && count >= MAX_TARGETS}
                    onchange={event => toggle(row, event.currentTarget.checked)} />
                  <span class="model-name" title={row.entry.baseId}>{row.entry.label || row.entry.baseId}</span>
                  {#if f.great}
                    <span class="fit" title={f.rank === 'best' ? 'Best at Dhivehi' : f.rank === 'cheapest' ? 'Cheapest good at Dhivehi' : 'Great at Dhivehi'}>
                      <Languages size={13} strokeWidth={1.75} aria-hidden="true" />
                      {#if f.rank === 'best'}Best{:else if f.rank === 'cheapest'}Cheapest{/if}
                      <span class="sr-only">Great at Dhivehi</span>
                    </span>
                  {/if}
                </label>
                {#if on && row.entry.levels.length}
                  <Select class="effort" label={'Thinking level for ' + row.entry.label} bind:value={selected[row.key]}>
                    {#each row.entry.levels as level (level)}<option value={level}>{THINKING_LABELS[level]}</option>{/each}
                  </Select>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/each}
  </section>

  <section class="card tasks-card" aria-labelledby="bench-suites">
    <header class="card-head"><h2 id="bench-suites">Benchmark</h2><span class="note">One benchmark per run</span></header>
    <div class="picker" role="radiogroup" aria-label="Benchmark">
      {#each SUITE_ORDER as option (option)}
        <label class:on={suite === option}>
          <Radio name={id + '-suite'} value={option} bind:group={suite} />
          <strong>{SUITE_NAMES[option]}</strong><small>{suiteBy[option]}</small>
        </label>
      {/each}
    </div>
    {#if suite === 'fenvaru'}
    <div class="suite">
      <div class="suite-head">
        <span class="note">{fenvaru.downloaded ? `Ready · ${fenvaru.totalItems} items` : 'Not downloaded'}</span>
        <Button variant="ghost" size="sm" disabled={downloading}
          title={fenvaru.downloaded ? 'Download the dataset again' : 'Download the dataset (a run also downloads it)'} onclick={download}>
          <Download size={14} strokeWidth={1.75} />{downloading ? 'Downloading' : fenvaru.downloaded ? 'Refresh' : 'Download'}
        </Button>
      </div>
      {#if downloadError || fenvaru.error}<p class="error" role="alert">{downloadError || fenvaru.error}</p>{/if}
      <div class="tasks">
        {#each FENVARU_TASKS as task (task)}
          <label title={taskInfo(task)?.description ?? ''}>
            <Checkbox checked={fenvaruTasks.includes(task as TaskKind)}
              onchange={event => toggleTask(task as TaskKind, event.currentTarget.checked)} />
            {shortTask[task]}
          </label>
        {/each}
      </div>
      <p class="attribution">
        Datasets and the 4-task methodology are Mohamed Jailam's FENVARU; Edzet ports the scoring to Go
        (MT uses chrF++, NER adds non-O entity F1, QA uses FENVARU Thaana normalization).
        <Button variant="plain" class="link" title="Open FENVARU on GitHub" onclick={() => void Browser.OpenURL(FENVARU_URL).catch(() => undefined)}>
          github.com/muhammedjailam/fenvaru<ExternalLink size={12} strokeWidth={1.75} aria-hidden="true" />
        </Button>
      </p>
    </div>
    {:else if suite === 'ocr'}
    <div class="suite">
      <div class="suite-head">
        <span class="note">{builtInOcr} built-in{customOcr.length ? ` + ${customOcr.length} custom` : ''}</span>
        <Button variant="ghost" size="sm" title="Add your own image and its exact text" onclick={openAdd}>
          <ImagePlus size={14} strokeWidth={1.75} />Add image
        </Button>
      </div>
      <p class="attribution">
        Rendered Thaana passages across clean, calligraphic, and scan styles, scored by character accuracy (100 − CER).
      </p>
      {#if removeError}<p class="error" role="alert">{removeError}</p>{/if}
      {#if customOcr.length}
        <ul class="custom">
          {#each customOcr as pair (pair.id)}
            <li>
              {#if pair.imageDataUrl}<img src={pair.imageDataUrl} alt="" />{/if}
              <span class="custom-title" dir="auto">{pair.title || pair.imageName}</span>
              <span class="custom-ref" dir="auto">{pair.reference}</span>
              <IconButton size="sm" label={'Delete ' + (pair.title || pair.imageName)}
                title="Delete this pair" onclick={() => removePair(pair.id)}><Trash2 size={14} strokeWidth={1.75} /></IconButton>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
    {:else}
    <div class="suite">
      <p class="attribution">
        6 Dhivehi prompts: <span dir="auto">އެންމެ މާތް</span>, <span dir="auto">މާތް</span>, <span dir="auto">އާދައިގެ</span>,
        <span dir="auto">އަދަބީ</span>, a summary and mixed Dhivehi and English, judged blind A/B with Thaana hygiene.
      </p>
    </div>
    {/if}

    <div class="sizes" role="radiogroup" aria-label="Run size">
      {#each sizeOptions as info (info.id)}
        <label class="size" class:on={size === info.id}>
          <Radio name={id + '-size'} value={info.id} bind:group={size} />
          <span>{sizeHint(info)}</span>
          <small>{itemsPerTarget(info.id, tasks, catalog.sizes ?? [], available, customOcr.length)} items</small>
        </label>
      {/each}
    </div>

    <div class="go">
      <Input type="text" dir="auto" placeholder="Auto-named" label="Run name" bind:value={name} />
      <Button variant="primary" disabled={busy || !count || !tasks.length || !turns}
        title={count ? `${count} models × ${perTarget} items` : 'Select at least one model'} onclick={start}>
        <Play size={15} strokeWidth={1.75} />Run · {turns} turns
      </Button>
    </div>
  </section>
</div>

{#if adding}
  <Modal title="Add OCR image" onclose={() => { if (!ocrBusy) adding = false }}>
    <form class="ocr-form" onsubmit={event => { event.preventDefault(); void addPair() }}>
      <div class="pick">
        <Button variant="ghost" size="sm" onclick={choose}><ImagePlus size={14} strokeWidth={1.75} />Choose image</Button>
        {#if picked}<span class="note" title={picked.name}>{picked.name}</span>{/if}
      </div>
      {#if picked?.dataUrl}<div class="preview"><img src={picked.dataUrl} alt={'Preview of ' + picked.name} /></div>{/if}
      <label class="field">
        <span>Title</span>
        <Input type="text" dir="auto" placeholder="Auto from filename" bind:value={ocrTitle} />
      </label>
      <label class="field">
        <span>Exact text in the image</span>
        <Textarea dir="auto" rows={6} class="dv" bind:value={ocrReference} />
      </label>
      {#if ocrError}<p class="error" role="alert">{ocrError}</p>{/if}
      <div class="form-actions">
        <Button variant="ghost" disabled={ocrBusy} onclick={() => { adding = false }}>Cancel</Button>
        <Button variant="primary" type="submit" disabled={ocrBusy || !picked || !ocrReference.trim()}>{ocrBusy ? 'Adding' : 'Add pair'}</Button>
      </div>
    </form>
  </Modal>
{/if}

<style>
  .setup { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: 16px; align-items: start; }
  .tasks-card { position: sticky; top: 0; }
  @container bench (max-width: 760px) { .setup { grid-template-columns: minmax(0, 1fr); } .tasks-card { position: static; } }
  .card { display: grid; gap: 12px; padding: 16px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); min-inline-size: 0; }
  .card-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
  h2 { font-size: var(--fs-15); font-weight: 600; }
  .count { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .count.full { color: var(--warning); }
  .quick { display: flex; flex-wrap: wrap; gap: 4px; margin-inline-start: auto; }
  .harness { display: grid; gap: 4px; padding-block: 8px; border-block-start: 1px solid var(--line); }
  .harness.off { opacity: .55; }
  .harness-head, .model, .tasks label, .suite-head { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .harness-name { font-weight: 600; font-size: var(--fs-13); }
  .note { color: var(--muted); font-size: var(--fs-12); }
  .models { list-style: none; margin: 0; padding: 0; padding-inline-start: 24px; display: grid; gap: var(--ui-row-gap); }
  .models li { display: flex; align-items: center; gap: 8px; min-block-size: 28px; }
  .model { flex: 1; font-size: var(--fs-13); }
  .model-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .fit { display: inline-flex; align-items: center; gap: 3px; color: var(--accent); font-size: var(--fs-11); flex: none; }
  .models :global(.effort) { block-size: 26px; font-size: var(--fs-12); padding-inline: 6px; }
  .suite { display: grid; gap: 8px; padding: 12px; border-radius: var(--r-control); background: var(--surface); }
  .suite-head .note { flex: 1; }
  .tasks { display: flex; flex-wrap: wrap; gap: 6px 16px; font-size: var(--fs-13); }
  .attribution { color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }
  .attribution :global(.link) { display: inline-flex; gap: 3px; align-items: center; padding: 0; min-block-size: 0; border: 0; background: none; color: var(--accent); font-size: var(--fs-12); }
  .attribution :global(.link):hover:not(:disabled) { background: none; text-decoration: underline; }
  .sizes { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 6px; }
  .size, .picker label { position: relative; align-content: center; text-align: center; line-height: 1.35; }
  .tasks-card :global(.ui-radio) { position: absolute; inset: 0; inline-size: 100%; block-size: 100%; opacity: 0; }
  .size:has(:focus-visible), .picker label:has(:focus-visible) { text-decoration: underline; }
  .size:not(.on):hover, .picker label:not(.on):hover { background: var(--hover); }
  .size { display: grid; color: var(--ink); gap: 2px; justify-items: center; padding: 8px 6px; border-radius: var(--r-control); background: var(--surface); }
  .size small { color: var(--muted); font-size: var(--fs-11); }
  .size.on { background: var(--selection); color: var(--accent); }
  .go { display: flex; flex-wrap: wrap; gap: 8px; }
  .go :global(input) { flex: 1 1 140px; min-inline-size: 0; block-size: var(--h-control); }
  .go :global(.primary) { block-size: var(--h-control); }
  .error { font-size: var(--fs-12); }
  .picker { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .picker label { display: grid; gap: 1px; justify-items: center; min-inline-size: 0; padding: 6px 4px; border: 0; border-radius: var(--r-control); background: none; color: var(--muted); }
  .picker label strong { font-size: var(--fs-13); font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-inline-size: 100%; }
  .picker label small { font-size: var(--fs-11); color: var(--quiet); }
  .picker label.on { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .custom { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; }
  .custom li { display: flex; align-items: center; gap: 8px; min-inline-size: 0; font-size: var(--fs-12); }
  .custom img { inline-size: 40px; block-size: 28px; object-fit: contain; flex: none; border-radius: var(--r-link); background: var(--control-white); border: 1px solid var(--line); }
  .custom-title { flex: none; max-inline-size: 30%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
  .custom-ref { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font-family: var(--writing-font); }
  .ocr-form { display: grid; gap: 12px; }
  .pick { display: flex; align-items: center; gap: 8px; min-inline-size: 0; }
  .pick .note { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .preview { display: flex; justify-content: center; padding: 8px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--control-white); }
  .preview img { display: block; max-inline-size: 100%; max-block-size: 240px; object-fit: contain; }
  .field { display: grid; gap: 4px; font-size: var(--fs-12); color: var(--muted); }
  .field :global(input), .field :global(textarea) { color: var(--ink); font-size: var(--fs-13); }
  .field :global(textarea.dv) { font-family: var(--font-dhivehi, var(--writing-font)); font-size: var(--fs-15); line-height: 1.75; resize: vertical; }
  .form-actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>

<script module lang="ts">
  import {
    defaultGraphOptions,
    normalizeGraphOptions,
    type GraphChartType,
    type GraphColumn,
    type GraphOptions,
  } from './chartGraph'

  /** Creates an editable graph options draft for a given graph chart type. */
  export function graphDraft(
    type: GraphChartType,
    saved?: GraphOptions | null,
    columns: readonly GraphColumn[] = [],
  ): GraphOptions {
    const colLetters = columns.map(c => c.column)
    if (!saved) return defaultGraphOptions(type, colLetters)
    const normalized = normalizeGraphOptions(type, saved)
    if (type === 'alluvial') {
      const stages = normalized.stages?.length ? normalized.stages.slice() : []
      while (stages.length < 2) {
        const next = colLetters.find(c => !stages.includes(c) && c !== normalized.weight) ?? ''
        stages.push(next)
      }
      const weight =
        normalized.weight ||
        colLetters.find(c => !stages.includes(c)) ||
        ''
      return { stages, weight }
    }
    const source = normalized.source || colLetters[0] || ''
    const target = normalized.target || colLetters.find(c => c !== source) || ''
    const weight =
      normalized.weight ||
      (type === 'network' ? '' : colLetters.find(c => c !== source && c !== target) || '')
    const out: GraphOptions = {
      source,
      target,
      ...(weight ? { weight } : {}),
      ...(normalized.nodeRange ? { nodeRange: normalized.nodeRange } : {}),
      ...(normalized.nodeSheet ? { nodeSheet: normalized.nodeSheet } : {}),
      ...(normalized.nodeId ? { nodeId: normalized.nodeId } : {}),
      ...(normalized.nodeLabel ? { nodeLabel: normalized.nodeLabel } : {}),
    }
    if (type === 'network') {
      out.layout = normalized.layout || 'force'
      if (normalized.seed) out.seed = normalized.seed
      if (out.layout === 'force' && normalized.iterations) out.iterations = normalized.iterations
      if (normalized.directed) out.directed = true
    } else if (type === 'chord' && normalized.directed) {
      out.directed = true
    }
    return out
  }
</script>

<script lang="ts">
  import { Button, Checkbox, Input, Select } from '../ui'
  import { MAX_GRAPH_ITERATIONS, MAX_GRAPH_SEED, MAX_GRAPH_STAGES } from './chartGraph'
  import { columnName, parseRange } from './refs'

  let {
    type,
    columns,
    sheets,
    sourceSheetName,
    draft = $bindable(),
  }: {
    type: GraphChartType
    columns: readonly GraphColumn[]
    sheets: readonly string[]
    sourceSheetName: string
    draft: GraphOptions
  } = $props()

  const colLetters = $derived(columns.map(c => c.column))
  const stages = $derived(draft.stages ?? ['', ''])
  const usedCols = $derived.by(() => {
    const used = new Set<string>()
    if (type === 'alluvial') {
      for (const s of stages) if (s) used.add(s)
      if (draft.weight) used.add(draft.weight)
    } else {
      if (draft.source) used.add(draft.source)
      if (draft.target) used.add(draft.target)
      if (draft.weight) used.add(draft.weight)
    }
    return used
  })

  const layoutMode = $derived(draft.layout || 'force')
  const parsedNodeRange = $derived(
    draft.nodeRange && !draft.nodeRange.includes(',') ? parseRange(draft.nodeRange) : null,
  )
  const nodeRangeCols = $derived.by(() => {
    if (!parsedNodeRange) return [] as string[]
    const out: string[] = []
    for (let c = parsedNodeRange.start.col; c <= parsedNodeRange.end.col && out.length < 257; c++) {
      out.push(columnName(c))
    }
    return out
  })
  const effectiveNodeIdCol = $derived(draft.nodeId || nodeRangeCols[0] || '')
  const missingNodeSheet = $derived(
    !!draft.nodeSheet && !sheets.some(s => s.toLowerCase() === draft.nodeSheet!.toLowerCase()),
  )
  let nodeTableOpen = $state(false)
  $effect(() => {
    if (draft.nodeRange) nodeTableOpen = true
  })

  function setRole(role: 'source' | 'target' | 'weight', value: string) {
    const next = { ...draft, [role]: value || undefined }
    if (!value) delete next[role]
    draft = next
  }

  function setStage(index: number, value: string) {
    const nextStages = stages.slice()
    nextStages[index] = value
    draft = { ...draft, stages: nextStages }
  }

  function addStage() {
    if (stages.length >= MAX_GRAPH_STAGES) return
    const nextCol = colLetters.find(c => !usedCols.has(c)) ?? ''
    draft = { ...draft, stages: [...stages, nextCol] }
  }

  function removeStage(index: number) {
    if (stages.length <= 2) return
    draft = { ...draft, stages: stages.filter((_, i) => i !== index) }
  }

  function moveStage(index: number, delta: -1 | 1) {
    const target = index + delta
    if (target < 0 || target >= stages.length) return
    const nextStages = stages.slice()
    const tmp = nextStages[index]
    nextStages[index] = nextStages[target]
    nextStages[target] = tmp
    draft = { ...draft, stages: nextStages }
  }

  function setLayout(mode: string) {
    const next: GraphOptions = { ...draft, layout: mode }
    if (mode === 'radial' || mode === 'packed') delete next.iterations
    draft = next
  }

  function setSeed(raw: string) {
    const next = { ...draft }
    if (!raw.trim()) {
      delete next.seed
    } else {
      const parsed = Math.trunc(Number(raw))
      next.seed = Number.isFinite(parsed) ? Math.max(0, Math.min(MAX_GRAPH_SEED, parsed)) : undefined
      if (!next.seed) delete next.seed
    }
    draft = next
  }

  function setIterations(raw: string) {
    const next = { ...draft }
    if (!raw.trim()) {
      delete next.iterations
    } else {
      const parsed = Math.trunc(Number(raw))
      next.iterations = Number.isFinite(parsed) ? Math.max(0, Math.min(MAX_GRAPH_ITERATIONS, parsed)) : undefined
      if (!next.iterations) delete next.iterations
    }
    draft = next
  }

  function setNodeRange(value: string) {
    const trimmed = value.trim()
    const next = { ...draft }
    if (!trimmed) {
      delete next.nodeRange
      delete next.nodeSheet
      delete next.nodeId
      delete next.nodeLabel
    } else {
      next.nodeRange = trimmed
    }
    draft = next
  }

  function setNodeField(field: 'nodeSheet' | 'nodeId' | 'nodeLabel', value: string) {
    const next = { ...draft }
    if (!value) delete next[field]
    else next[field] = value
    if (field === 'nodeId' && next.nodeLabel && next.nodeLabel === (value || nodeRangeCols[0])) {
      delete next.nodeLabel
    }
    draft = next
  }

  function clearNodeTable() {
    const next = { ...draft }
    delete next.nodeRange
    delete next.nodeSheet
    delete next.nodeId
    delete next.nodeLabel
    draft = next
  }
</script>

<div class="graph-fields">
  {#if type === 'alluvial'}
    <p class="hint">Bind 2 or more ordered stage columns and a nonnegative weight column.</p>
    <div class="stages">
      {#each stages as col, i (i)}
        <div class="stage-row">
          <label>Stage {i + 1}
            <Select aria-label={'Stage ' + (i + 1) + ' column'} value={col} onchange={e => setStage(i, e.currentTarget.value)}>
              <option value="">Choose column…</option>
              {#if col && !colLetters.includes(col)}
                <option value={col} disabled>Outside range · {col}</option>
              {/if}
              {#each columns as field (field.column)}
                <option value={field.column} disabled={col !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
          <div class="stage-actions">
            <Button variant="ghost" size="sm" aria-label={'Move stage ' + (i + 1) + ' up'} disabled={i === 0} onclick={() => moveStage(i, -1)}>Up</Button>
            <Button variant="ghost" size="sm" aria-label={'Move stage ' + (i + 1) + ' down'} disabled={i === stages.length - 1} onclick={() => moveStage(i, 1)}>Down</Button>
            {#if stages.length > 2}
              <Button variant="ghost" size="sm" aria-label={'Remove stage ' + (i + 1)} onclick={() => removeStage(i)}>Remove</Button>
            {/if}
          </div>
        </div>
      {/each}
      {#if stages.length < MAX_GRAPH_STAGES && stages.length < Math.max(2, columns.length - 1)}
        <Button variant="ghost" size="sm" class="add-stage" onclick={addStage}>Add stage</Button>
      {/if}
    </div>
    <label class="role">Weight
      <Select aria-label="Weight column" value={draft.weight ?? ''} onchange={e => setRole('weight', e.currentTarget.value)}>
        <option value="">Choose column…</option>
        {#if draft.weight && !colLetters.includes(draft.weight)}
          <option value={draft.weight} disabled>Outside range · {draft.weight}</option>
        {/if}
        {#each columns as field (field.column)}
          <option value={field.column} disabled={draft.weight !== field.column && usedCols.has(field.column)}>
            {field.column} · {field.name}
          </option>
        {/each}
      </Select>
    </label>
  {:else}
    <p class="hint">
      {#if type === 'network'}
        Bind source and target columns. Weight is optional (defaults to 1).
      {:else}
        Bind source, target and nonnegative weight columns.
      {/if}
    </p>
    <label class="role">Source
      <Select aria-label="Source column" value={draft.source ?? ''} onchange={e => setRole('source', e.currentTarget.value)}>
        <option value="">Choose column…</option>
        {#if draft.source && !colLetters.includes(draft.source)}
          <option value={draft.source} disabled>Outside range · {draft.source}</option>
        {/if}
        {#each columns as field (field.column)}
          <option value={field.column} disabled={draft.source !== field.column && usedCols.has(field.column)}>
            {field.column} · {field.name}
          </option>
        {/each}
      </Select>
    </label>
    <label class="role">Target
      <Select aria-label="Target column" value={draft.target ?? ''} onchange={e => setRole('target', e.currentTarget.value)}>
        <option value="">Choose column…</option>
        {#if draft.target && !colLetters.includes(draft.target)}
          <option value={draft.target} disabled>Outside range · {draft.target}</option>
        {/if}
        {#each columns as field (field.column)}
          <option value={field.column} disabled={draft.target !== field.column && usedCols.has(field.column)}>
            {field.column} · {field.name}
          </option>
        {/each}
      </Select>
    </label>
    <label class="role">Weight
      <Select aria-label="Weight column" value={draft.weight ?? ''} onchange={e => setRole('weight', e.currentTarget.value)}>
        <option value="">{type === 'network' ? 'None (equal weight 1)' : 'Choose column…'}</option>
        {#if draft.weight && !colLetters.includes(draft.weight)}
          <option value={draft.weight} disabled>Outside range · {draft.weight}</option>
        {/if}
        {#each columns as field (field.column)}
          <option value={field.column} disabled={draft.weight !== field.column && usedCols.has(field.column)}>
            {field.column} · {field.name}
          </option>
        {/each}
      </Select>
    </label>

    {#if type === 'network'}
      <label class="role">Layout
        <Select aria-label="Network layout" value={layoutMode} onchange={e => setLayout(e.currentTarget.value)}>
          <option value="force">Force-directed</option>
          <option value="radial">Radial</option>
          <option value="packed">Packed</option>
        </Select>
      </label>
      <div class="pair">
        <label class="stack">Seed
          <Input type="number" dir="ltr" aria-label="Layout seed" min="0" max={MAX_GRAPH_SEED} step="1" placeholder="0"
            value={draft.seed ?? ''} onchange={e => setSeed(e.currentTarget.value)} />
        </label>
        {#if layoutMode === 'force'}
          <label class="stack">Iterations
            <Input type="number" dir="ltr" aria-label="Force iterations" min="0" max={MAX_GRAPH_ITERATIONS} step="1" placeholder="64 (auto)"
              value={draft.iterations ?? ''} onchange={e => setIterations(e.currentTarget.value)} />
          </label>
        {/if}
      </div>
      <label class="check">
        <Checkbox checked={!!draft.directed}
          onchange={e => draft = { ...draft, directed: e.currentTarget.checked || undefined }} />
        Directed edges
      </label>
    {:else if type === 'chord'}
      <label class="check">
        <Checkbox checked={!!draft.directed}
          onchange={e => draft = { ...draft, directed: e.currentTarget.checked || undefined }} />
        Directed ribbons
      </label>
    {/if}

    <details class="node-table" bind:open={nodeTableOpen}>
      <summary>Node table{draft.nodeRange ? ' · ' + draft.nodeRange : ''}</summary>
      <div class="node-body">
        <p class="hint">Optional table for isolated nodes and custom labels. Every edge endpoint must appear in this table.</p>
        {#if sheets.length > 1 || missingNodeSheet}
          <label class="stack">Node sheet
            <Select aria-label="Node sheet" value={draft.nodeSheet ?? ''} disabled={!draft.nodeRange}
              onchange={e => setNodeField('nodeSheet', e.currentTarget.value)}>
              <option value="">Same sheet · {sourceSheetName}</option>
              {#if missingNodeSheet}
                <option value={draft.nodeSheet} disabled>Missing · {draft.nodeSheet}</option>
              {/if}
              {#each sheets as tab (tab)}
                {#if tab.toLowerCase() !== sourceSheetName.toLowerCase()}
                  <option value={tab} dir="auto">{tab}</option>
                {/if}
              {/each}
            </Select>
          </label>
        {/if}
        <label class="stack">Node range
          <Input dir="ltr" aria-label="Node range" placeholder="e.g. E1:F10"
            value={draft.nodeRange ?? ''} onchange={e => setNodeRange(e.currentTarget.value)} />
        </label>
        {#if nodeRangeCols.length > 0}
          <div class="pair">
            <label class="stack">Node ID
              <Select aria-label="Node ID column" value={draft.nodeId ?? ''} onchange={e => setNodeField('nodeId', e.currentTarget.value)}>
                <option value="">First · {nodeRangeCols[0]}</option>
                {#if draft.nodeId && !nodeRangeCols.includes(draft.nodeId)}
                  <option value={draft.nodeId} disabled>Outside · {draft.nodeId}</option>
                {/if}
                {#each nodeRangeCols as col (col)}
                  <option value={col}>Column {col}</option>
                {/each}
              </Select>
            </label>
            <label class="stack">Node label
              <Select aria-label="Node label column" value={draft.nodeLabel ?? ''} onchange={e => setNodeField('nodeLabel', e.currentTarget.value)}>
                <option value="">None (use ID)</option>
                {#if draft.nodeLabel && !nodeRangeCols.includes(draft.nodeLabel)}
                  <option value={draft.nodeLabel} disabled>Outside · {draft.nodeLabel}</option>
                {/if}
                {#each nodeRangeCols as col (col)}
                  <option value={col} disabled={col === effectiveNodeIdCol}>Column {col}</option>
                {/each}
              </Select>
            </label>
          </div>
        {/if}
        {#if draft.nodeRange}
          <Button variant="ghost" size="sm" class="clear-nodes" onclick={clearNodeTable}>Clear node table</Button>
        {/if}
      </div>
    </details>
  {/if}
</div>

<style>
  .graph-fields { display: grid; gap: 9px; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; font-size: var(--fs-12); }
  .hint { margin: 0; color: var(--muted); line-height: 1.4; }
  .role { display: grid; grid-template-columns: 4.5rem minmax(0, 1fr); gap: 6px; align-items: center; color: var(--muted); font-weight: 500; }
  .stack { display: grid; gap: 4px; min-inline-size: 0; color: var(--muted); font-weight: 500; }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .graph-fields :global(select), .graph-fields :global(input:not([type='checkbox'])) {
    inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control);
    border-color: var(--bezel); font-variant-numeric: tabular-nums;
  }
  .check { display: flex; align-items: center; gap: 6px; color: var(--ink); font-weight: 500; }
  .check :global(input) { inline-size: auto; min-block-size: 0; }
  .stages { display: grid; gap: 6px; }
  .stage-row { display: grid; gap: 4px; padding: 6px 8px; border-radius: var(--r-control); background: var(--surface); }
  .stage-row label { display: grid; grid-template-columns: 4.25rem minmax(0, 1fr); gap: 6px; align-items: center; color: var(--muted); font-weight: 500; }
  .stage-actions { display: flex; justify-content: flex-end; gap: 4px; }
  .graph-fields :global(.add-stage), .graph-fields :global(.clear-nodes) { justify-self: start; }
  .node-table { min-inline-size: 0; padding-block-start: 6px; border-block-start: 1px solid var(--line); }
  .node-table summary { cursor: pointer; font-weight: 600; color: var(--ink); }
  .node-table summary:focus-visible, .graph-fields :global(button:focus-visible) { text-decoration: underline; }
  .node-body { display: grid; gap: 8px; margin-block-start: 8px; }
</style>

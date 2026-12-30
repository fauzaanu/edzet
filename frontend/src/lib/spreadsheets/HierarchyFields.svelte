<script module lang="ts">
  import {
    defaultHierarchyOptions,
    normalizeHierarchyOptions,
    type HierarchyColumn,
    type HierarchyOptions,
  } from './chartHierarchy'

  /** Creates an editable hierarchy options draft for treemap and sunburst charts. */
  export function hierarchyDraft(
    saved?: HierarchyOptions | null,
    columns: readonly HierarchyColumn[] = [],
  ): HierarchyOptions {
    const colLetters = columns.map(c => c.column)
    if (!saved) return defaultHierarchyOptions(colLetters)
    const norm = normalizeHierarchyOptions(saved)
    const id = norm.id || colLetters[0] || ''
    const hasPathSep = !!norm.pathSep
    const parent = hasPathSep ? '' : (norm.parent ?? '')
    const value =
      norm.value ||
      colLetters.find(c => c !== id && c !== parent && c !== norm.label) ||
      ''
    const out: HierarchyOptions = {
      id,
      ...(parent ? { parent } : {}),
      ...(hasPathSep ? { pathSep: norm.pathSep } : {}),
      value,
      ...(norm.label ? { label: norm.label } : {}),
      sort: norm.sort || 'source',
      ...(norm.rootId ? { rootId: norm.rootId } : {}),
    }
    return out
  }
</script>

<script lang="ts">
  import StableText from '../ui/StableText.svelte'
  import { Button, Input, Select } from '../ui'
  import {
    duplicateLabelCounts,
    MAX_HIERARCHY_PATH_SEP_BYTES,
    type HierarchyPlot,
  } from './chartHierarchy'

  const pathHint = 'Split delimited path strings into stable ancestor IDs. Intermediate levels aggregate child totals automatically.'
  const parentHint = 'Bind stable Node ID and nonnegative Value columns. Leave Parent ID blank for top-level roots.'

  let {
    columns,
    allNodes = [],
    draft = $bindable(),
  }: {
    columns: readonly HierarchyColumn[]
    allNodes?: NonNullable<HierarchyPlot['allNodes']>
    draft: HierarchyOptions
  } = $props()

  const colLetters = $derived(columns.map(c => c.column))
  const pathMode = $derived(!!draft.pathSep && !draft.parent)
  const usedCols = $derived.by(() => {
    const used = new Set<string>()
    if (draft.id) used.add(draft.id)
    if (draft.parent) used.add(draft.parent)
    if (draft.value) used.add(draft.value)
    if (draft.label) used.add(draft.label)
    return used
  })

  const branchNodes = $derived(allNodes.filter(n => !n.leaf))
  const dupLabels = $derived(duplicateLabelCounts(branchNodes))

  function setMode(nextMode: 'parent' | 'path') {
    const next: HierarchyOptions = { ...draft }
    if (nextMode === 'path') {
      delete next.parent
      next.pathSep = draft.pathSep || '/'
    } else {
      delete next.pathSep
      if (!next.parent) {
        const candidate = colLetters.find(c => c !== next.id && c !== next.value && c !== next.label)
        if (candidate) next.parent = candidate
      }
    }
    draft = next
  }

  function setRole(role: 'id' | 'parent' | 'value' | 'label', value: string) {
    const next: HierarchyOptions = { ...draft }
    if (value) next[role] = value
    else delete next[role]
    if (role === 'parent' && value) {
      delete next.pathSep
    }
    draft = next
  }

  function setPathSep(value: string) {
    const next: HierarchyOptions = { ...draft }
    delete next.parent
    if (value) next.pathSep = value
    else delete next.pathSep
    draft = next
  }

  function setSort(value: string) {
    draft = { ...draft, sort: value || 'source' }
  }

  function setRootId(value: string) {
    const next: HierarchyOptions = { ...draft }
    if (value) next.rootId = value
    else delete next.rootId
    draft = next
  }

  function nodeOptionLabel(node: NonNullable<HierarchyPlot['allNodes']>[number]): string {
    const prefix = node.path.length > 1 ? '· '.repeat(Math.min(4, node.path.length - 1)) : ''
    const isDup = (dupLabels.get(node.label) ?? 0) > 1
    return `${prefix}${node.label}${isDup || node.label !== node.id ? ` (${node.id})` : ''}`
  }
</script>

<div class="hierarchy-fields">
  <div class="mode-switch" role="group" aria-label="Hierarchy structure mode">
    <Button variant="ghost" size="sm"
      aria-pressed={!pathMode}
      onclick={() => setMode('parent')}
    >Parent ID</Button>
    <Button variant="ghost" size="sm"
      aria-pressed={pathMode}
      onclick={() => setMode('path')}
    >Path separator</Button>
  </div>

  <p class="hint">
    <StableText text={pathMode ? pathHint : parentHint} reserve={[pathHint, parentHint]} />
  </p>

  <label class="role">
    {pathMode ? 'Path ID column' : 'Node ID'}
    <Select aria-label={pathMode ? 'Path ID column' : 'Node ID column'} value={draft.id ?? ''} onchange={e => setRole('id', e.currentTarget.value)}>
      <option value="">Choose column…</option>
      {#if draft.id && !colLetters.includes(draft.id)}
        <option value={draft.id} disabled>Outside range · {draft.id}</option>
      {/if}
      {#each columns as field (field.column)}
        <option value={field.column} disabled={draft.id !== field.column && usedCols.has(field.column)}>
          {field.column} · {field.name}
        </option>
      {/each}
    </Select>
  </label>

  {#if pathMode}
    <label class="role">
      Path separator
      <Input
        type="text"
        dir="ltr"
        aria-label="Path separator"
        maxlength={MAX_HIERARCHY_PATH_SEP_BYTES}
        placeholder="/"
        value={draft.pathSep ?? ''}
        oninput={e => setPathSep(e.currentTarget.value)}
      />
    </label>
  {:else}
    <label class="role">
      Parent ID (optional)
      <Select aria-label="Parent ID column" value={draft.parent ?? ''} onchange={e => setRole('parent', e.currentTarget.value)}>
        <option value="">None (flat roots)</option>
        {#if draft.parent && !colLetters.includes(draft.parent)}
          <option value={draft.parent} disabled>Outside range · {draft.parent}</option>
        {/if}
        {#each columns as field (field.column)}
          <option value={field.column} disabled={draft.parent !== field.column && usedCols.has(field.column)}>
            {field.column} · {field.name}
          </option>
        {/each}
      </Select>
    </label>
  {/if}

  <label class="role">
    Value
    <Select aria-label="Value column" value={draft.value ?? ''} onchange={e => setRole('value', e.currentTarget.value)}>
      <option value="">Choose column…</option>
      {#if draft.value && !colLetters.includes(draft.value)}
        <option value={draft.value} disabled>Outside range · {draft.value}</option>
      {/if}
      {#each columns as field (field.column)}
        <option value={field.column} disabled={draft.value !== field.column && usedCols.has(field.column)}>
          {field.column} · {field.name}
        </option>
      {/each}
    </Select>
  </label>

  <label class="role">
    Display label (optional)
    <Select aria-label="Display label column" value={draft.label ?? ''} onchange={e => setRole('label', e.currentTarget.value)}>
      <option value="">Use node ID</option>
      {#if draft.label && !colLetters.includes(draft.label)}
        <option value={draft.label} disabled>Outside range · {draft.label}</option>
      {/if}
      {#each columns as field (field.column)}
        <option value={field.column} disabled={draft.label !== field.column && usedCols.has(field.column)}>
          {field.column} · {field.name}
        </option>
      {/each}
    </Select>
  </label>

  <label class="role">
    Sibling sort
    <Select aria-label="Sibling sort" value={draft.sort || 'source'} onchange={e => setSort(e.currentTarget.value)}>
      <option value="source">Source</option>
      <option value="descending">Descending</option>
      <option value="ascending">Ascending</option>
    </Select>
  </label>

  <div class="drill-row">
    <label class="role">
      Drill root
      {#if branchNodes.length > 0}
        <Select aria-label="Drill root" value={draft.rootId ?? ''} onchange={e => setRootId(e.currentTarget.value)}>
          <option value="">All roots</option>
          {#if draft.rootId && !branchNodes.some(n => n.id === draft.rootId)}
            <option value={draft.rootId}>{draft.rootId}</option>
          {/if}
          {#each branchNodes as node (node.id)}
            <option value={node.id}>{nodeOptionLabel(node)}</option>
          {/each}
        </Select>
      {:else}
        <Input
          type="text"
          dir="auto"
          aria-label="Drill root"
          placeholder="All roots"
          value={draft.rootId ?? ''}
          oninput={e => setRootId(e.currentTarget.value)}
        />
      {/if}
    </label>
    <Button variant="ghost" size="sm" class="reset-root" disabled={!draft.rootId} onclick={() => setRootId('')}>Reset root</Button>
  </div>
</div>

<style>
  .hierarchy-fields { display: grid; gap: 10px; min-inline-size: 0; }
  .hint { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }
  .mode-switch { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .mode-switch :global(button) { min-block-size: var(--h-compact); padding: 4px 8px; font-size: var(--fs-12); border-radius: var(--r-chip); color: var(--muted); }
  .mode-switch :global(button[aria-pressed='true']) { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .mode-switch :global(button:focus-visible), .hierarchy-fields :global(.reset-root:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .role { display: grid; min-inline-size: 0; gap: 4px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  .role :global(select), .role :global(input) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .drill-row { display: grid; gap: 6px; min-inline-size: 0; }
  .hierarchy-fields :global(.reset-root) { justify-self: start; }
</style>

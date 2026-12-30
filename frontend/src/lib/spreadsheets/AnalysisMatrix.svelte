<script lang="ts">
  import { Button, Select } from '../ui'
  import { groupLabel, metricLabel, statusLabel, type AnalysisResult } from './analysis'
  import { matrixColumn, matrixPair, scatterPoints } from './analysisMatrix'

  let { result, onselect }: {
    result: AnalysisResult
    onselect: (index: number) => void
  } = $props()
  const visual = $derived(result.visual)
  const fields = $derived(visual?.fields ?? [])
  const rows = $derived(visual?.sourceRows ?? [])
  const columns = $derived(fields.map((_, i) => matrixColumn(visual?.values?.[i] ?? [], visual?.weights)))
  const correlation = $derived(result.spec.method === 'correlation')
  let view = $state('heatmap')
  const mode = $derived(!correlation && view === 'heatmap' ? 'scatter' : view)
  let metric = $state('pearson')
  const step = 50
  let page = $state.raw<{ data: AnalysisResult['visual']; start: number }>()
  const start = $derived(page && page.data === visual ? page.start : 0)

  type Column = ReturnType<typeof matrixColumn>
  function scatter(canvas: HTMLCanvasElement, axes: [Column, Column]) {
    function update([x, y]: [Column, Column]) {
      const ctx = canvas.getContext('2d')
      if (!ctx) return
      ctx.clearRect(0, 0, canvas.width, canvas.height)
      ctx.fillStyle = '#408ac4'
      ctx.globalAlpha = 0.8
      scatterPoints(x.positions, y.positions, (a, b) => ctx.fillRect(4 + 176 * a, 4 + 116 * (1 - b), 6, 6))
    }
    update(axes)
    return { update }
  }

  function range(c: Column) {
    if (c.min == null || c.max == null) return 'No data'
    if (c.min === c.max) return String(c.min)
    const [low, high] = [c.min, c.max].map(v => Number(v.toPrecision(4)))
    return low === high || !Number.isFinite(high - low) ? c.min + ' … ' + c.max : low + ' … ' + high
  }
</script>

{#if visual}
  <section aria-label="Analysis charts" lang="en" dir="ltr">
    <div class="controls">
      {#each ['heatmap', 'scatter', 'missingness'] as option}
        {#if correlation || option !== 'heatmap'}
          <Button variant="ghost" size="sm" aria-pressed={mode === option}
            onclick={() => view = option}>{option === 'heatmap' ? 'Heatmap' : option === 'scatter' ? 'Scatter matrix' : 'Missingness'}</Button>
        {/if}
      {/each}
      {#if mode === 'heatmap'}
        <Select aria-label="Correlation measure" bind:value={metric}>
          {#each ['pearson', 'spearman', 'kendall'] as key}
            <option value={key}>{metricLabel(key)}</option>
          {/each}
        </Select>
      {/if}
    </div>
    <p><strong><bdi>{visual.group?.length ? groupLabel(visual.group, result.spec.groups) : 'All rows'}</bdi></strong> · {rows.length} source rows</p>
    {#if mode === 'missingness'}
      <p>Shaded cells have no numeric value. {#if visual.weights}Missing counts include absent weights. Zero weights exclude otherwise complete rows.{/if}</p>
      {#if rows.length > step}
        <div class="controls">
          <span role="status">{start + 1}–{Math.min(rows.length, start + step)} of {rows.length}</span>
          <Button variant="ghost" size="sm" disabled={!start} onclick={() => page = { data: visual, start: start - step }}>Previous</Button>
          <Button variant="ghost" size="sm" disabled={start + step >= rows.length} onclick={() => page = { data: visual, start: start + step }}>Next</Button>
        </div>
      {/if}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (WebKit needs focus on the scroll region for keyboard navigation.) -->
      <div class="scroll" role="region" aria-label="Source values" tabindex="0">
        <table aria-label="Missingness by source row" data-selectable>
          <thead><tr><th scope="col">Row</th>
            {#if visual.weights}<th scope="col">Weight<br/>{result.spec.weight}</th>{/if}
            {#each fields as f, i}<th scope="col"><bdi>{f}</bdi><br/>{columns[i].missing} missing</th>{/each}
          </tr></thead>
          <tbody>{#each rows.slice(start, start + step) as row, j}
            {@const i = start + j}
            <tr><th scope="row">{row}</th>
              {#if visual.weights}<td class:absent={visual.weights[i] == null}>{visual.weights[i] ?? 'Missing'}</td>{/if}
              {#each fields as _, k}
                {@const value = visual.values?.[k]?.[i]}
                <td class:absent={value == null}>{value ?? 'Missing'}</td>
              {/each}
            </tr>
          {/each}</tbody>
        </table>
      </div>
    {:else}
      {#if mode === 'heatmap'}
        <p><span class="negative">−1</span> · 0 · <span class="positive">+1</span> · Diagonal shows included rows.</p>
      {:else}
        <p>Columns give X, rows give Y. Each point represents one included row. Diagonal bars show {visual.weights ? 'frequency' : 'counts'} over each field’s range.</p>
      {/if}
      {#if correlation}<p>Select a pair to inspect its included rows.</p>{/if}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (WebKit needs focus on the scroll region for keyboard navigation.) -->
      <div class="scroll" role="region" aria-label="Field comparisons" tabindex="0">
        <table aria-label={mode === 'heatmap' ? metricLabel(metric) + ' heatmap' : 'Scatter matrix'}>
          <thead><tr><th scope="col">{mode === 'scatter' ? 'Y / X' : 'Field'}</th>
            {#each fields as field}<th scope="col"><bdi>{field}</bdi></th>{/each}
          </tr></thead>
          <tbody>{#each fields as y, j}
            <tr><th scope="row"><bdi>{y}</bdi></th>
              {#each fields as x, i}
                {@const col = columns[i]}
                {#if i === j}
                  <td class="diagonal">
                    {#if mode === 'scatter' && col.bins.length}
                      {@const label = x + ' · ' + col.min + ' to ' + col.max + ' · Bin frequencies: ' + col.bins.join(', ')}
                      {@const peak = Math.max(...col.bins, 0)}
                      <div class="bins" role="img" aria-label={label} title={label}>
                        {#each col.bins as n}
                          <span style:height={(peak > 0 ? n / peak * 100 : 0) + '%'} title={String(n)}></span>
                        {/each}
                      </div>
                      <div>{range(col)}</div>
                    {/if}
                    n = {col.count}
                  </td>
                {:else}
                  {@const { pair, index } = matrixPair(visual, x, y, mode === 'scatter' ? 'pearson' : metric)}
                  {@const estimate = pair?.estimate}
                  {@const count = pair?.count ?? scatterPoints(col.positions, columns[j].positions)}
                  {@const detail = estimate == null ? statusLabel(pair?.status ?? 'Unavailable') : estimate.toFixed(3)}
                  {@const label = x + ' × ' + y + ' · ' + (mode === 'heatmap' ? metricLabel(metric) + ' ' + (estimate ?? detail) + ' · ' : '') + count + ' included rows'}
                  <td class="pair" class:positive={mode === 'heatmap' && estimate != null && estimate > 0}
                    class:negative={mode === 'heatmap' && estimate != null && estimate < 0}
                    style:--strength={Math.abs(estimate ?? 0) * 48 + '%'} title={label}>
                    {#snippet plot()}
                      {#if mode === 'heatmap'}{detail}
                      {:else if count}
                        <canvas width="190" height="130" use:scatter={[col, columns[j]]} aria-label={label}></canvas>
                        {count} rows
                      {:else}No pairs{/if}
                    {/snippet}
                    {#if correlation && index != null && count}
                      <Button variant="ghost" size="sm" aria-label={'Inspect ' + label} onclick={() => onselect(index)}>{@render plot()}</Button>
                    {:else}
                      {@render plot()}
                    {/if}
                  </td>
                {/if}
              {/each}
            </tr>
          {/each}</tbody>
        </table>
      </div>
    {/if}
  </section>
{/if}

<style>
  section { font-size: var(--fs-12); min-inline-size: 0; overflow-wrap: anywhere; margin-block-end: 12px; }
  .controls { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; margin-block-end: 6px; }
  .controls :global(button[aria-pressed=true]) { color: var(--accent); background: var(--selection); }
  .controls :global(select) { min-block-size: var(--h-compact); padding-block: 2px; padding-inline: 8px 26px; font-size: var(--fs-12); border-color: var(--bezel); }
  p { color: var(--muted); margin: 3px 0; }
  p span { padding: 1px 6px; border-radius: var(--r-link); color: var(--ink); }
  .scroll { overflow: auto; max-block-size: 44vh; margin-block-start: 6px; border: 1px solid var(--line); border-radius: var(--r-control); scroll-padding-block-start: 36px; scroll-padding-inline-start: 60px; }
  table { font: inherit; color: var(--ink); border-spacing: 0; min-inline-size: 100%; font-variant-numeric: tabular-nums; white-space: nowrap; }
  th, td { padding: 5px 8px; text-align: center; border: 1px solid var(--paper); }
  th { background: var(--chrome); position: sticky; z-index: var(--z-sticky); }
  thead th { top: 0; }
  th:first-child { inset-inline-start: 0; }
  thead th:first-child { z-index: var(--z-dock); }
  .diagonal { background: var(--surface); }
  .pair { padding: 0; min-inline-size: 74px; background: var(--paper); }
  .pair :global(button) { display: block; inline-size: 100%; border-radius: 0; font: inherit; color: inherit; padding: 6px; cursor: pointer; }
  .scroll:focus-visible { border-color: var(--accent); }
  section :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .pair :global(button:focus-visible) { background: color-mix(in srgb, var(--accent-solid) 20%, transparent); color: var(--ink); text-decoration: underline; }
  .negative, .absent {
    /* ui-ignore color -- Fixed orange pole of the diverging correlation scale. */
    background: color-mix(in srgb, #e47731 var(--strength, 48%), var(--paper));
  }
  .positive {
    /* ui-ignore color -- Fixed blue pole of the diverging correlation scale. */
    background: color-mix(in srgb, #368ecb var(--strength, 48%), var(--paper));
  }
  canvas { display: block; inline-size: 95px; block-size: 65px; margin: 0 auto; }
  .bins { display: flex; align-items: end; justify-content: center; gap: 2px; block-size: 52px; min-inline-size: 95px; }
  .bins span { background: var(--accent); flex: 1; max-inline-size: 18px; }
</style>

<script module lang="ts">
  import type { DistributionOptions } from '../../../bindings/edzet/internal/spreadsheets/models'

  export function distributionDraft(saved?: DistributionOptions | null) {
    return {
      rule: saved?.edges?.length ? 'edges' : saved?.width ? 'fixed' : saved?.binning || 'width',
      bins: saved?.bins ? String(saved.bins) : '', width: saved?.width ? String(saved.width) : '',
      edges: saved?.edges?.join(', ') ?? '', underflow: String(saved?.underflow ?? ''), overflow: String(saved?.overflow ?? ''),
      quartiles: saved?.quartiles || 'inclusive', outliers: !saved?.hideOutliers,
      mean: !!saved?.showMean, line: !!saved?.meanLine,
    }
  }
  type Draft = ReturnType<typeof distributionDraft>
  type Prepared = { options?: DistributionOptions; problem?: string }

  // Keep incomplete edits as text. Browser number inputs can turn an invalid
  // nonempty cutoff into an empty value and inadvertently request auto bins.
  function decimal(text: string) {
    const raw = text.trim()
    if (!/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(raw)) return NaN
    const value = Number(raw)
    if (!value && /[1-9]/.test(raw.split(/e/i)[0])) return NaN
    return value
  }

  export function prepareDistribution(type: string, draft: Draft, columns: number): Prepared {
    if (type === 'box') {
      if (columns > 32) return { problem: 'Choose up to 32 value columns for a box chart.' }
      return { options: { quartiles: draft.quartiles, hideOutliers: !draft.outliers || undefined,
        showMean: draft.mean || undefined, meanLine: draft.line || undefined } }
    }
    if (type !== 'histogram' && type !== 'pareto') return {}
    if (columns !== 1) return { problem: 'Choose one numeric column, such as B1:B20.' }
    if (draft.rule === 'edges') {
      const edges = draft.edges.split(',', 100).map(decimal)
      if (edges.length > 99 || edges.some((x, i) => !Number.isFinite(x) || (i > 0 && x <= edges[i - 1]))) {
        return { problem: 'Enter 1–99 increasing cut points separated by commas.' }
      }
      return { options: { edges } }
    }
    const options: DistributionOptions = {}
    if (draft.rule === 'fixed') {
      const width = decimal(draft.width)
      if (!Number.isFinite(width) || width <= 0) return { problem: 'Enter a finite bin width greater than zero.' }
      options.width = width
    } else {
      options.binning = draft.rule
      if (draft.bins.trim()) {
        const count = decimal(draft.bins)
        if (!Number.isInteger(count) || count < 1 || count > 100) return { problem: 'Choose 1–100 whole bins or leave the count blank.' }
        options.bins = count
      }
    }
    for (const key of ['underflow', 'overflow'] as const) {
      if (!draft[key].trim()) continue
      const cutoff = decimal(draft[key])
      if (!Number.isFinite(cutoff)) return { problem: 'Enter a finite ' + key + ' cutoff or leave it blank.' }
      options[key] = cutoff
    }
    if (options.underflow != null && options.overflow != null && options.underflow >= options.overflow) {
      return { problem: 'Underflow must be less than overflow.' }
    }
    return { options }
  }
</script>

<script lang="ts">
  import { Checkbox, Input, Select } from '../ui'
  let { type, draft = $bindable() }: { type: string; draft: Draft } = $props()
</script>

<div class="settings">
  {#if type === 'box'}
    <label>Quartiles
      <Select aria-label="Quartiles" bind:value={draft.quartiles}>
        <option value="inclusive">Inclusive median</option>
        <option value="exclusive">Exclusive median</option>
      </Select>
    </label>
    <p>For odd sample sizes, {draft.quartiles === 'inclusive' ? 'include the median in both halves' : 'omit the median from both halves'}. Whiskers stop at the last observations within 1.5 × IQR of the box.</p>
    <label class="check"><Checkbox bind:checked={draft.outliers} /> Show outliers</label>
    <label class="check"><Checkbox checked={draft.mean || draft.line} disabled={draft.line} onchange={e => draft.mean = e.currentTarget.checked} /> Show mean markers</label>
    <label class="check"><Checkbox bind:checked={draft.line} /> Connect means</label>
  {:else}
    <label>Binning
      <Select aria-label="Binning" bind:value={draft.rule}>
        <option value="width">Equal width</option>
        <option value="frequency">Equal frequency</option>
        <option value="fixed">Fixed width</option>
        <option value="edges">Cut points</option>
      </Select>
    </label>
    {#if draft.rule === 'edges'}
      <label>Cut points <Input dir="ltr" bind:value={draft.edges} placeholder="0, 5, 10" /></label>
      <p>Use commas between increasing values. A value equal to a cut point belongs to the lower bin.</p>
    {:else}
      {#if draft.rule === 'fixed'}
        <label>Bin width <Input dir="ltr" inputmode="decimal" bind:value={draft.width} placeholder="Positive number" /></label>
      {:else}
        <label>Bin count <Input dir="ltr" inputmode="numeric" bind:value={draft.bins} placeholder="Automatic" /></label>
        {#if draft.rule === 'frequency'}<p>Tied values stay together, so there may be fewer bins.</p>{/if}
      {/if}
      <div class="pair">
        <label>Underflow ≤ <Input aria-label="Underflow" dir="ltr" inputmode="decimal" bind:value={draft.underflow} placeholder="None" /></label>
        <label>Overflow &gt; <Input aria-label="Overflow" dir="ltr" inputmode="decimal" bind:value={draft.overflow} placeholder="None" /></label>
      </div>
      <p>Bins include their upper edge. Each cutoff adds a separate bin.</p>
    {/if}
    {#if type === 'pareto'}<p>Bins are ranked by count. Ties keep interval order. The line shows cumulative share.</p>{/if}
  {/if}
</div>

<style>
  .settings, label, .pair { display: grid; gap: 9px; min-inline-size: 0; }
  .settings { font-size: var(--fs-12); }
  label { gap: 5px; color: var(--muted); font-weight: 500; }
  .settings :global(input:not([type="checkbox"])), .settings :global(select) { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  p { margin: 0; line-height: 1.4; color: var(--muted); }
  .check { display: flex; align-items: center; color: inherit; }
</style>

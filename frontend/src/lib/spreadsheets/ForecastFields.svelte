<script lang="ts">
  import { Button, Input, Select } from '../ui'
  import type { Snippet } from 'svelte'
  import { forecastDuplicates, forecastGaps, forecastGrains, forecastModels, type AnalysisSpec } from './analysis'

  let { values = $bindable(), forecast = $bindable(), options }: {
    values: AnalysisSpec['values']
    forecast: NonNullable<AnalysisSpec['forecast']>
    options: Snippet<[current?: string]>
  } = $props()

  const timeField = $derived(values?.[0] ?? '')
  const outcomeField = $derived(values?.[1] ?? '')

  function setTime(next: string) {
    values = outcomeField ? [next, outcomeField] : [next]
  }

  function setOutcome(next: string) {
    values = [timeField, next]
  }

  function swapFields() {
    if (timeField && outcomeField) values = [outcomeField, timeField]
  }
</script>

<label>Time
  <Select aria-label="Time" value={timeField} onchange={e => setTime(e.currentTarget.value)}>
    <option value="" disabled>Choose a time field…</option>{@render options(timeField)}
  </Select>
</label>
<label>Outcome
  <Select aria-label="Outcome" value={outcomeField} disabled={!timeField} onchange={e => setOutcome(e.currentTarget.value)}>
    <option value="" disabled>Choose an outcome field…</option>{@render options(outcomeField)}
  </Select>
</label>
{#if timeField && outcomeField}
  <Button variant="ghost" size="sm" class="forecast-swap" onclick={swapFields}>Swap time/outcome</Button>
{/if}

<label>Model
  <Select aria-label="Forecast model" bind:value={forecast.model}>
    {#each Object.entries(forecastModels) as [key, name]}<option value={key}>{name}</option>{/each}
  </Select>
</label>

{#if forecast.model === 'seasonalNaive'}
  <label>Season length
    <Input dir="ltr" type="number" min="2" max="50000" step="1" aria-label="Season length" bind:value={forecast.season} />
  </label>
{:else if forecast.model === 'smoothing'}
  <label>Alpha (0–1]
    <Input dir="ltr" type="number" min="0.01" max="1" step="any" aria-label="Smoothing alpha" bind:value={forecast.alpha} />
  </label>
{:else if forecast.model === 'arima'}
  <div class="triple">
    <label>p (AR)
      <Select aria-label="ARIMA p" bind:value={forecast.p}>
        <option value={0}>0</option>
        <option value={1}>1</option>
      </Select>
    </label>
    <label>d (Diff)
      <Select aria-label="ARIMA d" bind:value={forecast.d}>
        <option value={0}>0</option>
        <option value={1}>1</option>
      </Select>
    </label>
    <label>q (MA)
      <Select aria-label="ARIMA q" bind:value={forecast.q}>
        <option value={0}>0</option>
        <option value={1}>1</option>
      </Select>
    </label>
  </div>
{/if}

<label>Grain
  <Select aria-label="Grain" bind:value={forecast.grain}>
    {#each Object.entries(forecastGrains) as [key, name]}<option value={key}>{name}</option>{/each}
  </Select>
</label>

<div class="pair">
  <label>Duplicates
    <Select aria-label="Duplicates" bind:value={forecast.duplicates}>
      {#each Object.entries(forecastDuplicates) as [key, name]}<option value={key}>{name}</option>{/each}
    </Select>
  </label>
  <label>Gaps
    <Select aria-label="Gaps" bind:value={forecast.gaps}>
      {#each Object.entries(forecastGaps) as [key, name]}<option value={key}>{name}</option>{/each}
    </Select>
  </label>
</div>

<div class="pair">
  <label>Horizon
    <Input dir="ltr" type="number" min="1" max="365" step="1" aria-label="Horizon" bind:value={forecast.horizon} />
  </label>
  <label>Origins
    <Input dir="ltr" type="number" min="1" max="512" step="1" aria-label="Origins" bind:value={forecast.origins} />
  </label>
</div>

<div class="pair">
  <label>Step
    <Input dir="ltr" type="number" min="1" max="100000" step="1" aria-label="Step" bind:value={forecast.step} />
  </label>
  <label>Residual lags
    <Input dir="ltr" type="number" min="1" max="256" step="1" aria-label="Residual lags" bind:value={forecast.lags} />
  </label>
</div>

<p>Timestamps must ascend in worksheet order and align to exact UTC {forecast.grain === 'week' ? 'Monday week' : forecast.grain} boundaries. Empty outcomes are skipped; text, boolean or error outcomes fail the run.</p>
{#if forecast.gaps === 'carry'}
  <p>Carry forward fills internal gaps with the last known value for training and residuals. Leading gaps fail, and carried targets are skipped in held-out scoring for both models.</p>
{/if}
<p>Each expanding validation window refits the model and a last-value naïve baseline on held-out observations. Choose settings before validation; reusing these scores for model selection requires separate test data.</p>
{#if forecast.model === 'arima'}
  <p>ARIMA uses bounded conditional least squares with zero initial innovations and orders in 0 or 1. No automatic order selection.</p>
{/if}

<style>
  label { display: grid; gap: 5px; min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); }
  p { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }
  label :global(input), label :global(select) { inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control); border-color: var(--bezel); }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; align-items: end; }
  .triple { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; align-items: end; }
  :global(.forecast-swap) { justify-self: start; }
  :global(.forecast-swap:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
</style>

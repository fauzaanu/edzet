<script lang="ts">
  import { Button, Slider } from '../ui'
  import { reasons, type ChartData } from './chart'
  import type { MarketPlot } from './chartMarket'
  import { chartCellRef } from './chartSource'

  let { data, market, palette, label, ondrill }: {
    data: ChartData; market: MarketPlot; palette: readonly string[]; label: string
    ondrill?: (ref: string) => void
  } = $props()

  const profile = $derived(market.profile)
  const volume = $derived(market.fields.some(f => f.role === 'volume'))
  const opening = $derived(market.fields.some(f => f.role === 'open'))
  const count = $derived(market.rows.length)
  const left = 73, right = 412, top = 22, bottom = 170, base = 248
  let requested = $state(0)
  const index = $derived(Math.min(requested, count - 1))
  let magnified = $state(false)
  const zoom = $derived(count > 40 && magnified)
  const start = $derived(zoom ? Math.min(count - 20, Math.max(0, index - 10)) : 0)
  const visible = $derived(zoom ? market.rows.slice(start, start + 20) : market.rows)
  const band = $derived((right - left) / visible.length)
  const half = $derived(Math.min(12, band * 0.33))
  const x = (i: number) => left + (i - start + 0.5) * band
  // Split an overflowing difference in half without losing narrow ranges.
  const divisor = $derived(Number.isFinite(profile.max - profile.min) ? 1 : 2)
  const span = $derived(profile.max / divisor - profile.min / divisor)
  const y = (n: number) => span === 0 ? (top + bottom) / 2 :
    bottom - (bottom - top) * ((n / divisor - profile.min / divisor) / span)
  const ticks = $derived.by(() => {
    const { min, max } = profile
    const mid = min + span * (divisor / 2)
    return [...new Set([min, mid, max])]
  })
  const short = (n: number) => String(n).length > 9 ? n.toExponential(2) : String(n)
  const tiedTicks = $derived(new Set(ticks.map(n => Number(short(n)))).size !== ticks.length)
  const height = (n: number) => profile.maxVolume ? 44 * (n / profile.maxVolume) : 0
  const edge = $derived(volume ? base : bottom)
  const category = $derived(data.categoryGaps?.[index])
  const gapName = (gap: string) => reasons[gap as keyof typeof reasons] ?? gap
</script>

<div class="market" dir="ltr">
  <svg viewBox="0 0 420 {edge + 12}" role="img" aria-label={label}>
    <desc>{profile.count} complete observations and {profile.missing} gaps in source order.</desc>
    <text x={left} y="11">Price</text>
    <text x={right} y="11" text-anchor="end">Observations {start + 1}–{start + visible.length}</text>
    {#each ticks as tick}
      <path d="M{left} {y(tick)}H{right}" stroke="currentColor" opacity=".18" />
      <text x={left-6} y={y(tick)+3} text-anchor="end">{tiedTicks ? tick === profile.min ? 'Low' : tick === profile.max ? 'High' : 'Mid' : short(tick)}<title>{tick}</title></text>
    {/each}
    {#if volume}
      <text x={left} y="193">Volume</text>
      {#each profile.maxVolume ? [0, profile.maxVolume] : [0] as tick}
        <path d="M{left} {base-height(tick)}H{right}" stroke="currentColor" opacity=".18" />
        <text x={left-6} y={base-height(tick)+3} text-anchor="end">{short(tick)}<title>{tick}</title></text>
      {/each}
    {/if}
    <path d="M{x(index)} {top}V{edge}" stroke="currentColor" stroke-dasharray="3 3" opacity=".55" />
    {#each visible as row, offset}
      {@const i = start + offset}
      {@const cx = x(i)}
      {#if row}
        {@const color = palette[row.open == null || row.open === row.close ? 0 : row.close > row.open ? 2 : 3]}
        <g stroke={color} stroke-width={Math.min(1.7, band * .6)} fill="none">
          <title>{data.labels[i]} · {market.fields.map(f => f.role + ' ' + row[f.role]).join(' · ')}</title>
          <path d="M{cx} {y(row.high)}V{y(row.low)}" />
          {#if market.candles && row.open != null}
            {@const size = Math.abs(y(row.open) - y(row.close))}
            {#if size}
              <rect x={cx-half} y={y(Math.max(row.open,row.close))} width={2*half} height={size}
                fill={row.close > row.open ? 'var(--paper)' : color} />
            {:else}
              <path d="M{cx-half} {y(row.close)}h{2*half}" />
            {/if}
          {:else}
            {#if row.open != null}<path d="M{cx-half} {y(row.open)}h{half}" />{/if}
            <path d="M{cx} {y(row.close)}h{half}" />
          {/if}
          {#if row.volume != null}
            <rect x={cx-half} y={base-height(row.volume)} width={2*half} height={height(row.volume)} stroke="none" fill={palette[0]} />
          {/if}
        </g>
      {:else}
        <path d="M{cx} {bottom-6}v6" stroke="currentColor" stroke-dasharray="2 2">
          <title>{data.labels[i]} · Incomplete observation</title>
        </path>
      {/if}
    {/each}
  </svg>
  <p>{market.candles ? 'Hollow if up, filled if down' : opening ? 'Open left, close right' : 'Close right'} · {profile.count} complete · {profile.missing} {profile.missing === 1 ? 'gap' : 'gaps'}</p>
  {#if tiedTicks}<p>Low {profile.min} · High {profile.max}</p>{/if}
  {#if count > 40}
    <Button variant="plain" aria-pressed={zoom} onclick={() => magnified = !magnified}>
      {zoom ? 'Show all observations' : 'Zoom to 20 observations'}
    </Button>
  {/if}
  {#if count > 1}
    <Slider aria-label="Market observation" aria-valuetext={index+1 + ' · ' + data.labels[index]}
      min="0" max={count-1} value={index} oninput={e => requested = e.currentTarget.valueAsNumber} />
  {/if}
  <div data-selectable>
    <strong>{index+1} / {count} · <bdi>{data.labels[index]}</bdi></strong>
    {#if !market.rows[index]} · Incomplete observation{/if}
    <div class="values">
      {#if data.categoryColumn}
        {@render value('Label', data.categoryColumn, category ? gapName(category) : data.labels[index])}
      {/if}
      {#each market.fields as field}
        {@const gap = field.series.gaps[index]}
        {@render value(field.role, field.series.column, gap ? gapName(gap) : String(field.series.values[index]))}
      {/each}
    </div>
  </div>
</div>

{#snippet value(role: string, column: string, text: string)}
  {@const ref = chartCellRef(data, column, index)}
  <div>
    <span>{role}</span>
    {#if ondrill}
      <Button variant="plain" aria-label={'Go to ' + ref} onclick={() => ondrill?.(ref)}>{ref}</Button>
    {:else}
      {ref}
    {/if}
    <bdi>{text}</bdi>
  </div>
{/snippet}

<style>
  .market { font-size: var(--fs-12); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
  svg { display: block; width: 100%; font: var(--fs-10) var(--ui-font); fill: currentColor; }
  p { color: var(--muted); margin: 4px 0; }
  .market :global(input) { display: block; padding: 0; margin: 6px 0; width: 100%; accent-color: var(--accent); }
  .values { margin-block-start: 4px; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr)); gap: 3px 8px; }
  span { color: var(--muted); text-transform: capitalize; }
  .market :global(button) { font: inherit; color: var(--accent); padding: 0 2px; min-block-size: 0; }
  .market :global(button:hover), .market :global(button:focus-visible) { text-decoration: underline; }
  @media print { .market :global(input) { display: none; } }
</style>

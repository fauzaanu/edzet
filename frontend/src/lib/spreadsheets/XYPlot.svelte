<script lang="ts">
  import { xyPath, type XYPlot } from './chartXY'

  let { plot, label, primaryTitle, secondaryTitle }: {
    plot: XYPlot; label: string; primaryTitle?: string; secondaryTitle?: string
  } = $props()

  function ratio(value: number, { min, max }: XYPlot['xAxis']) {
    const unit = Math.max(-min, max)
    return (value / unit - min / unit) / (max / unit - min / unit)
  }
  const x = (v: number) => 72 + 312 * ratio(v, plot.xAxis)
  const y = (v: number) => 194 - 172 * ratio(v, plot.yAxis)
  const tick = (v: number) => String(v).length > 7 ? v.toExponential(1) : String(v)
</script>

<div class="axes">
  <span>Y · <bdi>{primaryTitle || plot.layers[0]?.y.name}</bdi></span>
  <span>X · <bdi>{secondaryTitle || plot.layers[0]?.x.name}</bdi></span>
</div>
<svg viewBox="0 0 420 240" role="img" aria-label={label}>
  <desc>{plot.summary}</desc>
  {#each plot.xAxis.ticks as t, i (i)}
    <line x1={x(t)} x2={x(t)} y1="22" y2="194" stroke={t ? 'var(--line)' : 'var(--muted)'} />
    <text x={x(t)} y="222" text-anchor="middle">{tick(t)}</text>
  {/each}
  {#each plot.yAxis.ticks as t, i (i)}
    <line x1="72" x2="384" y1={y(t)} y2={y(t)} stroke={t ? 'var(--line)' : 'var(--muted)'} />
    <text x="54" y={y(t) + 4} text-anchor="end">{tick(t)}</text>
  {/each}
  {#each plot.layers as layer (layer.y.column)}
    {@const shape = xyPath(layer, x, y, plot.maxSize)}
    {#if shape.line}<path d={shape.line} stroke={layer.color} stroke-width="2" stroke-linejoin="round" fill="none" />{/if}
    {#if shape.markers}<path d={shape.markers} fill={layer.color} fill-opacity={layer.size ? 0.72 : 1} />{/if}
  {/each}
</svg>
<ul>
  {#each plot.layers as layer (layer.y.column)}
    <li><span style:background={layer.color}></span>
      <bdi>{layer.y.name}</bdi> · Y {layer.y.column} · X {layer.x.column}
      {#if layer.size} · Size {layer.size.column}{/if}
      {#if layer.style.mark && layer.style.mark !== 'points'} · {layer.style.mark}{/if}
    </li>
  {/each}
</ul>

<style>
  .axes { display: flex; justify-content: space-between; gap: 10px; font-weight: 600; }
  .axes span + span { text-align: end; }
  svg { inline-size: 100%; block-size: auto; }
  text { fill: var(--muted); font-size: var(--fs-11); font-family: var(--ui-font); }
  ul { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 0; padding: 0; list-style: none; max-block-size: 7rem; overflow: auto; }
  li span { display: inline-block; inline-size: 10px; block-size: 10px; border-radius: var(--r-mark); margin-inline-end: 4px; }
  @media print { ul { max-block-size: none; overflow: visible; } }
</style>

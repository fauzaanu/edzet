<script lang="ts">
  import PaperThumbnail from '../components/PaperThumbnail.svelte'
  import { columnName } from './refs'

  /**
   * A miniature grid showing the top-left cells of a sheet, in the same frame
   * as every other Home thumbnail. Formula cells show a quiet bar, since the
   * thumbnail does not calculate.
   */
  let { rows, rtl = false, ratio = '4 / 3', framed = true }: {
    /** Cell text, row by row; every row has the same length. */
    rows: string[][]
    /** Column A on the right. */
    rtl?: boolean
    ratio?: string
    /** False when the caller already supplies the frame. */
    framed?: boolean
  } = $props()

  const columns = $derived(rows[0]?.length ?? 0)
  const numeric = (value: string) => /^[-+]?[\d,]*\.?\d+%?$/.test(value.trim())
</script>

{#snippet grid()}
  <div class="mini-grid" dir={rtl ? 'rtl' : 'ltr'} style:--cols={columns}>
    <span class="corner"></span>
    {#each { length: columns }, col}<span class="mini-head">{columnName(col)}</span>{/each}
    {#each rows as row, r (r)}
      <span class="mini-head">{r + 1}</span>
      {#each row as value, col (col)}
        {#if value.startsWith('=')}
          <span class="mini-cell"><span class="computed"></span></span>
        {:else}
          <span class="mini-cell" class:number={numeric(value)} class:label={r === 0}>{value}</span>
        {/if}
      {/each}
    {/each}
  </div>
{/snippet}

{#if framed}<PaperThumbnail {ratio}>{@render grid()}</PaperThumbnail>{:else}{@render grid()}{/if}

<style>
  .mini-grid {
    display: grid;
    grid-template-columns: 1.6em repeat(var(--cols), minmax(0, 1fr));
    grid-auto-rows: minmax(0, 1fr);
    place-self: stretch;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: hidden;
    font-size: calc(var(--fs-14) / 2);
    line-height: 1.2;
    color: color-mix(in srgb, var(--ink) 62%, var(--paper));
    -webkit-mask-image: linear-gradient(to bottom, #000 78%, transparent);
    mask-image: linear-gradient(to bottom, #000 78%, transparent);
    pointer-events: none;
    user-select: none;
  }
  .mini-grid > span {
    display: flex;
    align-items: center;
    min-inline-size: 0;
    overflow: hidden;
    border-inline-end: 1px solid var(--line);
    border-block-end: 1px solid var(--line);
  }
  .mini-head, .corner {
    justify-content: center;
    color: var(--quiet);
    font-size: var(--fs-inline-code);
    font-variant-numeric: tabular-nums;
    background: color-mix(in srgb, var(--ink) 3%, var(--paper));
  }
  .mini-grid > .mini-cell { display: block; align-content: center; padding-inline: .5em; text-align: start; white-space: nowrap; }
  /* Each cell's text finds its own direction, while borders follow the sheet's. */
  .mini-grid > .mini-cell { unicode-bidi: plaintext; }
  .mini-grid > .mini-cell.number { text-align: end; font-variant-numeric: tabular-nums; }
  .mini-grid > .mini-cell.label { color: var(--ink); font-weight: 600; }
  .computed {
    display: block;
    inline-size: 55%;
    block-size: .5em;
    margin-inline-start: auto;
    border-radius: var(--r-mark);
    background: color-mix(in srgb, var(--ink) 14%, var(--paper));
  }
</style>

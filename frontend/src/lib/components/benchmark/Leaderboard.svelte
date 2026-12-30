<script lang="ts">
  import { Button } from '../../ui'
  import { ArrowDown, ExternalLink } from '@lucide/svelte'
  import { Browser } from '../../core/runtime'
  import type { ModelScorecard } from '../../api/benchmark'
  import type { HarnessId } from '../../ai/providers'
  import {
    FENVARU_URL, defaultSort, formatLatency, targetDisplay, formatScore, formatSpeed, sortScorecards,
    type BenchmarkSuite, type SortKey,
  } from '../../benchmark/helpers'
  import ProviderIcon from '../ProviderIcon.svelte'

  let { scorecards, suite, hideArena = false, oninspect }: {
    scorecards: ModelScorecard[]
    /** The one benchmark this table shows; its columns never mix with another suite's. */
    suite: BenchmarkSuite
    /** Hides per-model arena numbers while blind pairs are still unvoted. */
    hideArena?: boolean
    oninspect: (targetKey: string) => void
  } = $props()

  type Column = { key: SortKey; label: string; title: string; get?: (card: ModelScorecard) => number | null | undefined }
  const SUITE_COLUMNS: Record<BenchmarkSuite, Column[]> = {
    fenvaru: [
      { key: 'overall', label: 'Overall', title: 'Mean of the measured FENVARU scores', get: card => card.overallScore },
      { key: 'mt', label: 'MT', title: 'Translation, chrF++', get: card => card.mtScore },
      { key: 'classification', label: 'Class', title: 'Classification, weighted F1', get: card => card.classificationScore },
      { key: 'ner', label: 'NER', title: 'Named entities, F1', get: card => card.nerScore },
      { key: 'qa', label: 'QA', title: 'Question answering, token F1', get: card => card.qaScore },
      { key: 'thaana', label: 'Thaana', title: 'Thaana hygiene, %', get: card => card.thaanaHygiene },
    ],
    ocr: [
      { key: 'ocr', label: 'Char Acc', title: 'Character accuracy (100 − CER)', get: card => card.ocrScore },
      { key: 'ocrNorm', label: 'Normalized', title: 'Character accuracy ignoring dotted letters and punctuation style', get: card => card.ocrNormScore },
      { key: 'ocrWord', label: 'Word Acc', title: 'Word accuracy (100 − WER)', get: card => card.ocrWordScore },
      { key: 'thaana', label: 'Thaana', title: 'Thaana hygiene, %', get: card => card.thaanaHygiene },
    ],
    writing: [
      { key: 'arena', label: 'Arena', title: 'Blind A/B Elo and wins-losses-ties' },
      { key: 'writingHygiene', label: 'Thaana', title: 'Thaana hygiene of the writing answers, %', get: card => card.writingHygiene },
    ],
  }
  const LATENCY: Column = { key: 'latency', label: 'Latency', title: 'Average latency per item' }

  const columns = $derived([...SUITE_COLUMNS[suite], LATENCY])
  const arenaVoted = $derived(!hideArena && scorecards.some(card => card.arenaVotes > 0))
  let picked = $state<SortKey | null>(null)
  const sort = $derived(picked && columns.some(column => column.key === picked) ? picked : defaultSort(suite, arenaVoted))
  const rows = $derived(sortScorecards(scorecards, sort))
  const lead = $derived(columns[0].key)
</script>

{#if !rows.length}
  <p class="empty">No scores yet.</p>
{:else}
  <div class="scroll">
    <table>
      <thead>
        <tr>
          <th scope="col" class="num">#</th>
          <th scope="col">Model</th>
          {#each columns as column (column.key)}
            <th scope="col" class="num" aria-sort={sort === column.key ? (column.key === 'latency' ? 'ascending' : 'descending') : 'none'}>
              <Button variant="plain" class={['sort', sort === column.key && 'on']} title={'Sort by ' + column.title}
                onclick={() => { picked = column.key }}>
                {column.label}{#if sort === column.key}<ArrowDown size={12} strokeWidth={2} aria-hidden="true" />{/if}
              </Button>
            </th>
          {/each}
          <th scope="col" class="num" title="Characters per second">Speed</th>
          <th scope="col" class="num" title="Failed items, left out of scores">Failed</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as card, index (card.targetKey)}
          {@const shown = targetDisplay(card.target)}
          <tr>
            <td class="num rank">{index + 1}</td>
            <th scope="row">
              <Button variant="plain" class="model" title="Inspect this model's answers" onclick={() => oninspect(card.targetKey)}>
                <ProviderIcon provider={card.target.harness as HarnessId} size={15} />
                <span class="label">{shown.name}</span>
                {#if shown.level}<span class="effort" title="Thinking level">{shown.level}</span>{/if}
              </Button>
            </th>
            {#each columns as column (column.key)}
              {#if column.key === 'arena'}
                <td class="num">
                  {#if hideArena}<span class="quiet" title="Shown after the blind votes">hidden</span>
                  {:else if card.arenaVotes}{Math.round(card.arenaElo)} <small>{card.arenaWins}-{card.arenaLosses}-{card.arenaTies}</small>
                  {:else}–{/if}
                </td>
              {:else if column.key === 'latency'}
                <td class="num">{formatLatency(card.avgLatencyMs)}</td>
              {:else}
                <td class="num" class:lead={column.key === lead}>{formatScore(column.get?.(card))}</td>
              {/if}
            {/each}
            <td class="num">{formatSpeed(card.avgCharsPerSec)}</td>
            <td class="num">{#if card.failedItems}<span class="failed" title={`${card.failedItems} of ${card.totalItems} items failed`}>{card.failedItems}</span>{:else}–{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}
{#if suite === 'fenvaru'}
  <p class="credit">
    <strong>FENVARU by Mohamed Jailam</strong>
    <span>Datasets &amp; methodology by Mohamed Jailam (FENVARU); scoring ported to Go in Edzet.</span>
    <Button variant="plain" class="link" title="Open FENVARU on GitHub" onclick={() => void Browser.OpenURL(FENVARU_URL).catch(() => undefined)}>
      github.com/muhammedjailam/fenvaru<ExternalLink size={12} strokeWidth={1.75} aria-hidden="true" />
    </Button>
  </p>
{/if}

<style>
  .empty { color: var(--muted); font-size: var(--fs-13); padding: 24px 0; }
  .scroll { overflow-x: auto; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  table { inline-size: 100%; border-collapse: collapse; font-size: var(--fs-13); font-variant-numeric: tabular-nums; }
  th, td { padding: 6px 10px; text-align: start; border-block-end: 1px solid var(--line); white-space: nowrap; }
  thead th { color: var(--muted); font-weight: 500; font-size: var(--fs-12); }
  tbody tr:last-child > * { border-block-end: 0; }
  tbody tr:hover { background: var(--hover); }
  .num { text-align: end; }
  .rank { color: var(--quiet); }
  th :global(.sort) { display: inline-flex; gap: 2px; align-items: center; min-block-size: 0; padding: 2px 4px; border: 0; background: none; color: inherit; font: inherit; }
  th :global(.sort.on) { color: var(--ink); }
  th :global(.model) { display: inline-flex; align-items: center; gap: 6px; min-block-size: 0; padding: 2px 4px; border: 0; background: none; font-weight: 500; max-inline-size: 260px; }
  th :global(.sort:hover), th :global(.model:hover) { background: var(--hover); }
  .label { overflow: hidden; text-overflow: ellipsis; }
  .effort { color: var(--muted); font-size: var(--fs-11); padding: 0 5px; border-radius: var(--r-chip); background: var(--pill); }
  .lead { font-weight: 600; }
  .credit { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; margin: 10px 0 0; padding: 8px 12px; border-radius: var(--r-card); background: var(--pill); font-size: var(--fs-12); color: var(--muted); }
  .credit strong { color: var(--ink); font-weight: 600; }
  .credit :global(.link) { display: inline-flex; align-items: center; gap: 3px; min-block-size: 0; padding: 0; border: 0; background: none; color: var(--accent, var(--ink)); font: inherit; text-decoration: underline; }
  small, .quiet { color: var(--quiet); font-size: var(--fs-11); }
  .failed { color: var(--danger); padding: 0 6px; border-radius: var(--r-chip); background: var(--danger-tint); }
</style>

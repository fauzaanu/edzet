<script lang="ts">
  import { Button, Select } from '../../ui'
  import { Eye, EyeOff } from '@lucide/svelte'
  import type { Item, ItemResult, Target } from '../../api/benchmark'
  import type { HarnessId } from '../../ai/providers'
  import { formatLatency, targetDisplay, formatScore, hygieneSummary } from '../../benchmark/helpers'
  import ProviderIcon from '../ProviderIcon.svelte'

  let { items, results, targets, blind, allowed, target = $bindable('') }: {
    items: Item[]
    results: ItemResult[]
    targets: Target[]
    /** Unvoted arena pairs remain, so writing answers stay unattributed until revealed. */
    blind: boolean
    /** Tasks of the active benchmark suite; results and filters outside it never show. */
    allowed?: readonly string[]
    target?: string
  } = $props()

  let task = $state('')
  let reveal = $state(false)
  const hidden = $derived(blind && !reveal)

  const keyOf = (t: Target) => `${t.harness}|${t.model}|${t.effort}`
  const byKey = $derived(new Map(targets.map(t => [keyOf(t), t])))
  const itemById = $derived(new Map(items.map(item => [item.id, item])))
  const allTasks = [ { id: 'mt', label: 'MT' }, { id: 'classification', label: 'Classification' },
    { id: 'ner', label: 'NER' }, { id: 'qa', label: 'QA' }, { id: 'ocr', label: 'OCR' }, { id: 'writing', label: 'Writing' },
  ]
  const inSuite = (id: string) => !allowed || allowed.includes(id)
  const suiteTasks = $derived(allTasks.filter(option => inSuite(option.id)))
  const tasks = $derived(suiteTasks.length > 1 ? [{ id: '', label: 'All' }, ...suiteTasks] : [])
  const suiteResults = $derived(results.filter(result => inSuite(result.task)))
  $effect(() => { if (task && !inSuite(task)) task = '' })
  const shown = $derived(suiteResults.filter(result =>
    (!task || result.task === task) &&
    (!target || result.targetKey === target) &&
    // While blind, filtering by model must not single out writing answers.
    !(hidden && target && result.task === 'writing')).slice(0, 300))
  const total = $derived(suiteResults.filter(r => (!task || r.task === task) && (!target || r.targetKey === target)).length)

  function gold(item: Item | undefined): string {
    if (!item) return ''
    if (item.reference) return item.reference
    if (item.label) return item.label
    if (item.tokens?.length) return item.tokens.map(token => token.label === 'O' ? token.token : `${token.token}/${token.label}`).join(' ')
    return ''
  }
  function prompt(item: Item | undefined): string {
    if (!item) return ''
    return [item.context, item.question, item.input].filter(Boolean).join('\n\n')
  }
</script>

<div class="inspect">
  <div class="filters">
    {#if tasks.length}
    <div class="chips" role="group" aria-label="Task">
      {#each tasks as option (option.id)}
        <Button variant="ghost" size="sm" aria-pressed={task === option.id} onclick={() => { task = option.id }}>{option.label}</Button>
      {/each}
    </div>
    {/if}
    <Select label="Model" bind:value={target}>
      <option value="">All models</option>
      {#each targets as t (keyOf(t))}<option value={keyOf(t)}>{t.harnessLabel} · {targetDisplay(t).name}{targetDisplay(t).level ? ' · ' + targetDisplay(t).level : ''}</option>{/each}
    </Select>
    {#if blind}
      <Button variant="ghost" size="sm" aria-pressed={reveal} title="Writing answers stay anonymous until every blind pair is voted"
        onclick={() => { reveal = !reveal }}>
        {#if reveal}<EyeOff size={14} strokeWidth={1.75} />Hide writers{:else}<Eye size={14} strokeWidth={1.75} />Reveal writers{/if}
      </Button>
    {/if}
  </div>
  <p class="count">{shown.length < total ? `Showing ${shown.length} of ${total}` : `${total} answers`}</p>
  {#each shown as result (result.targetKey + result.itemId)}
    {@const item = itemById.get(result.itemId)}
    {@const t = byKey.get(result.targetKey)}
    {@const anonymous = hidden && result.task === 'writing'}
    <article class="result" class:failed={!!result.error}>
      <header>
        {#if anonymous}<span class="who quiet">Hidden writer</span>
        {:else if t}<span class="who"><ProviderIcon provider={t.harness as HarnessId} size={14} />{targetDisplay(t).name}{#if targetDisplay(t).level}<small>{targetDisplay(t).level}</small>{/if}</span>{/if}
        <span class="task">{result.task}</span>
        <span class="title" dir="auto">{item?.title ?? result.itemId}</span>
        {#if result.task === 'ocr' && item?.difficulty}<span class="badge">{item.difficulty}</span>{/if}
        {#if result.error}<span class="badge bad">Failed</span>
        {:else if result.task !== 'writing'}<span class="badge" title="Item score, 0–100">{formatScore(result.score)}</span>{/if}
        <span class="quiet">{formatLatency(result.latencyMs)}</span>
      </header>
      {#if result.task === 'ocr'}
        {#if item?.imageDataUrl}
          <div class="ocr-image"><img src={item.imageDataUrl} alt={'Test image: ' + (item.title ?? result.itemId)} /></div>
        {:else}<p class="quiet">Custom image deleted</p>{/if}
        {#if item?.reference}<div class="block"><span class="cap">Ground truth</span><p class="dv" dir="auto">{item.reference}</p></div>{/if}
        {#if result.error}<p class="error" role="note">{result.error}</p>
        {:else}
          <div class="block"><span class="cap">Model transcription</span><p class="dv" dir="auto">{result.output}</p></div>
          <div class="metrics">
            <span class="badge" title="Character accuracy, 100 − CER">Char Acc {formatScore(result.score)}</span>
            <span class="badge" title="Ignores dotted letters and punctuation style">Normalized {formatScore(result.ocrNormScore ?? 0)}</span>
            <span class="badge" title="Word accuracy, 100 − WER">Word Acc {formatScore(result.ocrWordScore ?? 0)}</span>
            {#if result.thaana}<span class="badge" title={hygieneSummary(result.thaana)}>Thaana Hygiene {formatScore(result.thaana.hygieneScore)}</span>{/if}
          </div>
        {/if}
      {:else}
      {#if prompt(item)}<div class="block"><span class="cap">Prompt</span><p class="dv" dir="auto">{prompt(item)}</p></div>{/if}
      {#if gold(item)}<div class="block"><span class="cap">Reference</span><p class="dv" dir="auto">{gold(item)}</p></div>{/if}
      {#if result.error}<p class="error" role="note">{result.error}</p>
      {:else}<div class="block"><span class="cap">Answer</span><p class="dv" dir="auto">{result.output}</p></div>{/if}
      {#if result.thaana}<p class="quiet">{hygieneSummary(result.thaana)}</p>{/if}
      {/if}
    </article>
  {:else}
    <p class="empty">No answers match.</p>
  {/each}
</div>

<style>
  .inspect { display: grid; gap: 10px; }
  .filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .chips { display: flex; flex-wrap: wrap; gap: 2px; }
  .filters :global(select) { block-size: var(--h-compact); max-inline-size: 320px; font-size: var(--fs-13); }
  .count, .quiet, .empty { color: var(--muted); font-size: var(--fs-12); }
  .result { display: grid; gap: 8px; padding: 12px 14px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); min-inline-size: 0; }
  .result.failed { opacity: .85; }
  .result header { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; font-size: var(--fs-12); }
  .who { display: inline-flex; align-items: center; gap: 5px; font-weight: 600; }
  .who small { color: var(--muted); font-weight: 400; }
  .task { color: var(--muted); text-transform: uppercase; font-size: var(--fs-11); letter-spacing: .04em; }
  .title { flex: 1; min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .badge { padding: 0 6px; border-radius: var(--r-chip); background: var(--pill); font-variant-numeric: tabular-nums; }
  .badge.bad { color: var(--danger); background: var(--danger-tint); }
  .block { display: grid; gap: 2px; }
  .cap { color: var(--quiet); font-size: var(--fs-11); }
  .dv { font-family: var(--writing-font); line-height: 1.75; white-space: pre-wrap; overflow-wrap: anywhere; max-block-size: 240px; overflow: auto; }
  .error { font-size: var(--fs-12); }
  .ocr-image { display: flex; justify-content: center; padding: 8px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--control-white); }
  .ocr-image img { display: block; max-inline-size: 100%; max-block-size: 360px; object-fit: contain; background: var(--control-white); }
  .metrics { display: flex; flex-wrap: wrap; gap: 6px; font-size: var(--fs-12); }
</style>

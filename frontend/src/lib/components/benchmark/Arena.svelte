<script lang="ts">
  import { ChevronLeft, ChevronRight } from '@lucide/svelte'
  import type { ArenaPair } from '../../api/benchmark'
  import { arenaProgress, isVoted, nextUnvoted } from '../../benchmark/helpers'

  let { pairs, busy = false, onvote }: {
    pairs: ArenaPair[]
    busy?: boolean
    onvote: (pairId: string, winner: string) => void
  } = $props()

  let index = $state(-1)
  $effect(() => {
    if (index < 0 || index >= pairs.length) index = Math.max(0, nextUnvoted(pairs))
  })
  const pair = $derived(pairs[index])
  const progress = $derived(arenaProgress(pairs))

  const votes = [
    { id: 'a', label: 'A is better', key: '1' },
    { id: 'b', label: 'B is better', key: '2' },
    { id: 'tie', label: 'Tie', key: '3' },
    { id: 'both_bad', label: 'Both bad', key: '4' },
  ]
  const voteLabel = (vote: string) => votes.find(item => item.id === vote)?.label ?? ''

  function vote(id: string) {
    if (!pair || isVoted(pair) || busy) return
    onvote(pair.pairId, id)
  }

  function keys(event: KeyboardEvent) {
    if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey || event.isComposing) return
    const target = event.target as HTMLElement | null
    if (target?.closest('input, textarea, select, [contenteditable="true"]')) return
    const match = votes.find(item => item.key === event.key)
    if (match && pair && !isVoted(pair)) { event.preventDefault(); vote(match.id) }
  }
</script>

<svelte:window onkeydown={keys} />

{#if pairs.length === 0}
  <p class="empty">The blind arena needs open-writing answers from at least two models.</p>
{:else if pair}
  {@const voted = isVoted(pair)}
  <div class="arena">
    <header class="bar">
      <span class="progress">Voted {progress.voted} / {progress.total} pairs</span>
      <div class="nav">
        <button class="ghost icon sm" type="button" aria-label="Previous pair" title="Previous pair"
          disabled={index <= 0} onclick={() => { index-- }}><ChevronLeft size={15} /></button>
        <span class="pos">{index + 1} / {pairs.length}</span>
        <button class="ghost icon sm" type="button" aria-label="Next pair" title="Next pair"
          disabled={index >= pairs.length - 1} onclick={() => { index++ }}><ChevronRight size={15} /></button>
      </div>
    </header>
    <div class="prompt">
      <div class="prompt-head">
        <strong dir="auto">{pair.promptTitle}</strong>
        {#if pair.register}<span class="register" dir="auto">{pair.register}</span>{/if}
      </div>
      <p class="dv" dir="auto">{pair.promptText}</p>
    </div>
    <div class="sides">
      {#each [{ side: 'A', text: pair.sideAText, label: pair.sideALabel, win: 'a' }, { side: 'B', text: pair.sideBText, label: pair.sideBLabel, win: 'b' }] as card (card.side)}
        <article class="side" class:won={voted && pair.vote === card.win}>
          <header>
            <span>Response {card.side}</span>
            {#if voted && card.label}<span class="reveal">{card.label}</span>{/if}
          </header>
          <div class="text dv" dir="auto">{card.text}</div>
        </article>
      {/each}
    </div>
    {#if voted}
      <div class="done">
        <span>Your vote: {voteLabel(pair.vote)}</span>
        {#if nextUnvoted(pairs, index) >= 0}
          <button class="primary sm" type="button" onclick={() => { index = nextUnvoted(pairs, index) }}>Next pair</button>
        {:else}<span class="quiet">All pairs voted</span>{/if}
      </div>
    {:else}
      <div class="votes">
        {#each votes as item (item.id)}
          <button class="secondary" type="button" disabled={busy} title={`${item.label} (${item.key})`} onclick={() => vote(item.id)}>
            {item.label}<kbd>{item.key}</kbd>
          </button>
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .empty { color: var(--muted); font-size: var(--fs-13); padding: 24px 0; }
  .arena { display: grid; gap: 12px; }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .progress, .pos, .quiet { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .nav { display: flex; align-items: center; gap: 4px; }
  .prompt { display: grid; gap: 6px; padding: 12px 14px; border-radius: var(--r-card); background: var(--surface); }
  .prompt-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .register { font-size: var(--fs-12); padding: 1px 8px; border-radius: 999px; background: var(--pill); font-family: var(--writing-font); }
  .dv { font-family: var(--writing-font); line-height: 1.8; white-space: pre-wrap; overflow-wrap: anywhere; }
  .sides { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  @container bench (max-width: 700px) { .sides { grid-template-columns: minmax(0, 1fr); } }
  .side { display: grid; grid-template-rows: auto 1fr; min-inline-size: 0; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .side.won { box-shadow: 0 0 0 1.5px var(--accent); }
  .side header { display: flex; justify-content: space-between; gap: 8px; padding: 8px 14px; border-block-end: 1px solid var(--line); color: var(--muted); font-size: var(--fs-12); }
  .reveal { color: var(--ink); font-weight: 600; }
  .text { padding: 12px 14px; max-block-size: 52vh; overflow: auto; font-size: var(--fs-15); }
  .votes { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
  @container bench (max-width: 560px) { .votes { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .votes button { gap: 8px; background: var(--surface); }
  kbd { color: var(--quiet); font-size: var(--fs-11); }
  .done { display: flex; align-items: center; gap: 12px; font-size: var(--fs-13); }
</style>

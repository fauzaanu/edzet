<script lang="ts">
  import { Check, ChevronRight, LoaderCircle, Wrench, X } from '@lucide/svelte'
  import MCPActivity from './MCPActivity.svelte'
  import { summarizeToolGroup, type CallActivity } from './toolActivity'

  /** A burst of tool calls as one row, collapsed until asked for. */
  let { calls }: { calls: CallActivity[] } = $props()

  const summary = $derived(summarizeToolGroup(calls))

  const id = $props.id()
  let open = $state(false)
</script>

<div class="group" class:open>
  <button type="button" class="pill-row" aria-expanded={open} aria-controls={id}
    title="{open ? 'Hide' : 'Show'} {summary.label}" onclick={() => open = !open}>
    <Wrench size={14} strokeWidth={1.8} aria-hidden="true" />
    <span class="label">{summary.label}</span>
    <span class="detail" dir="auto">{summary.detail}</span>
    {#if summary.status === 'Running'}
      <span class="status running"><LoaderCircle size={11} strokeWidth={2.4} class="spin" aria-hidden="true" />Running</span>
    {:else if summary.status === 'Failed'}
      <span class="status failed"><X size={11} strokeWidth={2.6} aria-hidden="true" />{summary.failedCount < summary.count
        ? `${summary.failedCount} failed` : 'Failed'}</span>
    {:else}
      <span class="status done"><Check size={11} strokeWidth={2.8} aria-hidden="true" />Done</span>
    {/if}
    <span class="chevron" aria-hidden="true"><ChevronRight size={12} strokeWidth={2} /></span>
  </button>
  <div {id} class="calls" hidden={!open}>
    {#if open}
      {#each calls as call}<MCPActivity {call} />{/each}
    {/if}
  </div>
</div>

<style>
  .group { display: grid; justify-items: start; gap: 4px; inline-size: fit-content; max-inline-size: 100%; min-inline-size: 0; }
  .group.open { inline-size: min(100%, 560px); }
  .pill-row {
    max-inline-size: 100%;
    min-inline-size: 0;
    min-block-size: 28px;
    justify-content: flex-start;
    gap: 7px;
    padding: 0 6px 0 9px;
    border-radius: 8px;
    background: var(--surface);
    color: var(--muted);
    transition: background-color 120ms var(--ease);
  }
  .pill-row:hover { background: var(--hover); color: var(--ink); }
  .label { flex: none; color: var(--ink); font-size: 12px; font-weight: 500; }
  .detail {
    min-inline-size: 0;
    max-inline-size: 22rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: 12px;
    unicode-bidi: plaintext;
  }
  .status {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    block-size: 18px;
    padding-inline: 5px 6px;
    margin-inline-start: 4px;
    border-radius: 5px;
    font-size: 11px;
    font-weight: 500;
  }
  .status.running { background: var(--accent-tint); color: var(--accent); }
  .status.done { background: var(--success-tint); color: var(--success); }
  .status.failed { background: var(--danger-tint); color: var(--danger); }
  .chevron { display: inline-flex; flex: none; color: var(--quiet); transition: transform 160ms var(--ease); }
  .open > .pill-row .chevron { transform: rotate(90deg); }
  .status :global(.spin) { animation: group-spin .8s linear infinite; }
  .calls {
    display: grid;
    justify-items: start;
    gap: 4px;
    justify-self: stretch;
    min-inline-size: 0;
    margin-inline-start: 15px;
    padding-inline-start: 8px;
    border-inline-start: 1px solid var(--line);
  }
  .calls[hidden] { display: none; }
  .calls > :global(*) { max-inline-size: 100%; }
  @keyframes group-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status :global(.spin) { animation: none; }
    .chevron, .pill-row { transition: none; }
  }
</style>

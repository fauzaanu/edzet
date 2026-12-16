<script lang="ts">
  import { Check, CircleAlert, Activity } from '@lucide/svelte'
  import type { LiveAction } from './liveAction'

  let { label, status }: { label: string; status: LiveAction['status'] } = $props()
</script>

<div class="tool-action" class:failed={status === 'Failed'} role="status">
  {#if status === 'Running'}<Activity size={14} aria-hidden="true" />
  {:else if status === 'Failed'}<CircleAlert size={14} aria-hidden="true" />
  {:else}<Check size={14} aria-hidden="true" />{/if}
  <span>{label}</span>
  <small>{status}</small>
</div>

<style>
  .tool-action {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 5px 10px;
    font-size: var(--fs-12);
    white-space: nowrap;
    pointer-events: none;
    user-select: none;
    flex: none;
    max-inline-size: 100%;
    justify-content: center;
    border-block-start: 1px solid var(--line);
    background: var(--surface);
  }
  span { overflow: hidden; text-overflow: ellipsis; }
  small { color: var(--muted); font-size: var(--fs-11); }
  .failed small { color: light-dark(#aa311a, #ff9f90); }
  .tool-action :global(svg) { flex: none; }
  @media print { .tool-action { display: none; } }
</style>

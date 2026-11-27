<script lang="ts">
  import type { Activity } from '../stores/assistant.svelte'
  let { call }: { call: Extract<Activity, { kind: 'mcp' }> } = $props()

  function format(value: string) {
    try { return JSON.stringify(JSON.parse(value), null, 2) }
    catch { return value }
  }
</script>

<div class="call">
  <div class="heading">
    <code dir="ltr">{call.toolName}</code>
    <span class:failed={call.status === 'Failed'} class:running={call.status === 'Running'}>
      {call.status}
    </span>
  </div>
  {#if call.arguments}<pre dir="ltr">{format(call.arguments)}</pre>{/if}
</div>

<style>
  .call { min-inline-size: 0; border-radius: 8px; padding: 6px 8px; background: var(--surface); font-size: 11px; }
  .heading { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 3px; }
  code { overflow-wrap: anywhere; }
  span { background: var(--pill); border-radius: 6px; padding: 1px 6px; color: var(--muted); }
  span.failed { color: var(--danger); }
  span.running { color: var(--accent); }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; max-block-size: 8rem; overflow: auto; margin: 4px 0 0; }
</style>

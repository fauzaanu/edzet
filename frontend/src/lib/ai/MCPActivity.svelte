<script lang="ts">
  import type { Activity } from '../stores/chat.svelte'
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
      {call.status === 'Running' ? 'ހިނގަނީ' : call.status === 'Done' ? 'ނިމިއްޖެ' : 'ފެއިލްވި'}
    </span>
  </div>
  {#if call.arguments}<pre dir="ltr">{format(call.arguments)}</pre>{/if}
</div>

<style>
  .call { border: 1px solid var(--line); border-radius: 8px; padding: 8px; background: var(--paper); font-size: .8rem; }
  .heading { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 3px; }
  code { overflow-wrap: anywhere; }
  span { border: 1px solid var(--line); border-radius: 10px; padding-inline: 5px; color: var(--muted); }
  span.failed { color: var(--danger); }
  span.running { color: var(--accent); }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; max-block-size: 8rem; overflow: auto; margin: 4px 0 0; }
</style>

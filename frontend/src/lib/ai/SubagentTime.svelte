<script lang="ts">
  import type { Subagent } from '../api/chat'
  import { isLive } from '../chat/subagentState'

  let { task }: { task: Subagent } = $props()
  let now = $state(Date.now())
  const start = $derived(Date.parse(task.startedAt || task.createdAt))
  const end = $derived(isLive(task) ? now : Date.parse(task.finishedAt ?? ''))
  const seconds = $derived(Math.max(0, Math.floor((end - start) / 1000)))

  $effect(() => {
    if (!isLive(task)) return
    now = Date.now()
    const timer = setInterval(() => { now = Date.now() }, 1000)
    return () => clearInterval(timer)
  })
</script>

{#if Number.isFinite(seconds)}
  <time datetime={'PT' + seconds + 'S'}>{seconds >= 60 ? Math.floor(seconds / 60) + 'm ' : ''}{seconds % 60}s</time>
{/if}

<style>
  time { color: var(--quiet); font-size: var(--fs-11); font-variant-numeric: tabular-nums; white-space: nowrap; }
</style>

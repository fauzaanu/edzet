<script lang="ts">
  import { Button } from '../ui'
  import { Check, ChevronRight, CircleX, LoaderCircle, Wrench } from '@lucide/svelte'
  import MCPActivity from './MCPActivity.svelte'
  import { actionLabel, summarizeToolGroup, type CallActivity } from './toolActivity'

  let { calls, divider = false }: { calls: CallActivity[]; divider?: boolean } = $props()
  const summary = $derived(summarizeToolGroup(calls))
  const id = $props.id()
  let open = $state(false)
  let selected = $state<number>()
  const current = $derived(selected === undefined ? undefined : calls[selected])
  const label = $derived(`${summary.count} tool call${summary.count === 1 ? '' : 's'}`)
  const labels = $derived(open ? calls.map(actionLabel) : [])
  let flow = $state<HTMLDivElement>()
  let connectors = $state('')

  // Read flex positions after layout. A wrap returns to the start of the next line.
  $effect(() => {
    const node = flow
    if (!node || !labels.length) return
    const steps = Array.from(node.querySelectorAll('button'))
    function draw() {
      const paths: string[] = []
      for (let i = 1; i < steps.length; i++) {
        const prev = steps[i - 1], next = steps[i]
        const x = prev.offsetLeft + prev.offsetWidth + 2
        const y = prev.offsetTop + prev.offsetHeight / 2
        const end = next.offsetTop + next.offsetHeight / 2
        if (Math.abs(end - y) < 2) paths.push(`M${x} ${y}h10m-3 -3l3 3-3 3`)
        else {
          const r = Math.max(1, (end - y) / 4)
          paths.push(`M${x} ${y}h3a${r} ${r} 0 0 1 0 ${2 * r}H${r + 1}a${r} ${r} 0 0 0 0 ${2 * r}H13m-3 -3l3 3-3 3`)
        }
      }
      connectors = paths.join(' ')
    }
    const observer = new ResizeObserver(draw)
    observer.observe(node)
    for (const step of steps) observer.observe(step)
    return () => observer.disconnect()
  })

  function showFailure() {
    const index = current ? summary.failed.indexOf(current) : -1
    if (index === 0 && summary.failed.length === 1) selected = undefined
    else selected = calls.indexOf(summary.failed[(index + 1) % summary.failed.length])
    open = true
  }
</script>

<div class="controls" class:divider>
  <Button class="tools" aria-expanded={open} aria-controls={id}
    title="{open ? 'Hide' : 'Show'} {label}" aria-label="{label}{summary.running ? ', ' + summary.running + ' running' : ''}"
    onclick={() => { open = !open; selected = undefined }}>
    <Wrench size={14} aria-hidden="true" /><span class="badge">{summary.count}</span>
    {#if summary.running}<LoaderCircle size={13} class="spin" aria-hidden="true" />{/if}
    <ChevronRight class="chevron" size={12} aria-hidden="true" />
  </Button>
  {#if summary.failed.length}
    <Button class="failure" aria-controls={id} aria-pressed={current?.status === 'Failed'}
      title="Inspect {summary.failed.length} failed {summary.failed.length === 1 ? 'call' : 'calls'}"
      aria-label="Inspect {summary.failed.length} failed {summary.failed.length === 1 ? 'call' : 'calls'}" onclick={showFailure}>
      <CircleX size={13} aria-hidden="true" /><span class="badge">{summary.failed.length}</span>
    </Button>
  {/if}
</div>
<div {id} class="calls" hidden={!open}>
  {#if open}
    <div class="flow" bind:this={flow}>
      {#each calls as call, index}
        {@const label = labels[index]}
        <Button class={['step', { failed: call.status === 'Failed', running: call.status === 'Running' }]}
          title="{label} · {call.toolName} · {call.status}" aria-label="{index + 1} of {calls.length} · {label} · {call.status}"
          aria-expanded={index === selected} onclick={() => selected = index === selected ? undefined : index}>
          {#if call.status === 'Running'}<LoaderCircle class="spin" size={13} aria-hidden="true" />
          {:else if call.status === 'Failed'}<CircleX size={13} aria-hidden="true" />
          {:else}<Check size={13} aria-hidden="true" />{/if}
          <bdi dir="auto">{label}</bdi>
        </Button>
      {/each}
      <svg aria-hidden="true"><path d={connectors} /></svg>
    </div>
    {#if current}
      {#key selected}<MCPActivity call={current} />{/key}
    {/if}
  {/if}
</div>

<style>
  .controls { display: flex; align-items: center; flex-wrap: nowrap; min-inline-size: 0; gap: 2px; }
  .divider::before { content: ''; block-size: 13px; inline-size: 1px; margin-inline: 4px 6px; background: var(--bezel); }
  .controls > :global(button), .flow > :global(button) {
    min-block-size: 26px;
    gap: 4px;
    padding: 2px 5px;
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    border: 0;
    border-radius: var(--r-chip);
  }
  .badge { min-inline-size: 17px; padding-inline: 4px; line-height: 17px; font-size: var(--fs-11); font-weight: 600; color: var(--ink); background: var(--pressed); border-radius: var(--r-option); }
  .controls :global(.failure), .flow :global(.failed) { color: var(--danger); }
  .controls :global(.failure .badge), .flow :global(.failed), .controls :global(.failure[aria-pressed=true]) { background: var(--danger-tint); color: var(--danger); }
  .controls :global(.tools) :global(.chevron) { color: var(--quiet); }
  .controls :global(.tools[aria-expanded=true]) :global(.chevron) { transform: rotate(90deg); }
  .calls { flex: 1 0 100%; min-inline-size: 0; order: 2; container-type: inline-size; }
  .flow { position: relative; display: flex; flex-wrap: wrap; gap: 8px 0; padding-block: 5px; padding-inline: 16px 0; }
  .flow > svg { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; fill: none; stroke: var(--quiet); stroke-linecap: round; stroke-linejoin: round; opacity: .75; }
  .flow :global(.step) { flex: none; min-inline-size: 0; max-inline-size: calc(100% - 17px); min-block-size: 24px; padding: 2px 4px; margin-inline-end: 17px; font-weight: 400; }
  .flow :global(.step:last-of-type) { margin-inline-end: 0; max-inline-size: 100%; }
  .flow :global(.step bdi) { overflow: hidden; text-overflow: ellipsis; }
  .flow :global(.step[aria-expanded=true]) { background: var(--selection); color: var(--accent); }
  .flow :global(.failed[aria-expanded=true]) { background: color-mix(in srgb, var(--danger) 19%, transparent); color: var(--danger); }
  .flow :global(.running) { color: var(--ink); font-weight: 500; }
  .controls > :global(button) :global(.spin), .flow > :global(button) :global(.spin) { color: var(--ai-teal); animation: activity-spin 1s linear infinite; }
  @keyframes activity-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .controls > :global(button) :global(.spin), .flow > :global(button) :global(.spin) { animation: none; } }
  @container (max-width: 340px) {
    .flow :global(.step) { font-size: var(--fs-11-5); gap: 3px; padding-inline: 2px; margin-inline-end: 15px; }
  }
</style>

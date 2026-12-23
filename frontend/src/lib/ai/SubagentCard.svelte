<script lang="ts">
  import { ArrowRight, Ban, Check, ChevronRight, CircleX, Clock, Loader, Workflow } from '@lucide/svelte'
  import type { Subagent } from '../api/chat'
  import { subagentCard, type SubagentStatusIcon } from '../chat/subagentState'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'
  import SubagentTime from './SubagentTime.svelte'

  let { tasks }: { tasks: Subagent[] } = $props()
  const statusIcons: Record<SubagentStatusIcon, typeof Check> = { clock: Clock, loader: Loader, check: Check, 'circle-x': CircleX, ban: Ban }
  const grouped = $derived(tasks.length > 1)
  const totals = $derived.by(() => {
    const counts = new Map<SubagentStatusIcon, { label: string; count: number }>()
    for (const task of tasks) {
      const { statusIcon, statusLabel } = subagentCard(task)
      const entry = counts.get(statusIcon)
      if (entry) entry.count++
      else counts.set(statusIcon, { label: statusLabel, count: 1 })
    }
    return counts
  })
  let open = $state(true)
  const id = $props.id()
</script>

<div class="agents">
  {#if grouped}
    <button type="button" class="heading" aria-expanded={open} aria-controls={id} onclick={() => open = !open}>
      <Workflow size={14} aria-hidden="true" />{tasks.length} sub-agents
      {#if !open}
        {#each totals as [icon, total]}
          {@const Icon = statusIcons[icon]}
          <span class="status" class:danger={icon === 'circle-x'} class:live={icon === 'loader'}
            title={total.label} aria-label="{total.count} {total.label}" role="img">
            <Icon size={12} aria-hidden="true" />{total.count}
          </span>
        {/each}
      {/if}
      <ChevronRight size={12} aria-hidden="true" />
    </button>
  {/if}
  <div {id} class:grouped hidden={grouped && !open}>
    {#each tasks as task (task.taskId)}
      {@const card = subagentCard(task)}
      {@const StatusIcon = statusIcons[card.statusIcon]}
      {@const model = modelLabel(card.harness, card.model)}
      <div class="branch">
        <button type="button" class="subagent" data-subagent={card.taskId}
          title="{card.title} · {card.roleLabel} · {model}" aria-label="Open sub-agent {card.title} · {model} · {card.statusLabel}"
          onclick={() => chatThreads.inspect(card.taskId)}>
          <ProviderIcon provider={card.harness} size={16} />
          {#if !grouped}<span class="kind">Sub-agent</span>{/if}
          <span class="title" dir="auto">{card.title}</span>
          <SubagentTime {task} />
          <span class="status {card.tone}" class:live={card.statusIcon === 'loader'}>
            <StatusIcon size={12} strokeWidth={2.2} aria-hidden="true" />{card.statusLabel}
          </span>
          <ArrowRight size={14} aria-hidden="true" />
        </button>
      </div>
    {/each}
  </div>
</div>

<style>
  button { gap: 6px; padding: 2px 4px; background: transparent; font-size: 12px; color: var(--muted); }
  .heading { flex-wrap: wrap; justify-content: start; min-block-size: 26px; padding-inline-start: 0; }
  .heading[aria-expanded=true] :global(svg:last-child) { transform: rotate(90deg); }
  .grouped { margin-inline-start: 7px; }
  .grouped .branch { position: relative; padding-inline-start: 16px; }
  .grouped .branch::before, .grouped .branch:not(:last-child)::after {
    content: ''; position: absolute; left: 0; top: 0; border-left: 1px solid var(--bezel);
  }
  .grouped .branch::before { width: 12px; height: 16px; border-bottom: 1px solid var(--bezel); border-bottom-left-radius: 7px; }
  .grouped .branch:not(:last-child)::after { top: 14px; bottom: 0; }
  .subagent { inline-size: 100%; justify-content: start; min-block-size: 32px; }
  .title { min-inline-size: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; text-align: start; font-size: 12.5px; color: var(--ink); }
  .kind { font-size: 11px; }
  .status { display: inline-flex; gap: 4px; align-items: center; font-size: 11.5px; }
  .status.danger { color: var(--danger); }
  .status.live :global(svg) { color: var(--ai-teal); animation: task-spin 1.1s linear infinite; }
  @keyframes task-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status.live :global(svg) { animation: none; }
  }
</style>

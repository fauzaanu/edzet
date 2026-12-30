<script lang="ts">
  import { Button } from '../ui'
  import { ArrowRight, Ban, Check, ChevronRight, CircleX, Clock, Loader, Square, Workflow } from '@lucide/svelte'
  import type { Subagent } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { subagentCard, type SubagentStatusIcon } from '../chat/subagentState'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'
  import SubagentTime from './SubagentTime.svelte'

  let { tasks }: { tasks: Subagent[] } = $props()
  const statusIcons: Record<SubagentStatusIcon, typeof Check> = { clock: Clock, loader: Loader, check: Check, 'circle-x': CircleX, ban: Ban }
  const grouped = $derived(tasks.length > 1)
  const liveTasks = $derived(tasks.filter(task => subagentCard(task).canCancel))
  const allCancelling = $derived(liveTasks.length > 0 && liveTasks.every(task => chatThreads.isCancellingSubagent(task)))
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
  let cancelError = $state('')
  const id = $props.id()

  async function cancelOne(taskId: string) {
    cancelError = ''
    try {
      await chatThreads.cancelSubagent(taskId)
    } catch (cause) {
      cancelError = errorMessage(cause)
    }
  }

  async function cancelAll() {
    const parentThreadId = tasks[0]?.parentThreadId
    if (!parentThreadId || allCancelling) return
    cancelError = ''
    try {
      await chatThreads.cancelAllSubagents(parentThreadId)
    } catch (cause) {
      cancelError = errorMessage(cause)
    }
  }
</script>

<div class="agents">
  {#if grouped}
    <div class="agents-head">
      <Button class="heading" aria-expanded={open} aria-controls={id} onclick={() => open = !open}>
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
      </Button>
      {#if liveTasks.length > 1}
        <Button class="cancel-all" disabled={allCancelling}
          title={allCancelling ? 'Cancelling running sub-agents…' : 'Cancel all running sub-agents'}
          aria-label={allCancelling ? 'Cancelling running sub-agents' : 'Cancel all running sub-agents'}
          onclick={() => void cancelAll()}>
          <Square size={9} fill="currentColor" aria-hidden="true" />{allCancelling ? 'Cancelling…' : 'Cancel all'}
        </Button>
      {/if}
    </div>
  {/if}
  <div {id} class:grouped class:has-cancel={liveTasks.length > 0} hidden={grouped && !open}>
    {#each tasks as task (task.taskId)}
      {@const card = subagentCard(task)}
      {@const cancelling = chatThreads.isCancellingSubagent(task)}
      {@const StatusIcon = statusIcons[card.statusIcon]}
      {@const model = modelLabel(card.harness, card.model)}
      <div class="branch">
        <Button class="subagent" data-subagent={card.taskId}
          title="{card.title} · {card.roleLabel} · {model}" aria-label="Open sub-agent {card.title} · {model} · {cancelling ? 'Cancelling' : card.statusLabel}"
          onclick={() => chatThreads.inspect(card.taskId)}>
          <ProviderIcon provider={card.harness} size={16} />
          {#if !grouped}<span class="kind">Sub-agent</span>{/if}
          <span class="title" dir="auto">{card.title}</span>
          <SubagentTime {task} />
          <span class="status {card.tone}" class:live={card.statusIcon === 'loader' || cancelling}>
            {#if cancelling}
              <Loader size={12} strokeWidth={2.2} aria-hidden="true" />Cancelling…
            {:else}
              <StatusIcon size={12} strokeWidth={2.2} aria-hidden="true" />{card.statusLabel}
            {/if}
          </span>
          <ArrowRight size={14} aria-hidden="true" />
        </Button>
        {#if card.canCancel}
          <Button class="cancel-task" disabled={cancelling}
            title={cancelling ? 'Cancelling sub-agent…' : 'Cancel sub-agent'}
            aria-label={cancelling ? 'Cancelling sub-agent ' + card.title : 'Cancel sub-agent ' + card.title}
            onclick={() => void cancelOne(card.taskId)}>
            <Square size={9} fill="currentColor" aria-hidden="true" />
          </Button>
        {/if}
      </div>
    {/each}
  </div>
  {#if cancelError}<p class="error" role="alert" dir="auto">{cancelError}</p>{/if}
</div>

<style>
  .agents { min-inline-size: 0; }
  .agents-head { display: flex; align-items: center; justify-content: space-between; gap: 6px; min-inline-size: 0; }
  .agents :global(button) { gap: 6px; padding: 2px 4px; background: transparent; font-size: var(--fs-12); color: var(--muted); }
  .agents-head :global(.heading) { flex: 1 1 auto; min-inline-size: 0; flex-wrap: wrap; justify-content: start; min-block-size: 26px; padding-inline-start: 0; }
  .agents-head :global(.heading[aria-expanded=true]) :global(svg:last-child) { transform: rotate(90deg); }
  .agents-head :global(.cancel-all) { flex: none; min-block-size: 24px; padding: 2px 6px; font-size: var(--fs-11-5); color: var(--muted); }
  .agents-head :global(.cancel-all:hover:not(:disabled)) { background: var(--danger-tint); color: var(--danger); }
  .grouped { margin-block-start: var(--ui-row-gap); margin-inline-start: 7px; min-inline-size: 0; }
  .branch { display: flex; align-items: center; gap: 2px; min-inline-size: 0; }
  .has-cancel .branch:not(:has(:global(.cancel-task))) { padding-inline-end: 28px; }
  .branch + .branch { margin-block-start: var(--ui-row-gap); }
  .grouped .branch { position: relative; padding-inline-start: 16px; }
  .grouped .branch::before, .grouped .branch:not(:last-child)::after {
    content: ''; position: absolute; inset-inline-start: 0; top: 0; border-inline-start: 1px solid var(--bezel);
  }
  .grouped .branch::before { width: 12px; height: 16px; border-bottom: 1px solid var(--bezel); border-end-start-radius: var(--r-small); }
  .grouped .branch:not(:last-child)::after { top: 14px; bottom: calc(-1 * var(--ui-row-gap)); }
  .branch :global(.subagent) { flex: 1 1 auto; min-inline-size: 0; justify-content: start; min-block-size: 32px; }
  .branch :global(.cancel-task) { flex: none; inline-size: 26px; min-block-size: 26px; padding: 0; color: var(--muted); }
  .branch :global(.cancel-task:hover:not(:disabled)) { background: var(--danger-tint); color: var(--danger); }
  .title { min-inline-size: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; text-align: start; font-size: var(--fs-12-5); color: var(--ink); }
  .kind { flex: none; font-size: var(--fs-11); white-space: nowrap; }
  .status { display: inline-flex; flex: none; gap: 4px; align-items: center; font-size: var(--fs-11-5); white-space: nowrap; }
  .status.danger { color: var(--danger); }
  .status.live :global(svg) { color: var(--ai-teal); animation: task-spin 1.1s linear infinite; }
  .error { margin: 4px 0 0; font-size: var(--fs-12); }
  @keyframes task-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status.live :global(svg) { animation: none; }
  }
</style>

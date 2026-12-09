<script lang="ts">
  import { Ban, Bot, Check, CircleX, ClipboardCheck, Clock, Image, Loader, Search } from '@lucide/svelte'
  import type { Subagent } from '../api/chat'
  import { errorMessage } from '../api/errors'
  import { subagentCard, type SubagentRoleIcon, type SubagentStatusIcon } from '../chat/subagentState'
  import ProviderIcon from '../components/ProviderIcon.svelte'
  import { chatThreads, modelLabel } from '../stores/chatThreads.svelte'

  /** One sub-agent task inside the assistant turn that started it. */
  let { task }: { task: Subagent } = $props()

  const statusIcons: Record<SubagentStatusIcon, typeof Check> = { clock: Clock, loader: Loader, check: Check, 'circle-x': CircleX, ban: Ban }
  const roleIcons: Record<SubagentRoleIcon, typeof Bot> = { bot: Bot, search: Search, 'clipboard-check': ClipboardCheck, image: Image }

  const card = $derived(subagentCard(task))
  const StatusIcon = $derived(statusIcons[card.statusIcon])
  const RoleIcon = $derived(roleIcons[card.roleIcon])
  const model = $derived(modelLabel(card.harness, card.model))
  let cancelling = $state(false)
  let failure = $state('')

  async function cancel() {
    if (cancelling) return
    cancelling = true
    failure = ''
    try {
      await chatThreads.cancelSubagent(card.taskId)
    } catch (cause) {
      failure = errorMessage(cause)
    } finally {
      cancelling = false
    }
  }
</script>

<article class="subagent" aria-label={'Sub-agent: ' + card.title} aria-busy={card.live}>
  <div class="top">
    <span class="provider" aria-hidden="true"><ProviderIcon provider={card.harness} size={15} /></span>
    <span class="role" title={card.roleLabel + ' sub-agent'}><RoleIcon size={13} strokeWidth={1.9} aria-hidden="true" /></span>
    <span class="title" dir="auto" title={card.title}>{card.title}</span>
    <span class="status {card.tone}" class:live={card.statusIcon === 'loader'}>
      <StatusIcon size={11} strokeWidth={2.4} aria-hidden="true" />{card.statusLabel}
    </span>
  </div>
  <div class="meta">
    <span class="model" dir="auto">{model}</span>
    <span class="role-name">{card.roleLabel}</span>
  </div>
  {#if card.detailKind !== 'none'}
    <p class="detail" class:error={card.detailKind === 'error'} dir="auto">{card.detail}</p>
  {/if}
  {#if failure}<p class="detail error" role="alert" dir="auto">{failure}</p>{/if}
  <div class="actions" lang="en" dir="ltr">
    {#if card.canOpen}
      <button type="button" class="ghost sm" title="Open this sub-agent's thread" onclick={() => chatThreads.inspect(card.taskId)}>Open thread</button>
    {/if}
    {#if card.canCancel}
      <button type="button" class="ghost sm" title="Cancel this sub-agent task" disabled={cancelling} onclick={() => void cancel()}>Cancel task</button>
    {/if}
  </div>
</article>

<style>
  .subagent {
    display: grid;
    gap: 4px;
    inline-size: min(100%, 560px);
    min-inline-size: 0;
    padding: 8px 10px;
    border-radius: 10px;
    background: var(--surface);
    box-shadow: inset 0 0 0 1px var(--line);
  }
  .top, .meta, .actions { display: flex; align-items: center; min-inline-size: 0; }
  .top { gap: 7px; }
  .provider, .role { display: inline-grid; place-items: center; flex: none; color: var(--muted); }
  .title {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 600;
    unicode-bidi: plaintext;
  }
  .title:dir(rtl) { font-family: var(--writing-font); }
  .status {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    block-size: 18px;
    padding-inline: 5px 6px;
    border-radius: 5px;
    background: var(--pill);
    color: var(--muted);
    font-size: 11px;
    font-weight: 500;
  }
  .status.working { background: var(--accent-tint); color: var(--accent); }
  .status.success { background: var(--success-tint); color: var(--success); }
  .status.danger { background: var(--danger-tint); color: var(--danger); }
  .status.live :global(svg) { animation: subagent-spin 1.1s linear infinite; }
  .meta { gap: 8px; color: var(--muted); font-size: var(--fs-12); }
  .model { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .role-name { flex: none; color: var(--quiet); }
  .role-name::before { content: '·'; margin-inline-end: 8px; }
  .detail {
    margin: 2px 0 0;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    overflow: hidden;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.5;
    overflow-wrap: anywhere;
  }
  .detail:dir(rtl) { font-family: var(--writing-font); }
  .detail.error { color: var(--danger); }
  .actions { gap: 2px; margin-inline-start: -6px; }
  .actions:empty { display: none; }
  .actions button { color: var(--muted); font-size: var(--fs-12); }
  .actions button:hover:not(:disabled) { color: var(--ink); }
  @keyframes subagent-spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) {
    .status.live :global(svg) { animation: none; }
  }
</style>

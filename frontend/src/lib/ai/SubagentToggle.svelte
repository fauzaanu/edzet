<script lang="ts">
  import { Button } from '../ui'
  import StableText from '../ui/StableText.svelte'
  import { Workflow } from '@lucide/svelte'

  /** Whether this chat may hand tasks to sub-agents: a second AI working in the same folder. */
  let { enabled, disabled = false, onchange }: {
    enabled: boolean
    disabled?: boolean
    onchange: (next: boolean) => void
  } = $props()

  const title = $derived(enabled
    ? 'Sub-agents on: this chat can hand tasks to another AI and continue when they finish. Click to turn off.'
    : 'Sub-agents off: this chat works alone. Click to turn on.')
</script>

<Button variant="ghost" size="sm" class={['subagent-toggle', { off: !enabled }]} role="switch" aria-checked={enabled}
  aria-label="Sub-agents" {title} {disabled} onclick={() => onchange(!enabled)}>
  <Workflow size={14} strokeWidth={1.9} aria-hidden="true" />
  <span class="name">Sub-agents</span>
  <span class="state"><StableText text={enabled ? 'On' : 'Off'} reserve={['On', 'Off']} /></span>
</Button>

<style>
  :global(button.ui-button.subagent-toggle) {
    flex: none;
    gap: 5px;
    padding-inline: 7px 8px;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }
  :global(button.ui-button.subagent-toggle:hover:not(:disabled)) { color: var(--ink); }
  .state { color: var(--ink); font-weight: 600; }
  :global(.subagent-toggle.off) .state { color: var(--quiet); }
  :global(.subagent-toggle.off) :global(svg) { opacity: .6; }
  /* The state stays in words when the composer is narrow. */
  @container (max-inline-size: 440px) {
    .name { display: none; }
  }
</style>

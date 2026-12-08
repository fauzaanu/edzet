<script lang="ts">
  import { workspaceMode, workspaceModes, type WorkspaceMode } from '../stores/mode.svelte'

  let { onchange }: { onchange: (mode: WorkspaceMode) => void } = $props()

  function keys(event: KeyboardEvent) {
    const index = workspaceModes.findIndex(mode => mode.id === workspaceMode.current)
    const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    event.preventDefault()
    const next = workspaceModes[(index + step + workspaceModes.length) % workspaceModes.length]
    onchange(next.id)
    ;(event.currentTarget as HTMLElement).querySelector<HTMLElement>(`[data-mode="${next.id}"]`)?.focus()
  }
</script>

<!-- One segmented control; each module adds its entry in stores/mode.svelte.ts. -->
<div class="mode-switch" role="radiogroup" aria-label="Workspace mode" tabindex="-1" onkeydown={keys}>
  {#each workspaceModes as mode (mode.id)}
    {@const selected = workspaceMode.current === mode.id}
    <button type="button" class="ghost" role="radio" aria-checked={selected} data-mode={mode.id}
      tabindex={selected ? 0 : -1} title={mode.name} aria-label={mode.name} onclick={() => onchange(mode.id)}>
      <mode.icon size={14} strokeWidth={1.9} /><span class="mode-label">{mode.label}</span>
    </button>
  {/each}
</div>

<style>
  .mode-switch {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--pill);
  }
  .mode-switch button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-block-size: 26px;
    padding-inline: 9px;
    border-radius: 6px;
    color: var(--muted);
    font-size: var(--fs-13);
  }
  .mode-switch button[aria-checked='true'] {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
  /* Compact widths keep the icons; each tab still carries its name as aria-label and title. */
  @container masthead (max-width: 860px) {
    .mode-label { display: none; }
    .mode-switch button { padding-inline: 7px; }
  }
  @media (max-width: 860px) {
    .mode-label { display: none; }
    .mode-switch button { padding-inline: 7px; }
  }
</style>

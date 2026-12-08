<script lang="ts">
  import { FileText, Sheet } from '@lucide/svelte'
  import { mode, type StudioMode } from '../stores/mode.svelte'

  let { onchoose }: { onchoose: (value: StudioMode) => void } = $props()

  const modes: { value: StudioMode; label: string; title: string; icon: typeof FileText }[] = [
    { value: 'documents', label: 'Documents', title: 'Documents: write and edit text', icon: FileText },
    { value: 'spreadsheets', label: 'Spreadsheets', title: 'Spreadsheets: workbooks with formulas', icon: Sheet },
  ]

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    event.preventDefault()
    const index = modes.findIndex(item => item.value === mode.current)
    const next = modes[(index + (event.key === 'ArrowRight' ? 1 : modes.length - 1)) % modes.length]
    onchoose(next.value)
    ;(event.currentTarget as HTMLElement).querySelector<HTMLElement>(`[data-mode="${next.value}"]`)?.focus()
  }
</script>

<div class="mode-switch" role="radiogroup" aria-label="Mode" tabindex="-1" onkeydown={keydown}>
  {#each modes as item (item.value)}
    {@const Icon = item.icon}
    <button type="button" class="ghost" role="radio" data-mode={item.value} aria-checked={mode.current === item.value}
      tabindex={mode.current === item.value ? 0 : -1} title={item.title} onclick={() => onchoose(item.value)}>
      <Icon size={14} strokeWidth={1.75} aria-hidden="true" /><span class="action-label">{item.label}</span>
    </button>
  {/each}
</div>

<style>
  .mode-switch {
    display: inline-flex;
    flex: none;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-control);
    background: var(--hover);
  }
  .mode-switch button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding-inline: 8px;
    font-size: var(--fs-13);
    color: var(--muted);
  }
  .mode-switch button[aria-checked="true"] {
    background: var(--paper);
    color: var(--ink);
    box-shadow: var(--raise-1);
  }
</style>

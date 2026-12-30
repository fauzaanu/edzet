<script lang="ts">
  import { Button } from '../ui'
  import { t } from '../i18n.svelte'
  import type { OutlineHeading } from '../markdown'

  let { headings, onjump }: { headings: OutlineHeading[]; onjump: (offset: number) => void } = $props()
</script>

{#if headings.length}
  <nav aria-label={t('outlinePanel')}>
    {#each headings as item (item.start)}
      <Button variant="ghost" class={{ top: item.depth === 1 }} style="--indent: {(item.depth - 1) * 12}px"
        onclick={() => onjump(item.start)}><bdi>{item.label}</bdi></Button>
    {/each}
  </nav>
{:else}
  <p class="empty">{t('noHeadings')}</p>
{/if}

<style>
  nav { display: grid; gap: var(--ui-row-gap); padding-block: 2px 8px; }
  nav :global(button) {
    justify-content: start;
    min-inline-size: 0;
    min-block-size: 28px;
    padding-block: 3px;
    padding-inline: calc(8px + var(--indent)) 8px;
    border-radius: var(--r-chip);
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 450;
    line-height: 1.35;
    white-space: normal;
    text-align: start;
  }
  nav :global(button:hover:not(:disabled)) { color: var(--ink); }
  nav :global(button.top) { color: var(--ink); font-weight: 500; }
  bdi { overflow-wrap: anywhere; }
  .empty { padding: 6px 8px; color: var(--quiet); font-size: var(--fs-13); }
</style>

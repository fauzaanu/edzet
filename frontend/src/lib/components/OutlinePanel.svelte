<script lang="ts">
  import { t } from '../i18n.svelte'
  import type { OutlineHeading } from '../markdown'

  let { headings, onjump }: { headings: OutlineHeading[]; onjump: (offset: number) => void } = $props()
</script>

{#if headings.length}
  <nav aria-label={t('outlinePanel')}>
    {#each headings as item (item.start)}
      <button class="ghost" type="button" class:top={item.depth === 1} style:--indent={(item.depth - 1) * 12 + 'px'}
        onclick={() => onjump(item.start)}><bdi>{item.label}</bdi></button>
    {/each}
  </nav>
{:else}
  <p class="empty">{t('noHeadings')}</p>
{/if}

<style>
  nav { display: grid; gap: 1px; padding-block: 2px 8px; }
  button {
    justify-content: start;
    min-inline-size: 0;
    min-block-size: 28px;
    padding: 3px 8px 3px calc(8px + var(--indent));
    border-radius: 6px;
    color: var(--muted);
    font-size: var(--fs-13);
    font-weight: 450;
    line-height: 1.35;
    white-space: normal;
    text-align: start;
  }
  button:hover:not(:disabled) { color: var(--ink); }
  button.top { color: var(--ink); font-weight: 500; }
  bdi { overflow-wrap: anywhere; }
  .empty { padding: 6px 8px; color: var(--quiet); font-size: var(--fs-13); }
</style>

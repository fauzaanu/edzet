<script lang="ts">
  import { t } from '../i18n.svelte'
  import type { OutlineHeading } from '../markdown'

  let { headings, onjump }: { headings: OutlineHeading[]; onjump: (offset: number) => void } = $props()
</script>

{#if headings.length}
  <nav aria-label={t('outlinePanel')}>
    {#each headings as item (item.start)}
      <button class="ghost" type="button" style:--indent={(item.depth - 1) * 11 + 'px'}
        onclick={() => onjump(item.start)}><bdi>{item.label}</bdi></button>
    {/each}
  </nav>
{:else}
  <p class="empty">{t('noHeadings')}</p>
{/if}

<style>
  nav { display: grid; gap: 2px; }
  button { justify-content: start; min-inline-size: 0; padding-inline-start: calc(7px + var(--indent)); text-align: start; }
  bdi { overflow-wrap: anywhere; }
  .empty { padding: 6px; color: var(--muted); font-size: .875rem; }
</style>

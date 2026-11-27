<script lang="ts">
  import { BookOpen, LibraryBig, Pencil } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { onedit }: { onedit: (section: 'glossary' | 'references') => void } = $props()
</script>

<section>
  <header>
    <BookOpen size={15} /><h3>{t('glossary')}</h3>
    <button type="button" class="icon ghost" title={t('editGlossary')} aria-label={t('editGlossary')}
      onclick={() => onedit('glossary')}><Pencil size={14} /></button>
  </header>
  {#each studio.glossary as entry (entry.id)}
    <div class="entry">
      <strong dir="auto">{entry.term}</strong>
      {#if entry.preferredSpelling && entry.preferredSpelling !== entry.term}
        <p dir="auto">{entry.preferredSpelling}</p>
      {/if}
      {#if entry.definition}<p dir="auto">{entry.definition}</p>{/if}
      {#if entry.example}<p dir="auto">{entry.example}</p>{/if}
    </div>
  {:else}<p class="empty">{t('noGlossary')}</p>{/each}
</section>

<section>
  <header>
    <LibraryBig size={15} /><h3>{t('references')}</h3>
    <button type="button" class="icon ghost" title={t('editReferences')} aria-label={t('editReferences')}
      onclick={() => onedit('references')}><Pencil size={14} /></button>
  </header>
  {#each studio.references as entry (entry.id)}
    <div class="entry">
      <strong dir="auto">{entry.title}</strong>
      {#if entry.sourceLabel}<p dir="auto">{entry.sourceLabel}</p>{/if}
      {#if entry.excerpt}<p dir="auto">{entry.excerpt}</p>{/if}
    </div>
  {:else}<p class="empty">{t('noReferences')}</p>{/each}
</section>

<style>
  section + section { margin-block-start: 12px; }
  header { display: flex; align-items: center; gap: 6px; color: var(--muted); padding-inline: 3px; }
  h3 { flex: 1; font-size: .875rem; }
  header button { inline-size: 26px; min-block-size: 26px; }
  .entry { display: grid; gap: 2px; padding: 5px 3px; border-block-start: 1px solid var(--bezel); overflow-wrap: anywhere; }
  p { color: var(--muted); font-size: .875rem; white-space: pre-wrap; }
  .empty { padding-inline: 3px; }
</style>

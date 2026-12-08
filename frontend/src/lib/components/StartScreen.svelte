<script lang="ts">
  import { FileUp, LayoutGrid } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import Modal from './Modal.svelte'
  import { t } from '../i18n.svelte'
  import { studio } from '../stores/workspace.svelte'
  import HomeSection from './HomeSection.svelte'
  import HomeShell from './HomeShell.svelte'
  import PaperThumbnail from './PaperThumbnail.svelte'
  import RecentGrid from './RecentGrid.svelte'
  import StarterCards from './StarterCards.svelte'
  import { lazy } from '../lazy.svelte'

  let { onopenSetup, oncreated, onimport, ontemplates }: {
    onopenSetup: (harnessId?: string) => void
    oncreated: () => void
    onimport: () => void
    /** Opens the app-level Templates dialog. Without it, Home opens its own. */
    ontemplates?: () => void
  } = $props()

  // Docs Home lists written documents only; decks and workbooks have their own Home.
  const written = $derived(studio.documents.filter(item => item.kind !== 'presentation' && item.kind !== 'spreadsheet'))
  const sorted = $derived([...written].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)))
  let templatesOpen = $state(false)

  const templates = lazy(() => import('../modals/Templates.svelte'))
  function openTemplates() {
    if (ontemplates) return ontemplates()
    templatesOpen = true
    void templates.load().catch(cause => { studio.error = errorMessage(cause) })
  }
</script>

{#if templatesOpen}
  <Modal title={t('templates')} onclose={() => { templatesOpen = false }}>
    {#if templates.component}<templates.component oncreated={() => { templatesOpen = false; oncreated() }} />{/if}
  </Modal>
{/if}

<HomeShell count={written.length} noun={['document', 'documents']} {onopenSetup}>
  {#snippet children({ columns, now })}
    {#if sorted.length}
      <HomeSection id="home-recent" title={t('continueWriting')}>
        <RecentGrid items={sorted.slice(0, columns)} {columns} {now} onopen={item => void studio.selectDocument(item.id)}>
          {#snippet thumbnail(item)}
            <PaperThumbnail body={item.body} title={item.title} ratio="4 / 3" fontSize={7.5} />
          {/snippet}
        </RecentGrid>
      </HomeSection>
    {/if}

    <HomeSection id="home-start" title={t('startDocument')}>
      {#snippet actions()}
        <button type="button" class="ghost sm" disabled={studio.switching || !studio.folder} onclick={onimport}
          title="Import Markdown, Word, HTML or text files">
          <FileUp size={14} strokeWidth={1.75} />{t('importDocument')}
        </button>
        <button type="button" class="ghost sm" disabled={!studio.project} onclick={openTemplates}
          title="See all templates">
          <LayoutGrid size={14} strokeWidth={1.75} />{t('templates')}
        </button>
      {/snippet}
      <StarterCards blank layout="row" {oncreated} />
    </HomeSection>
  {/snippet}
</HomeShell>

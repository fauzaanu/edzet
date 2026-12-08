<script lang="ts">
  import { Presentation } from '@lucide/svelte'
  import { createPresentation } from '../api/presentationCreate'
  import { errorMessage } from '../api/errors'
  import HomeSection from '../components/HomeSection.svelte'
  import HomeShell from '../components/HomeShell.svelte'
  import RecentGrid from '../components/RecentGrid.svelte'
  import StarterStrip from '../components/StarterStrip.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { parse, type Deck } from './deck'
  import DeckThumbnail from './DeckThumbnail.svelte'
  import { DECK_STARTERS, starterBody, type DeckStarter } from './starters'

  let { onopenSetup }: { onopenSetup?: (harnessId?: string) => void } = $props()

  let busy = $state(false)
  let error = $state('')

  function read(body: string): Deck | null {
    try {
      const deck = parse(body)
      return deck.slides.length ? deck : null
    } catch {
      return null
    }
  }

  // Each deck is parsed once per change, for its thumbnail and slide count.
  const decks = $derived(studio.documents.filter(item => item.kind === 'presentation')
    .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt))
    .map(item => ({ ...item, deck: read(item.body) })))
  const starters = DECK_STARTERS.map(starter => ({ ...starter, deck: starter.blank ? null : starter.build(starter.title) }))

  async function create(starter: DeckStarter) {
    const projectId = studio.projectId
    if (!projectId || busy || studio.switching) return
    busy = true
    error = ''
    try {
      const row = await createPresentation(projectId, null, studio.documents.filter(item => item.folderId === null),
        starter.title, title => starterBody(starter, title))
      await studio.selectDocument(row.id)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<HomeShell count={decks.length} noun={['presentation', 'presentations']} {onopenSetup}>
  {#snippet children({ columns, now })}
    <HomeSection id="deck-recent" title="Recent presentations">
      <RecentGrid items={decks.slice(0, columns * 2)} {columns} {now} icon={Presentation} untitled="Untitled presentation"
        empty="No presentations in this folder yet. Pick a starter below; decks are saved as .edzet files beside your documents."
        detail={item => item.deck ? `${item.deck.slides.length} ${item.deck.slides.length === 1 ? 'slide' : 'slides'}` : ''}
        onopen={item => void studio.selectDocument(item.id)}>
        {#snippet thumbnail(item)}<DeckThumbnail deck={item.deck} />{/snippet}
      </RecentGrid>
    </HomeSection>

    <HomeSection id="deck-start" title="Start a new presentation">
      <StarterStrip items={starters} ratio="16 / 9" width={184} label="Presentation starters" {busy}
        disabled={busy || studio.switching || !studio.projectId} onpick={starter => void create(starter)}>
        {#snippet preview(starter)}<DeckThumbnail deck={starter.deck} framed={false} />{/snippet}
      </StarterStrip>
      {#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}
    </HomeSection>
  {/snippet}
</HomeShell>

<style>
  .error { margin: 0; font-size: var(--fs-13); }
</style>

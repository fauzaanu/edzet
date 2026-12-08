<script lang="ts">
  import { Plus, Presentation } from '@lucide/svelte'
  import { createPresentation } from '../api/presentationCreate'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import { parse, type Deck } from './deck'
  import SlideView from './SlideView.svelte'

  let busy = $state(false)
  let error = $state('')

  const decks = $derived(studio.documents.filter(item => item.kind === 'presentation')
    .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)))
  const date = new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', year: 'numeric' })

  function preview(body: string): Deck | null {
    try {
      const deck = parse(body)
      return deck.slides.length ? deck : null
    } catch {
      return null
    }
  }

  async function create() {
    const projectId = studio.projectId
    if (!projectId || busy) return
    busy = true
    error = ''
    try {
      const row = await createPresentation(projectId, null, studio.documents.filter(item => item.folderId === null))
      await studio.selectDocument(row.id)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<section class="deck-start" aria-labelledby="deck-start-title">
  <header>
    <h1 id="deck-start-title">Presentations</h1>
    <button type="button" class="primary labelled" disabled={busy || !studio.projectId} onclick={() => void create()}>
      <Plus size={15} />New presentation
    </button>
  </header>
  {#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}
  {#if decks.length}
    <ul class="decks">
      {#each decks as item (item.id)}
        {@const deck = preview(item.body)}
        <li>
          <button type="button" class="deck-card" onclick={() => void studio.selectDocument(item.id)} title={item.title}>
            {#if deck}
              <SlideView {deck} slide={deck.slides[0]} width={240} label={item.title} />
            {:else}
              <span class="empty"><Presentation size={28} /></span>
            {/if}
            <bdi class="title" dir="auto">{item.title || 'Untitled'}</bdi>
            <span class="meta">{deck ? `${deck.slides.length} ${deck.slides.length === 1 ? 'slide' : 'slides'} · ` : ''}{date.format(new Date(item.updatedAt))}</span>
          </button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="muted">No presentations in this folder yet. Decks are saved as portable .edzet Markdown files next to your documents.</p>
  {/if}
</section>

<style>
  .deck-start { max-inline-size: 1100px; margin: 0 auto; padding: 40px 28px; display: flex; flex-direction: column; gap: 18px; }
  header { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
  h1 { margin: 0; font-size: var(--fs-20, 20px); font-weight: 600; }
  .labelled { display: inline-flex; align-items: center; gap: 6px; }
  .decks { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 18px; }
  .deck-card {
    display: flex; flex-direction: column; align-items: flex-start; gap: 6px; inline-size: 100%; block-size: auto;
    padding: 8px; border-radius: var(--r-control); text-align: start; background: transparent;
  }
  .deck-card:hover { background: var(--pill); }
  .deck-card :global(.slide-view) { box-shadow: 0 0 0 1px var(--bezel); border-radius: 3px; }
  .empty { display: grid; place-items: center; inline-size: 240px; block-size: 135px; color: var(--muted); background: var(--chrome); border-radius: 3px; }
  .title { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-inline-size: 100%; }
  .meta, .muted { color: var(--muted); font-size: var(--fs-13); }
  .error { color: var(--danger); }
</style>

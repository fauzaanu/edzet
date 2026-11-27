<script lang="ts">
  import { ArrowLeft, ArrowRight, ListTree, Plus, Trash2 } from '@lucide/svelte'
  import { SectionKind } from '../api/workspace'
  import { writing } from '../api/writing'
  import Modal from '../components/Modal.svelte'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  let panel = $state<'outline' | 'add' | 'delete' | null>(null)
  let title = $state('')
  let kind = $state(SectionKind.SectionChapter)
  let sections = $derived(editor.draft?.sections ?? [])
  let index = $derived(sections.findIndex(item => item.id === editor.sectionId))

  async function reorder(offset: number) {
    const ids = sections.map(item => item.id)
    const target = index + offset
    if (index < 0 || target < 0 || target >= ids.length) return
    const [id] = ids.splice(index, 1)
    ids.splice(target, 0, id)
    await editor.mutate(({ id, version }) => writing.ReorderSections({ documentId: id, version, ids }), true)
  }

  async function remove() {
    const section = editor.section
    if (!section) return
    if (await editor.mutate(({ id, version }) => writing.DeleteSection({
      id: section.id, documentId: id, version,
    }), true)) panel = null
  }
</script>

{#if editor.draft}
  <div>
    <div class="chapter-tabs" role="group" aria-label="Writing section">
      <button class="ghost" aria-pressed={!editor.sectionId} onclick={() => { editor.sectionId = null }}>Story body</button>
      {#each sections as section (section.id)}
        <button class="ghost" aria-pressed={editor.sectionId === section.id} title={section.title || 'Untitled section'}
          onclick={() => { editor.sectionId = section.id }}><bdi>{section.title || 'Untitled section'}</bdi></button>
      {/each}
    </div>
    <div class="story-tools">
      <button class="icon ghost" aria-label="Add chapter or section" title="Add chapter or section"
        onclick={() => { title = ''; kind = SectionKind.SectionChapter; panel = 'add' }}><Plus size={16} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="Move section earlier" title="Move section earlier"
        disabled={index <= 0} onclick={() => void reorder(-1)}><ArrowRight size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="Move section later" title="Move section later" disabled={index < 0 || index >= sections.length - 1}
        onclick={() => void reorder(1)}><ArrowLeft size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="Delete section" title="Delete section" disabled={index < 0}
        onclick={() => { panel = 'delete' }}><Trash2 size={15} strokeWidth={1.75} /></button>
      <button class="ghost" title="Edit plot and outline" onclick={() => { panel = 'outline' }}>
        <ListTree size={15} strokeWidth={1.75} /> Outline
      </button>
    </div>
  </div>

  {#if editor.section}
    <input class="section-title" lang="dv" dir="auto" aria-label="Section title" value={editor.section.title}
      oninput={event => editor.editSection({ title: event.currentTarget.value })} />
  {/if}
  {#key editor.sectionId}
    <ThaanaEditor value={editor.section?.body ?? editor.draft.document.body} label={editor.section ? 'Section body' : 'Story body'}
      oninput={body => editor.section ? editor.editSection({ body }) : editor.editDocument({ body })} />
  {/key}

  {#if panel === 'outline' && editor.draft.outline}
    <Modal title="Plot and outline" onclose={() => { panel = null }}>
      <label>Plot
        <textarea lang="dv" dir="auto" rows="6" value={editor.draft.outline.plot}
          oninput={event => editor.editOutline({ plot: event.currentTarget.value })}></textarea>
      </label>
      <label>Outline
        <textarea lang="dv" dir="auto" rows="6" value={editor.draft.outline.outline}
          oninput={event => editor.editOutline({ outline: event.currentTarget.value })}></textarea>
      </label>
    </Modal>
  {:else if panel === 'add'}
    <Modal title="Add section" onclose={() => { panel = null }}>
      <form class="form" onsubmit={async event => {
        event.preventDefault()
        if (await editor.addSection(title.trim(), kind)) panel = null
      }}>
        <label>Type
          <select bind:value={kind}>
            <option value={SectionKind.SectionChapter}>Chapter</option>
            <option value={SectionKind.SectionPlain}>Section</option>
          </select>
        </label>
        <label>Title <input required dir="auto" bind:value={title} /></label>
        <button class="primary" disabled={editor.locked || !title.trim()}>Add</button>
        {#if editor.error || editor.conflict}<p role="alert">{editor.error || 'Resolve the document conflict first.'}</p>{/if}
      </form>
    </Modal>
  {:else if panel === 'delete'}
    <Modal title="Delete section" onclose={() => { panel = null }}>
      <p>Delete <bdi>{editor.section?.title}</bdi>?</p>
      <button class="danger" disabled={editor.locked} onclick={() => void remove()}>Delete</button>
      {#if editor.error || editor.conflict}<p role="alert">{editor.error || 'Resolve the document conflict first.'}</p>{/if}
    </Modal>
  {/if}
{/if}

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
    <div class="chapter-tabs" role="group" aria-label="ލިޔުމުގެ ބައި">
      <button class="ghost" aria-pressed={!editor.sectionId} onclick={() => { editor.sectionId = null }}>މައިގަނޑު</button>
      {#each sections as section (section.id)}
        <button class="ghost" aria-pressed={editor.sectionId === section.id} title={section.title || 'ސުރުޚީއެއް ނެތް ބައެއް'}
          onclick={() => { editor.sectionId = section.id }}><bdi>{section.title || 'ސުރުޚީއެއް ނެތް ބައެއް'}</bdi></button>
      {/each}
    </div>
    <div class="story-tools">
      <button class="icon ghost" aria-label="ބާބު ނުވަތަ ބައެއް އިތުރުކުރޭ" title="ބާބު ނުވަތަ ބައެއް އިތުރުކުރޭ"
        onclick={() => { title = ''; kind = SectionKind.SectionChapter; panel = 'add' }}><Plus size={16} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="ކުރިއަށް ޖައްސާ" title="ކުރިއަށް ޖައްސާ"
        disabled={index <= 0} onclick={() => void reorder(-1)}><ArrowRight size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="ފަހަތަށް ޖައްސާ" title="ފަހަތަށް ޖައްސާ" disabled={index < 0 || index >= sections.length - 1}
        onclick={() => void reorder(1)}><ArrowLeft size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label="ބައި ފުހެލާ" title="ބައި ފުހެލާ" disabled={index < 0}
        onclick={() => { panel = 'delete' }}><Trash2 size={15} strokeWidth={1.75} /></button>
      <button class="ghost" title="ޕްލޮޓާއި ޚުލާޞާ އެޑިޓްކުރޭ" onclick={() => { panel = 'outline' }}>
        <ListTree size={15} strokeWidth={1.75} /> ޚުލާޞާ
      </button>
    </div>
  </div>

  {#if editor.section}
    <input class="section-title" lang="dv" dir="auto" aria-label="ބައިގެ ސުރުޚީ" placeholder="ބައިގެ ސުރުޚީ" value={editor.section.title}
      oninput={event => editor.editSection({ title: event.currentTarget.value })} />
  {/if}
  {#key editor.sectionId}
    <ThaanaEditor value={editor.section?.body ?? editor.draft.document.body} label={editor.section ? 'ބައިގެ ލިޔުން' : 'ވާހަކައިގެ މައިގަނޑު'}
      oninput={body => editor.section ? editor.editSection({ body }) : editor.editDocument({ body })} />
  {/key}

  {#if panel === 'outline' && editor.draft.outline}
    <Modal title="ޕްލޮޓާއި ޚުލާޞާ" onclose={() => { panel = null }}>
      <label>ޕްލޮޓް
        <textarea lang="dv" dir="auto" rows="6" value={editor.draft.outline.plot}
          oninput={event => editor.editOutline({ plot: event.currentTarget.value })}></textarea>
      </label>
      <label>ޚުލާޞާ
        <textarea lang="dv" dir="auto" rows="6" value={editor.draft.outline.outline}
          oninput={event => editor.editOutline({ outline: event.currentTarget.value })}></textarea>
      </label>
    </Modal>
  {:else if panel === 'add'}
    <Modal title="އައު ބާބެއް / ބައެއް" onclose={() => { panel = null }}>
      <form class="form" onsubmit={async event => {
        event.preventDefault()
        if (await editor.addSection(title.trim(), kind)) panel = null
      }}>
        <label>ބާވަތް
          <select bind:value={kind}>
            <option value={SectionKind.SectionChapter}>ބާބު</option>
            <option value={SectionKind.SectionPlain}>ބައި</option>
          </select>
        </label>
        <label>ސުރުޚީ <input required lang="dv" dir="auto" bind:value={title} /></label>
        <button class="primary" disabled={editor.locked || !title.trim()}>އިތުރުކުރޭ</button>
        {#if editor.error || editor.conflict}<p role="alert">{editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'}</p>{/if}
      </form>
    </Modal>
  {:else if panel === 'delete'}
    <Modal title="ބައި ފުހެލުން" onclose={() => { panel = null }}>
      <p><bdi>{editor.section?.title}</bdi> ފުހެލަންވީތަ؟</p>
      <button class="danger" disabled={editor.locked} onclick={() => void remove()}>ފުހެލާ</button>
      {#if editor.error || editor.conflict}<p role="alert">{editor.error || 'ފުރަތަމަ ލިޔުމުގެ ތަފާތު ހައްލުކުރޭ.'}</p>{/if}
    </Modal>
  {/if}
{/if}

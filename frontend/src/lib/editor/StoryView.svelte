<script lang="ts">
  import { i18n, t } from '../i18n.svelte'
  import { ArrowLeft, ArrowRight, ListTree, Plus, Trash2 } from '@lucide/svelte'
  import { SectionKind } from '../api/workspace'
  import { writing } from '../api/writing'
  import Modal from '../components/Modal.svelte'
  import { editor } from '../stores/editor.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'

  const Earlier = $derived(i18n.direction === 'rtl' ? ArrowRight : ArrowLeft)
  const Later = $derived(i18n.direction === 'rtl' ? ArrowLeft : ArrowRight)
  let panel = $state<'add' | 'delete' | null>(null)
  let outlineOpen = $state(false)
  const outlineId = $props.id()
  const outlineFields = $derived([
    { key: 'plot', label: t('plot') },
    { key: 'outline', label: t('outline') },
  ] as const)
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
  <div class="story-bar">
    <div class="chapter-tabs" role="group" aria-label={t('sections')}>
      <button class="ghost" aria-pressed={!editor.sectionId} onclick={() => { editor.sectionId = null }}>{t('mainBody')}</button>
      {#each sections as section (section.id)}
        <button class="ghost" aria-pressed={editor.sectionId === section.id} title={section.title || t('untitledSection')}
          onclick={() => { editor.sectionId = section.id }}><bdi>{section.title || t('untitledSection')}</bdi></button>
      {/each}
    </div>
    <div class="story-tools">
      <button class="icon ghost" aria-label={t('addSection')} title={t('addSection')}
        onclick={() => { title = ''; kind = SectionKind.SectionChapter; panel = 'add' }}><Plus size={16} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label={t('moveEarlier')} title={t('moveEarlier')}
        disabled={index <= 0} onclick={() => void reorder(-1)}><Earlier size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label={t('moveLater')} title={t('moveLater')} disabled={index < 0 || index >= sections.length - 1}
        onclick={() => void reorder(1)}><Later size={15} strokeWidth={1.75} /></button>
      <button class="icon ghost" aria-label={t('deleteSection')} title={t('deleteSection')} disabled={index < 0}
        onclick={() => { panel = 'delete' }}><Trash2 size={15} strokeWidth={1.75} /></button>
      {#if editor.draft.outline}
        <button class="ghost" title={t('editOutline')} aria-expanded={outlineOpen}
          aria-controls={outlineId} onclick={() => { outlineOpen = !outlineOpen }}>
          <ListTree size={15} strokeWidth={1.75} /> {t('plotAndOutline')}
        </button>
      {/if}
    </div>
  </div>

  {#if editor.draft.outline}
    {@const outline = editor.draft.outline}
    <div id={outlineId} class="story-outline" hidden={!outlineOpen}>
      {#each outlineFields as { key, label }}
        <label>{label}
          <span class="grow-text">
            <span class="text-measure" dir="auto" aria-hidden="true">{outline[key]}</span>
            <textarea lang="dv" dir="auto" value={outline[key]}
              oninput={event => editor.editOutline({ [key]: event.currentTarget.value })}></textarea>
          </span>
        </label>
      {/each}
    </div>
  {/if}

  {#if editor.section}
    <input class="section-title" lang="dv" dir="auto" aria-label={t('sectionTitle')} placeholder={t('sectionTitle')} value={editor.section.title}
      oninput={event => editor.editSection({ title: event.currentTarget.value })} />
  {/if}
  {#key editor.sectionId}
    <ThaanaEditor value={editor.section?.body ?? editor.draft.document.body} label={editor.section ? t('sectionBody') : t('storyBody')}
      oninput={body => editor.section ? editor.editSection({ body }) : editor.editDocument({ body })} />
  {/key}

  {#if panel === 'add'}
    <Modal title={t('newSection')} onclose={() => { panel = null }}>
      <form class="form" onsubmit={async event => {
        event.preventDefault()
        if (await editor.addSection(title.trim(), kind)) panel = null
      }}>
        <label>{t('type')}
          <select bind:value={kind}>
            <option value={SectionKind.SectionChapter}>{t('chapter')}</option>
            <option value={SectionKind.SectionPlain}>{t('section')}</option>
          </select>
        </label>
        <label>{t('title')} <input required lang="dv" dir="auto" bind:value={title} /></label>
        <button class="primary" disabled={editor.locked || !title.trim()}>{t('add')}</button>
        {#if editor.error || editor.conflict}<p role="alert">{editor.error || t('resolveFirst')}</p>{/if}
      </form>
    </Modal>
  {:else if panel === 'delete'}
    <Modal title={t('deleteSection')} onclose={() => { panel = null }}>
      <p><bdi>{editor.section?.title}</bdi> {t('confirmDelete')}</p>
      <button class="danger" disabled={editor.locked} onclick={() => void remove()}>{t('delete')}</button>
      {#if editor.error || editor.conflict}<p role="alert">{editor.error || t('resolveFirst')}</p>{/if}
    </Modal>
  {/if}
{/if}

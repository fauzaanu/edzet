<script lang="ts">
  import { Pencil, Plus } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { DocumentKind, type Document } from '../api/workspace'
  import { writing } from '../api/writing'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { document, onmanage }: { document: Document; onmanage: (id?: string) => void } = $props()
  const labels = {
    [DocumentKind.DocumentNote]: 'ނޯޓު',
    [DocumentKind.DocumentLetter]: 'ސިޓީ',
    [DocumentKind.DocumentStory]: 'ވާހަކަ',
    [DocumentKind.DocumentEssay]: 'މަޒުމޫނު',
    [DocumentKind.DocumentArticle]: 'ލިޔުން',
  }
  let current = $derived(studio.contentTypes.find(item => item.id === document.customTypeId))
  let label = $derived(current?.name ?? labels[document.kind as keyof typeof labels] ?? 'ބާވަތް')
  let open = $state(false)
  let root: HTMLDivElement
  let trigger: HTMLButtonElement
  const pickerId = $props.id()

  async function toggle() {
    open = !open
    if (!open) return
    await tick()
    root?.querySelector<HTMLElement>('.type-options [aria-pressed="true"]')?.focus()
  }

  function closeAndFocus() {
    open = false
    trigger?.focus()
  }

  async function change(kind: DocumentKind, customTypeId: string | null) {
    closeAndFocus()
    if (kind === document.kind && customTypeId === document.customTypeId) return
    if (await editor.mutate(row => writing.UpdateDocument({ ...row, kind, customTypeId }, row.version), true)) {
      await studio.refresh()
    }
    trigger?.focus()
  }

  function manage(id?: string) {
    closeAndFocus()
    onmanage(id)
  }
</script>

<svelte:window onpointerdown={event => {
  if (open && event.target instanceof Node && !root.contains(event.target)) open = false
}} onkeydown={event => {
  if (open && event.key === 'Escape' && event.target instanceof Node && root.contains(event.target)) {
    event.preventDefault()
    closeAndFocus()
  }
}} />

<div class="type-picker" bind:this={root}
  onfocusout={event => {
    if (event.relatedTarget instanceof Node && !root.contains(event.relatedTarget)) open = false
  }}>
  <button class="document-kind ghost" type="button" bind:this={trigger} dir="auto" title={current?.description || 'ބާވަތް ބަދަލުކުރޭ'}
    aria-expanded={open} aria-controls={open ? pickerId : undefined} onclick={() => void toggle()}>{label}</button>
  {#if open}
    <div class="type-options" id={pickerId} role="group" aria-label="ލިޔުމުގެ ބާވަތް">
      {#each Object.entries(labels) as [kind, name] (kind)}
        <button type="button" aria-pressed={document.kind === kind} onclick={() => void change(kind as DocumentKind, null)}>{name}</button>
      {/each}
      {#each studio.contentTypes as type (type.id)}
        <button type="button" dir="auto" title={type.description} aria-pressed={document.customTypeId === type.id}
          onclick={() => void change(DocumentKind.DocumentKindCustom, type.id)}>{type.name}</button>
      {/each}
      {#if current}
        <button type="button" onclick={() => manage(current?.id)}><Pencil size={14} /> ބާވަތް އުނިއިތުރު</button>
      {/if}
      <button type="button" onclick={() => manage()}><Plus size={14} /> އައު ބާވަތެއް</button>
    </div>
  {/if}
</div>

<style>
  .type-picker { position: relative; }
  .type-options {
    position: absolute;
    inset-inline-start: 0;
    z-index: 2;
    display: grid;
    gap: 2px;
    min-inline-size: 10rem;
    max-inline-size: 18rem;
    max-block-size: 16rem;
    overflow: auto;
    padding: 5px;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 8px;
    box-shadow: 0 6px 24px #0002;
  }
  .type-options button { justify-content: start; text-align: start; overflow-wrap: anywhere; }
  .type-options button[aria-pressed="true"] { background: var(--pill); }
</style>

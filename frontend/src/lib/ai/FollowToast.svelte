<script lang="ts">
  // Offers an item a chat run created or changed while the open document has
  // unsaved edits, instead of switching away from them.
  import { Presentation, Sheet, FileText, X } from '@lucide/svelte'

  let { title, kind, created, onopen, onclose }: {
    title: string
    kind: 'presentation' | 'spreadsheet' | 'document'
    created: boolean
    onopen: () => void
    onclose: () => void
  } = $props()

  const Icon = $derived(kind === 'presentation' ? Presentation : kind === 'spreadsheet' ? Sheet : FileText)
  const noun = $derived(kind === 'presentation' ? 'presentation' : kind === 'spreadsheet' ? 'spreadsheet' : 'document')

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing && !document.querySelector('dialog:modal')) onclose()
  }
</script>

<svelte:window onkeydown={keydown} />

<div class="follow" role="status" lang="en" dir="ltr" aria-label={'AI ' + (created ? 'created' : 'changed') + ' a ' + noun}>
  <span class="icon-mark" aria-hidden="true"><Icon size={15} strokeWidth={2} /></span>
  <p><span>AI {created ? 'created' : 'changed'}</span> <bdi dir="auto">{title.trim() || 'Untitled'}</bdi></p>
  <button class="primary sm" type="button" onclick={onopen} title={'Open this ' + noun + '; your edits are saved first'}>Open</button>
  <button class="icon ghost" type="button" onclick={onclose} title="Dismiss" aria-label="Dismiss"><X size={14} /></button>
</div>

<style>
  .follow {
    position: absolute;
    z-index: 4;
    inset-block-end: 40px;
    inset-inline-start: 50%;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 8px;
    max-inline-size: min(26rem, calc(100% - 32px));
    padding: 8px 8px 8px 12px;
    background: var(--elevated);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover), 0 0 0 1px rgb(16 185 129 / 35%);
    font-size: var(--fs-13);
  }
  .icon-mark { display: inline-flex; color: light-dark(#047857, #6ee7b7); }
  p { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  p span { color: var(--muted); }
  .icon { inline-size: 28px; min-block-size: 28px; color: var(--quiet); }
  @media print { .follow { display: none; } }
</style>

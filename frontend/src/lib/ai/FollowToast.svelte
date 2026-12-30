<script lang="ts">
  import { Button, IconButton } from '../ui'
  // Preserve the current inline review until the user chooses to leave it.
  import { Presentation, Sheet, FileText, VectorSquare, PenTool, X } from '@lucide/svelte'
  import type { ItemKind } from './presence'

  let { title, kind, created, onopen, onclose }: {
    title: string
    kind: ItemKind
    created: boolean
    onopen: () => void
    onclose: () => void
  } = $props()

  const Icon = $derived(kind === 'presentation' ? Presentation : kind === 'spreadsheet' ? Sheet : kind === 'design' ? PenTool : kind === 'canvas' ? VectorSquare : FileText)
  const noun = $derived(kind === 'presentation' ? 'presentation' : kind === 'spreadsheet' ? 'spreadsheet' : kind === 'design' ? 'design' : kind === 'canvas' ? 'canvas' : 'document')

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing &&
        !document.querySelector('dialog:modal, :popover-open')) onclose()
  }
</script>

<svelte:window onkeydown={keydown} />

<div class="follow" role="status" lang="en" dir="ltr" aria-label={'AI ' + (created ? 'created' : 'used') + ' a ' + noun}>
  <span class="icon-mark" aria-hidden="true"><Icon size={15} strokeWidth={2} /></span>
  <p><span>AI {created ? 'created' : 'used'}</span> <bdi dir="auto">{title.trim() || 'Untitled'}</bdi></p>
  <Button variant="primary" size="sm" onclick={onopen} title={'Open this ' + noun + '; your edits are saved first'}>Open</Button>
  <IconButton onclick={onclose} title="Dismiss" label="Dismiss"><X size={14} /></IconButton>
</div>

<style>
  .follow {
    flex: none;
    align-self: center;
    margin-block: 6px;
    display: flex;
    align-items: center;
    gap: 8px;
    max-inline-size: min(26rem, calc(100% - 12px));
    padding-block: 8px; padding-inline: 12px 8px;
    background: var(--elevated);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  .icon-mark { display: inline-flex; color: var(--ai-green); }
  p { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  p span { color: var(--muted); }
  .follow :global(.icon) { inline-size: 28px; min-block-size: 28px; color: var(--quiet); }
  @media print { .follow { display: none; } }
</style>

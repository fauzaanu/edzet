<script module lang="ts">
  /** Observe local document input independently of saves and external edits. */
  export function watchDocumentTyping(pane: Element, setTyping: (typing: boolean) => void) {
    let idle: ReturnType<typeof setTimeout>
    function input(event: Event) {
      const field = event.target as Element
      if (!field.closest('.writing-body, .markdown-source')) return
      setTyping(true)
      clearTimeout(idle)
      idle = setTimeout(() => setTyping(false), 1200)
    }
    pane.addEventListener('input', input, { capture: true })
    return () => {
      pane.removeEventListener('input', input, { capture: true })
      clearTimeout(idle)
      setTyping(false)
    }
  }
</script>

<script lang="ts">
  import Button from '../ui/Button.svelte'
  import Select from '../ui/Select.svelte'
  import { untrack, type Snippet } from 'svelte'
  import { AlignLeft, AlignRight, ChevronDown, File, Pencil, SlidersHorizontal } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureStatus } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { presence } from '../stores/presence.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { plugins, type StatusItemEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { StudioMode } from '../plugins/editorBridge'

  /** Docs shows the counts and the direction. Slides and Sheets show plugin items only, and nothing without any. */
  let { mode = 'documents', toolsOpen = false, ontoggletools, exportMenu, formatting, actions }: {
    mode?: StudioMode
    toolsOpen?: boolean
    ontoggletools?: () => void
    exportMenu?: Snippet
    formatting?: Snippet
    actions?: Snippet
  } = $props()
  const aiLocked = $derived(presence.locking(editor.draft?.document.id).length > 0)
  const locked = $derived(editor.locked || studio.switching || aiLocked)
  const docs = $derived(mode === 'documents')

  const number = new Intl.NumberFormat('en')
  const docId = $derived(editor.draft?.document.id ?? '')
  let text = $derived(editor.draft?.document.body ?? '')
  let title = $derived(editor.draft?.document.title ?? '')
  let currentDirection = $derived(normalizeDocumentDirection(editor.draft?.document.direction))
  const items = $derived(plugins.statusItems.filter(item => plugins.offeredIn(item, mode) && plugins.isVisible(item)))
  const leftItems = $derived(items.filter(item => item.align === 'left'))
  const rightItems = $derived(items.filter(item => item.align !== 'left'))
  // A plugin item that replaces the document-stats slot shows the counts itself, so they never appear twice.
  const pluginCounts = $derived(items.some(item => item.replacesCoreSlot === 'document-stats'))

  let dock = $state<HTMLElement>()
  let typing = $state(false)
  $effect(() => {
    if (!docs || !docId || !ontoggletools || editor.pagesView) return
    const pane = dock?.previousElementSibling
    if (!pane?.matches('.writing-pane')) return
    return watchDocumentTyping(pane, value => { typing = value })
  })

  // Debounce stats & auto-direction while typing; update immediately on document switch or mount.
  let sampledText = $state(untrack(() => text))
  let sampledTitle = $state(untrack(() => title))
  let lastDocId = untrack(() => docId)
  $effect(() => {
    const id = docId
    const nextText = text
    const nextTitle = title
    if (!docs) return
    if (id !== lastDocId) {
      lastDocId = id
      sampledText = nextText
      sampledTitle = nextTitle
      return
    }
    if (nextText === sampledText && nextTitle === sampledTitle) return
    const timer = setTimeout(() => {
      sampledText = nextText
      sampledTitle = nextTitle
    }, 200)
    return () => clearTimeout(timer)
  })

  let resolvedDirection = $derived(
    currentDirection === 'auto'
      ? resolveDocumentDirection('auto', sampledText, sampledTitle)
      : currentDirection,
  )
  // Same counting rules as the Reading Stats plugin, computing only displayed metrics.
  let stats = $derived(docs && !pluginCounts ? measureStatus(sampledText) : { words: 0, characters: 0, readingMinutes: 0 })
  let countsTitle = $derived([
    number.format(stats.words) + ' ' + t(stats.words === 1 ? 'word' : 'words'),
    number.format(stats.characters) + ' ' + t(stats.characters === 1 ? 'character' : 'characters'),
    t('readingTimeTitle').replace('{n}', String(stats.readingMinutes)),
  ].join(' · '))

  const options: readonly { id: DocumentDirection; labelKey: 'directionAuto' | 'directionRTL' | 'directionLTR' }[] = [
    { id: 'auto', labelKey: 'directionAuto' },
    { id: 'rtl', labelKey: 'directionRTL' },
    { id: 'ltr', labelKey: 'directionLTR' },
  ]

  function optionTitle(id: DocumentDirection): string {
    if (id === 'auto') return t('directionAutoTitle').replace('{dir}', resolvedDirection.toUpperCase())
    return t(id === 'rtl' ? 'directionRTLTitle' : 'directionLTRTitle')
  }

  function setDirection(next: DocumentDirection) {
    if (locked || currentDirection === next) return
    editor.editDocument({ direction: next as ModelDirection })
    void editor.flush()
  }
</script>

{#snippet statusItem(item: StatusItemEntry)}
  {@const Icon = item.icon ? resolvePluginIcon(item.icon) : null}
  {#if item.onClick}
    <Button variant="plain" class="status-item" aria-label={item.text} title={item.tooltip || item.text} onclick={() => plugins.runStatusItem(item)}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </Button>
  {:else}
    <span class="status-item" title={item.tooltip || item.text}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </span>
  {/if}
{/snippet}

{#snippet pluginSlots()}
  {#if leftItems.length}
    <span class="status-slot left">{#each leftItems as item (item.key)}{@render statusItem(item)}{/each}</span>
  {/if}
  {#if rightItems.length}
    <span class="status-slot right">{#each rightItems as item (item.key)}{@render statusItem(item)}{/each}</span>
  {/if}
{/snippet}

{#if docs || items.length}
  <footer class="studio-status" class:docs bind:this={dock}>
    {#if docs}
      {#if toolsOpen}
        <div id="document-tools" role="group" aria-label="Document tools">
          {#if editor.view === 'editing' && !aiLocked}{@render formatting?.()}{/if}
          <div class="document-actions">
            {@render actions?.()}
            {#if !editor.pagesView && !aiLocked}
              <Button variant="ghost" class="page-mode" aria-label="Page mode" aria-pressed={editor.pageMode}
                title={editor.pageMode ? 'Turn off page mode' : 'Turn on page mode'}
                onpointerdown={event => event.preventDefault()} onclick={() => editor.togglePageMode()}>
                <File size={14} strokeWidth={1.75} aria-hidden="true" />Page mode
              </Button>
            {/if}
            {@render exportMenu?.()}
          </div>
        </div>
      {/if}
      <div class="capsule" class:typing>
        {#if ontoggletools}
          <span class="choice view">
            <Pencil size={15} aria-hidden="true" />
            <Select class="document-view" aria-label="Document view" title="Document view" value={aiLocked ? 'reading' : editor.view}
              onchange={event => { editor.view = event.currentTarget.value as typeof editor.view }}
              disabled={aiLocked || studio.switching || editor.inlinePaused}>
              <option value="reading">Reading</option>
              <option value="editing">Editing</option>
              <option value="source">Source</option>
            </Select>
            <ChevronDown size={12} aria-hidden="true" />
          </span>
          <Button variant="ghost" class="tools-toggle" aria-label="Document tools" aria-expanded={toolsOpen}
            aria-controls={toolsOpen ? 'document-tools' : undefined} title={toolsOpen ? 'Hide document tools' : 'Document tools, Page mode and Export'}
            onpointerdown={event => event.preventDefault()} onclick={ontoggletools}>
            <SlidersHorizontal size={16} strokeWidth={1.75} aria-hidden="true" /><span class="tools-label">Tools</span>
          </Button>
        {:else}
          {@render exportMenu?.()}
        {/if}
        {#if !pluginCounts}
          <span class="counts" title={countsTitle} aria-label={countsTitle}>{number.format(stats.words)}w</span>
        {/if}
        {#if items.length}
          <div class="extensions">{@render pluginSlots()}</div>
        {/if}
        <span class="choice direction">
          {#if resolvedDirection === 'rtl'}<AlignRight size={16} aria-hidden="true" />{:else}<AlignLeft size={16} aria-hidden="true" />{/if}
          <Select aria-label={t('documentDirection')} title={optionTitle(currentDirection)} value={currentDirection}
            disabled={locked || editor.pagesView} onchange={event => setDirection(normalizeDocumentDirection(event.currentTarget.value))}>
            {#each options as option (option.id)}
              <option value={option.id} title={optionTitle(option.id)}>{t(option.labelKey)}</option>
            {/each}
          </Select>
          <ChevronDown size={12} aria-hidden="true" />
        </span>
      </div>
    {:else}
      {@render pluginSlots()}
    {/if}
  </footer>
{/if}

<style>
  /* Overlap only the capsule. The optional tools take their own space, so
     the scroll clearance stays the same when formatting wraps in a split. */
  .studio-status.docs {
    position: relative;
    z-index: var(--z-dock);
    flex: none;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    margin-block-start: calc(-1 * var(--dock-overlap, 0px));
    padding-block-end: 16px;
    container: status / inline-size;
    font-size: var(--fs-13);
    pointer-events: none;
  }
  .capsule, #document-tools {
    display: flex;
    align-items: center;
    pointer-events: auto;
    background: var(--glass);
    backdrop-filter: saturate(140%) blur(14px);
    box-shadow: var(--raise-popover);
  }
  .capsule {
    --inset: 10px;
    gap: 5px;
    max-inline-size: calc(100% - 24px);
    padding: 7px 11px;
    border-radius: var(--r-full);
    font-weight: 500;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  @media (prefers-reduced-motion: no-preference) {
    .capsule { transition: opacity .32s var(--ease); }
    .capsule.typing { opacity: .32; }
  }
  .capsule:is(:hover, :focus-within, :has(:open, [aria-expanded="true"])),
  :global(.app:has(:popover-open, [role="menu"]:not([popover]))) .capsule,
  #document-tools + .capsule {
    opacity: 1;
    transition: none;
  }
  .choice { --ui-select-gap: 13px; display: inline-flex; position: relative; flex: none; align-items: center; }
  .choice > :global(svg) { position: absolute; pointer-events: none; }
  .choice > :global(svg:first-child) { inset-inline-start: var(--inset); color: var(--muted); }
  .view > :global(svg:first-child) { color: var(--accent); }
  .choice > :global(svg:last-child) { inset-inline-end: var(--inset); }
  .choice:has(:disabled) > :global(svg) { color: var(--quiet); }
  .choice :global(.ui-select), .capsule :global(button.tools-toggle) {
    flex: none;
    block-size: var(--h-control);
    padding: 0 var(--inset);
    border: 0;
    border-radius: var(--r-full);
    font: inherit;
    color: var(--ink);
    background: transparent;
  }
  .choice :global(.ui-select) {
    padding-inline: calc(var(--inset) + var(--ui-icon-size) + 6px) calc(var(--inset) + 12px * var(--ui-icon-scale) + 6px);
  }
  .view :global(.ui-select) { font-weight: 600; }
  .choice :global(.ui-select:disabled) { color: var(--quiet); }
  .capsule :global(button.tools-toggle) { gap: 7px; }
  .choice :global(.ui-select:hover:enabled), .capsule :global(button.tools-toggle:hover) { background: var(--hover); }
  .choice :global(.ui-select:is(:focus-visible, [aria-expanded="true"])), .capsule :global(button.tools-toggle:is(:focus-visible, [aria-expanded="true"])) {
    color: var(--accent);
    background: var(--selection);
  }
  .counts {
    margin-inline: 6px;
    padding-inline: 16px;
    border-inline: 1px solid var(--field-line);
    line-height: 1.23;
    color: var(--muted);
    font-weight: 430;
  }
  .extensions {
    display: flex;
    align-items: center;
    gap: 8px;
    min-inline-size: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .extensions :global(.status-slot) { flex: none; }
  /* Scale the breakpoints with the interface font in narrow splits. */
  @container status (max-width: 40em) {
    .capsule { gap: 2px; }
    .capsule:has(.extensions) .tools-label { display: none; }
    .counts { padding-inline: 14px; }
  }
  @container status (max-width: 31.25em) {
    .capsule { --inset: 7px; padding-inline: 6px; }
    .counts { margin-inline: 2px; padding-inline: 10px; }
  }
  @container status (max-width: 29em) {
    .capsule .tools-label { display: none; }
    .capsule { --inset: 5px; }
    .counts { padding-inline: 6px; }
  }
  @container status (max-width: 25em) {
    .choice > :global(svg:first-child) { display: none; }
    .choice :global(.ui-select) { padding-inline-start: var(--inset); }
  }
  #document-tools {
    max-inline-size: calc(100% - 24px);
    flex-wrap: wrap;
    justify-content: center;
    gap: 4px 8px;
    padding: 6px 9px;
    border-radius: var(--r-card);
  }
  #document-tools :global(.document-formats), .document-actions {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 1px;
    flex-wrap: wrap;
  }
  #document-tools :global(.document-formats > button), .document-actions :global(> button) {
    min-block-size: 27px;
    min-inline-size: 27px;
    padding: 0 5px;
    color: var(--muted);
    border-radius: var(--r-chip);
    font-size: var(--fs-12);
  }
  #document-tools :global(.document-formats > button), .document-actions :global(> button.icon) { inline-size: 27px; }
  #document-tools :global(.document-formats > button:nth-child(7)),
  #document-tools :global(.document-formats > button:last-child),
  .document-actions :global(> button:nth-child(3)),
  .document-actions :global(> button:nth-child(5)) { margin-inline-start: 6px; }
  #document-tools :global(button[aria-pressed="true"]) { color: var(--accent); background: var(--selection); }
  #document-tools :global(button:hover:enabled) { color: var(--ink); }
  @container status (max-width: 760px) {
    #document-tools { flex-direction: column; }
  }
  @container status (max-width: 422px) {
    #document-tools :global(.document-formats > button) { inline-size: 24px; min-inline-size: 24px; padding: 0; }
  }
  @container status (max-width: 378px) {
    #document-tools :global(.document-formats) { display: grid; grid-template-columns: repeat(7, 27px); }
    #document-tools :global(.document-formats > button:nth-child(7)),
    #document-tools :global(.document-formats > button:last-child) { margin-inline-start: 0; }
  }
  @media print {
    .studio-status.docs { display: none; }
  }
</style>

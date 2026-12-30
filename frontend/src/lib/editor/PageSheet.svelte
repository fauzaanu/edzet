<script lang="ts">
  import { Button } from '../ui'
  import { appearance } from '../appearance/index.svelte'
  import type { Snippet } from 'svelte'
  import type { Layout } from '../docmodel/layout'
  import { borderCSS, canonicalLength, parseBorder, parseColor, parseLengthText } from '../docmodel/values'

  interface BandSlots { style?: string; start?: string; center?: string; end?: string; rule?: boolean }
  interface WatermarkView { text?: string; color?: string; opacity?: number; angle?: number; size?: string }

  let { layout = null, hasPageSetup, direction, title = '', headerSlots = null, footerSlots = null, watermark = null, onOpenSetup, children }: {
    layout?: Layout | null
    hasPageSetup: boolean
    direction?: 'rtl' | 'ltr'
    title?: string
    headerSlots?: BandSlots | null
    footerSlots?: BandSlots | null
    watermark?: WatermarkView | null
    onOpenSetup?: (tab: 'page' | 'header') => void
    children: Snippet
  } = $props()

  /** Twips to CSS pixels (1in = 1440 twips = 96px). */
  const px = (twips: number | undefined) => (twips ?? 0) / 15

  let available = $state(0)
  const page = $derived(hasPageSetup ? layout?.page ?? null : null)
  const pageWidth = $derived(px(page?.width) || 794)
  // Keep the physical size by default. A wider reading preference can also
  // expand the on-screen paper, leaving the document's page setup intact.
  const preferred = $derived(appearance.modified('document-width') ? appearance.value('document-width') : pageWidth)
  const scale = $derived(available > 0 ? Math.min(preferred, available) / pageWidth : 1)
  const side = (twips: number | undefined) => `${Math.round(px(twips) * scale * 100) / 100}px`

  const frame = $derived.by(() => {
    const border = page?.border
    const line = border ? parseBorder(border.line) : null
    if (!border || !line || line.none) return null
    return { line: borderCSS(line), offset: side(border.offset ?? 0) }
  })

  const mark = $derived.by(() => {
    const text = watermark?.text?.trim()
    if (!text) return null
    const length = watermark?.size ? parseLengthText(watermark.size) ?? canonicalLength(watermark.size) : null
    const size = length && length.unit === 'tw' ? px(length.v) : 128
    return {
      text,
      color: (watermark?.color && parseColor(watermark.color)) || '#888888',
      opacity: Math.min(1, Math.max(0, watermark?.opacity ?? 0.15)),
      angle: Math.min(90, Math.max(-90, watermark?.angle ?? -35)),
      size: `${Math.round(size * scale)}px`,
    }
  })

  /** Fields the preview can fill in; the rest stay as written. */
  function preview(text: string | undefined): string {
    return (text ?? '').replaceAll('{title}', title).replaceAll('{pages}', '1').replaceAll('{page}', '1')
  }
  const filled = (slots: BandSlots | null) => !!(slots && (slots.start || slots.center || slots.end))
</script>

{#snippet band(kind: 'header' | 'footer', slots: BandSlots | null)}
  <Button variant="plain" class={['band', kind, { rule: slots?.rule, empty: !filled(slots) }]}
    style="min-block-size: {side(kind === 'header' ? page?.margins.top : page?.margins.bottom)};
      padding-block-start: {kind === 'header' ? side(page?.margins.header) : 0};
      padding-block-end: {kind === 'footer' ? side(page?.margins.footer) : 0}"
    aria-label={kind === 'header' ? 'Edit header' : 'Edit footer'}
    title={kind === 'header' ? 'Edit header' : 'Edit footer'}
    onclick={() => onOpenSetup?.('header')}>
    {#if filled(slots)}
      <span class="slots" dir={direction} style={slots?.style}>
        <span class="slot start" dir="auto">{preview(slots?.start)}</span>
        <span class="slot center" dir="auto">{preview(slots?.center)}</span>
        <span class="slot end" dir="auto">{preview(slots?.end)}</span>
      </span>
    {:else}
      <span class="hint" dir="ltr" lang="en">{kind === 'header' ? 'Header' : 'Footer'}</span>
    {/if}
  </Button>
{/snippet}

{#if page}
  <div class="page-fit" bind:clientWidth={available}>
    <div class="page-sheet" dir={direction}
      style:inline-size="{Math.round(pageWidth * scale * 100) / 100}px"
      style:min-block-size="{Math.round(px(page.height) * scale)}px"
      style:background={page.background || undefined}
      style:padding-inline-start={side(page.margins.start + (page.margins.gutter ?? 0))}
      style:padding-inline-end={side(page.margins.end)}>
      {#if frame}
        <div class="frame" aria-hidden="true" style:inset={frame.offset} style:border={frame.line}></div>
      {/if}
      {#if mark}
        <div class="watermark" aria-hidden="true">
          <div class="watermark-view">
            <span dir="auto" style:color={mark.color} style:opacity={mark.opacity} style:font-size={mark.size}
              style:rotate="{mark.angle}deg">{mark.text}</span>
          </div>
        </div>
      {/if}
      {@render band('header', headerSlots)}
      <div class="page-body" class:middle={page.verticalAlign === 'center'} class:bottom={page.verticalAlign === 'bottom'}>
        <div class="page-flow">{@render children()}</div>
      </div>
      {@render band('footer', footerSlots)}
    </div>
  </div>
{:else}
  <div class="page-plain">{@render children()}</div>
{/if}

<style>
  /* No page setup: the wrapper leaves no box, so the canvas looks as it always has. */
  .page-plain { display: contents; }

  /* A configured page supplies its own margins and physical paper edge. */
  @media screen {
    :global(.writing-pane:not(.seamless) .sheet):has(.page-fit) { padding: 0; background: transparent; box-shadow: none; }
    :global(.writing-pane:not(.seamless)) .page-sheet { color-scheme: light; }
    /* Flatten the paper without remounting editable blocks or losing the caret. */
    :global(.seamless) .page-sheet { display: contents; color: inherit; --page-ink: var(--ink); }
    :global(.seamless) .page-fit, :global(.seamless) .page-body, :global(.seamless) .page-flow { display: contents; }
    :global(.seamless) .page-sheet > :global(.band),
    :global(.seamless) .frame, :global(.seamless) .watermark { display: none; }
  }
  .page-fit { inline-size: 100%; min-inline-size: 0; }
  .page-sheet {
    position: relative;
    display: flex;
    flex-direction: column;
    max-inline-size: 100%;
    margin-inline: auto;
    border-radius: var(--r-paper);
    /* Paged documents use print ink and the layout's explicit fills. */
    background: var(--control-white);
    /* ui-ignore color -- Match the document ink used by the print renderer. */
    color: #111;
    box-shadow: var(--paper-shadow);
  }
  .page-body { position: relative; flex: 1 1 auto; display: flex; flex-direction: column; min-inline-size: 0; }
  .page-body.middle { justify-content: center; }
  .page-body.bottom { justify-content: flex-end; }
  .page-flow { min-inline-size: 0; }

  .frame { position: absolute; border-radius: 0; pointer-events: none; }

  .watermark { position: absolute; inset: 0; overflow: clip; pointer-events: none; user-select: none; }
  .watermark-view {
    position: sticky;
    inset-block-start: 0;
    display: grid;
    place-items: center;
    block-size: min(100%, 80vh);
  }
  .watermark span { max-inline-size: 100%; font-weight: 700; line-height: 1; white-space: nowrap; }

  .page-sheet > :global(.band) {
    color-scheme: light;
    justify-content: center;
    position: relative;
    display: flex;
    inline-size: 100%;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: inherit;
    font-size: var(--fs-12);
    font-weight: 400;
    white-space: normal;
    opacity: .8;
    transition: opacity 120ms var(--ease);
  }
  .page-sheet > :global(.band.header) { align-items: flex-start; }
  .page-sheet > :global(.band.footer) { align-items: flex-end; }
  .page-sheet > :global(.band:hover:enabled), .page-sheet > :global(.band:focus-visible) {
    background: linear-gradient(to bottom, transparent, color-mix(in srgb, var(--accent-tint) 50%, transparent)); opacity: 1;
  }
  .page-sheet > :global(.band.footer:hover:enabled), .page-sheet > :global(.band.footer:focus-visible) { background: linear-gradient(to top, transparent, color-mix(in srgb, var(--accent-tint) 50%, transparent)); }
  .page-sheet > :global(.band:focus-visible) { outline: none; }
  .page-sheet > :global(.band::before) {
    content: '';
    position: absolute;
    inset-inline: 0;
    block-size: 7px;
    border-inline: 1px solid transparent;
    transition: border-color 120ms var(--ease);
  }
  .page-sheet > :global(.band.header::before) { inset-block-end: 0; }
  .page-sheet > :global(.band.footer::before) { inset-block-start: 0; }
  .page-sheet > :global(.band:is(:hover:enabled, :focus-visible)::before) { border-color: var(--field-line); }
  .page-sheet > :global(.band::after) {
    content: '';
    position: absolute;
    inset-inline: 0;
    border-block-start: 1px dashed transparent;
    transition: border-color 120ms var(--ease);
  }
  .page-sheet > :global(.band.header::after) { inset-block-end: 0; }
  .page-sheet > :global(.band.footer::after) { inset-block-start: 0; }
  .page-sheet > :global(.band:hover:enabled::after), .page-sheet > :global(.band:focus-visible::after) { border-block-start-color: var(--accent); }
  .page-sheet > :global(.band.rule::after) { border-block-start: 1px solid color-mix(in srgb, currentColor 45%, transparent); }

  .slots { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, auto) minmax(0, 1fr); align-items: baseline; gap: 12px; inline-size: 100%; }
  .slot { min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .slot.start { text-align: start; }
  .slot.center { text-align: center; }
  .slot.end { text-align: end; }
  .slots[dir] .slot.start { justify-self: start; }
  .slots[dir] .slot.end { justify-self: end; }
  .hint {
    color: var(--accent); font: 500 var(--fs-11)/18px var(--ui-font); opacity: 0;
    transition: opacity 120ms var(--ease);
  }
  .page-sheet > :global(.band.empty:hover:enabled .hint), .page-sheet > :global(.band.empty:focus-visible .hint) { opacity: 1; }

  @media (prefers-reduced-motion: reduce) {
    .page-sheet > :global(.band), .page-sheet > :global(.band::before), .page-sheet > :global(.band::after), .hint { transition: none; }
  }
  @media print {
    .page-fit { overflow: visible; padding: 0; }
    .page-sheet { inline-size: auto !important; min-block-size: 0 !important; padding: 0 !important; box-shadow: none; background: none !important; }
    .page-sheet > :global(.band), .frame, .watermark { display: none; }
  }
</style>

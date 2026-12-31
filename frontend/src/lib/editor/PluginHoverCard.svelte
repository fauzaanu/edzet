<script lang="ts" module>
  import type { PlacedHoverCard } from '../plugins/runtime.svelte'

  export interface HoverCardBadge {
    label: string
    tone?: 'neutral' | 'accent' | 'warn' | 'danger' | 'success'
  }

  export interface HoverCardPhraseAlt {
    original: string
    replacement: string
    register?: string
    reason?: string
    run: () => void | Promise<void>
  }

  export interface HoverCardData extends PlacedHoverCard {
    subtitle?: string
    badges?: HoverCardBadge[]
    meaningDv?: string
    meaningEn?: string
    note?: string
    example?: string
    diff?: { original: string; replacement: string }
    alternatives?: HoverCardPhraseAlt[]
    busy?: boolean
    busyLabel?: string
    onStop?: () => void
    pinned?: boolean
    error?: string
  }
</script>

<script lang="ts">
  import { winTitleBarHeight } from '../core/winChrome'
  import { Button } from '../ui'
  // The card a plugin or Dhivehi hover provider shows beside the pointer.
  // When actions, phrase alternatives, or an active AI lookup are present it
  // becomes interactive so the pointer can move in without collapsing the card.
  import { LoaderCircle, Square } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import { browserFeature } from '../browser/feature.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { showInTopLayer } from './slash'

  let {
    id,
    card,
    x,
    y,
    onpointerenter,
    onpointerleave,
  }: {
    id: string
    /** Its HTML was sanitized by the plugin runtime. */
    card: HoverCardData
    /** The pointer, in viewport coordinates. */
    x: number
    y: number
    onpointerenter?: () => void
    onpointerleave?: () => void
  } = $props()

  const THAANA_RE = /[\u0780-\u07B1]/
  const isRtl = (text: string) => THAANA_RE.test(text)

  let width = $state(0)
  let height = $state(0)
  let viewportWidth = $state(window.innerWidth)
  let viewportHeight = $state(window.innerHeight)
  const interactive = $derived(
    Boolean(card.actions?.length || card.alternatives?.length || card.busy || card.pinned),
  )
  const left = $derived(Math.max(8, Math.min(x - width / 2, viewportWidth - width - 8)))
  // Below the pointer, or above it when there is no room below.
  const top = $derived(y + 12 + height <= viewportHeight - 8 || y - 10 - height < winTitleBarHeight + 8
    ? Math.min(y + 12, Math.max(8, viewportHeight - height - 8))
    : Math.max(8, y - 10 - height))

  $effect(() => {
    if (!browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })
</script>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  class="plugin-hover-card"
  class:interactive
  class:pinned={Boolean(card.pinned)}
  {id}
  role={interactive ? 'dialog' : 'tooltip'}
  aria-label={interactive ? (card.title || 'Dictionary lookup') : undefined}
  dir="ltr"
  lang="en"
  popover="manual"
  use:showInTopLayer
  bind:offsetWidth={width}
  bind:offsetHeight={height}
  style:inset-inline-start={left + 'px'}
  style:top={Math.max(winTitleBarHeight + 8, top) + 'px'}
  onpointerenter={() => onpointerenter?.()}
  onpointerleave={() => onpointerleave?.()}
  onpointerdown={event => { if (interactive) event.stopPropagation() }}
>
  <div class="card-body">
    {#if card.title || card.subtitle}
      <header class="card-head">
        {#if card.title}<strong class="card-title" dir="auto">{card.title}</strong>{/if}
        {#if card.subtitle}<span class="card-subtitle" dir="auto">{card.subtitle}</span>{/if}
      </header>
    {/if}

    {#if card.badges?.length}
      <div class="card-badges" dir="ltr">
        {#each card.badges as badge, idx (badge.label + ':' + idx)}
          <span class="card-badge" data-tone={badge.tone ?? 'neutral'}>{badge.label}</span>
        {/each}
      </div>
    {/if}

    {#if card.diff}
      {@const rtlDiff = isRtl(card.diff.original) || isRtl(card.diff.replacement)}
      <div class="card-diff" dir={rtlDiff ? 'rtl' : 'ltr'}>
        <del dir="auto">{card.diff.original}</del>
        <span class="diff-arrow" dir="ltr" aria-hidden="true">{rtlDiff ? '←' : '→'}</span>
        <ins dir="auto">{card.diff.replacement}</ins>
      </div>
    {/if}

    {#if card.meaningDv}
      <p class="meaning-dv" dir="rtl">{card.meaningDv}</p>
    {/if}
    {#if card.meaningEn}
      <p class="meaning-en" dir="ltr">{card.meaningEn}</p>
    {/if}
    {#if card.note}
      <p class="card-note" dir="auto">{card.note}</p>
    {/if}
    {#if card.example}
      <p class="card-example" dir="auto">{card.example}</p>
    {/if}

    {#if card.text}<p dir="auto">{card.text}</p>{/if}
    {#if card.html}<div class="card-html" dir="auto">{@html card.html}</div>{/if}

    {#if card.error}
      <p class="card-error" role="alert" dir="ltr">{card.error}</p>
    {/if}

    {#if card.busy}
      <div class="card-busy" role="status" aria-live="polite" dir="ltr">
        <span class="busy-left">
          <LoaderCircle size={13} strokeWidth={2} class="spin-icon" />
          <span>{card.busyLabel || 'Explaining…'}</span>
        </span>
        {#if card.onStop}
          <Button variant="plain" class="hover-action stop-btn" onclick={() => card.onStop?.()}>
            <Square size={10} strokeWidth={2.2} />Stop
          </Button>
        {/if}
      </div>
    {/if}

    {#if card.alternatives?.length}
      <div class="card-alts" dir="ltr">
        <span class="alts-label">Replace phrase</span>
        <div class="alts-list">
          {#each card.alternatives as alt, idx (alt.original + ':' + alt.replacement + ':' + idx)}
            {@const rtlAlt = isRtl(alt.original) || isRtl(alt.replacement)}
            <Button variant="plain" class="phrase-alt-btn"
              dir={rtlAlt ? 'rtl' : 'ltr'}
              title={[alt.register, alt.reason].filter(Boolean).join(' · ') || 'Replace phrase'}
              onclick={() => void alt.run()}
            >
              <span class="alt-orig" dir="auto">{alt.original}</span>
              <span class="alt-arrow" dir="ltr" aria-hidden="true">{rtlAlt ? '←' : '→'}</span>
              <span class="alt-repl" dir="auto">{alt.replacement}</span>
            </Button>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  {#if card.actions?.length}
    <div class="card-actions" dir="ltr">
      {#each card.actions as action}
        <Button variant="plain" class={['hover-action', { primary: action.kind === 'primary' }]}
          dir="auto"
          onclick={() => void action.run()}
        >
          {action.label}
        </Button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .plugin-hover-card {
    position: fixed;
    inset: auto;
    margin: 0;
    inline-size: max-content;
    min-inline-size: 200px;
    max-inline-size: min(380px, calc(100vw - 16px));
    max-block-size: min(400px, calc(100vh - var(--win-titlebar-h, 0px) - 16px));
    padding: 10px 12px;
    overflow: hidden;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font, inherit);
    font-size: var(--fs-13);
    line-height: 1.45;
    pointer-events: none;
    user-select: none;
  }
  .plugin-hover-card.interactive {
    pointer-events: auto;
  }
  .plugin-hover-card:popover-open {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .card-body {
    display: flex;
    flex-direction: column;
    gap: 6px;
    overflow-y: auto;
    min-block-size: 0;
    user-select: text;
  }
  .card-body > * {
    flex: none;
    min-inline-size: 0;
  }
  .card-head {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 6px;
  }
  .card-title {
    font-size: var(--fs-15);
    font-weight: 600;
    text-align: start;
    overflow-wrap: anywhere;
  }
  .card-subtitle {
    color: var(--muted);
    font-size: var(--fs-12);
    overflow-wrap: anywhere;
  }
  .card-badges {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .card-badge {
    padding: 1px 7px;
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--muted);
    font-size: var(--fs-11);
    font-weight: 500;
    line-height: 1.4;
  }
  .card-badge[data-tone='accent'] {
    background: var(--accent-tint);
    color: var(--accent);
  }
  .card-badge[data-tone='success'] {
    background: var(--success-tint);
    color: var(--success);
  }
  .card-badge[data-tone='warn'] {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .card-badge[data-tone='danger'] {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .card-diff {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px;
    padding: 6px 8px;
    border-radius: var(--r-control);
    background: var(--surface);
    font-size: var(--fs-13);
  }
  .card-diff del {
    color: var(--muted);
    text-decoration: line-through;
  }
  .card-diff ins {
    color: var(--ink);
    font-weight: 600;
    text-decoration: none;
    background: var(--accent-tint);
    padding: 0 4px;
    border-radius: var(--r-paper);
  }
  .diff-arrow {
    color: var(--quiet);
    font-size: var(--fs-12);
  }
  .meaning-dv {
    margin: 0;
    font-size: var(--fs-13);
    line-height: 1.6;
    text-align: start;
    overflow-wrap: anywhere;
  }
  .meaning-en {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    text-align: start;
    overflow-wrap: anywhere;
  }
  .card-note {
    margin: 0;
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    text-align: start;
    overflow-wrap: anywhere;
  }
  .card-example {
    margin: 0;
    padding: 5px 8px;
    border-radius: var(--r-chip);
    background: var(--hover);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.5;
    text-align: start;
    overflow-wrap: anywhere;
  }
  p {
    margin: 0;
    text-align: start;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .card-html {
    text-align: start;
    overflow-wrap: anywhere;
  }
  .card-html :global(:is(img, video, svg)) {
    max-inline-size: 100%;
    block-size: auto;
  }
  .card-html :global(:first-child) { margin-block-start: 0; }
  .card-html :global(:last-child) { margin-block-end: 0; }
  .card-error {
    margin: 0;
    padding: 5px 8px;
    border-radius: var(--r-control);
    background: var(--danger-tint);
    color: var(--danger);
    font-size: var(--fs-12);
  }
  .card-busy {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 8px;
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .busy-left {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .busy-left :global(.spin-icon) {
    animation: hover-spin 1s linear infinite;
  }
  @keyframes hover-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .busy-left :global(.spin-icon) { animation: none; }
  }
  .card-alts {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding-block-start: 2px;
  }
  .alts-label {
    font-size: var(--fs-11);
    font-weight: 600;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }
  .alts-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .alts-list :global(.phrase-alt-btn) {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: flex-start;
    gap: 5px;
    min-block-size: 28px;
    padding: 4px 9px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 1.35;
    text-align: start;
    white-space: normal;
    cursor: pointer;
    outline: none;
  }
  .alts-list :global(.phrase-alt-btn:hover) {
    background: var(--pill);
    border-color: var(--accent);
  }
  .alt-orig {
    color: var(--muted);
  }
  .alt-arrow {
    color: var(--quiet);
  }
  .alt-repl {
    color: var(--ink);
    font-weight: 600;
  }
  .card-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    padding-block-start: 7px;
    border-block-start: 1px solid var(--line);
    flex: none;
  }
  .plugin-hover-card :global(.hover-action) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-block-size: 24px;
    padding: 3px 9px;
    border: 1px solid var(--line);
    border-radius: var(--r-full);
    background: var(--pill);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    line-height: 1.25;
    cursor: pointer;
    outline: none;
  }
  .plugin-hover-card :global(.hover-action:hover) {
    background: var(--surface);
    border-color: var(--muted);
  }
  .plugin-hover-card :global(.hover-action.primary) {
    background: var(--primary, var(--accent-solid));
    border-color: var(--primary, var(--accent-solid));
    color: var(--on-accent);
  }
  .plugin-hover-card :global(.hover-action.primary:hover) {
    filter: brightness(0.95);
  }
  .plugin-hover-card :global(.hover-action.stop-btn) {
    min-block-size: 22px;
    padding: 2px 8px;
  }
  @media print { .plugin-hover-card { display: none; } }
</style>

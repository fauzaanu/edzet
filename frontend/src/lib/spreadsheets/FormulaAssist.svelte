<script lang="ts">
  import { Button } from '../ui'
  import {
    formatParam,
    type AutocompleteContext,
    type FormulaParam,
    type SignatureContext,
  } from './formulaCatalog'

  let {
    autocomplete = null,
    signature = null,
    activeIndex = 0,
    onselect,
    onhover,
  }: {
    autocomplete: AutocompleteContext | null
    signature: SignatureContext | null
    activeIndex: number
    onselect: (fnName: string) => void
    onhover?: (index: number) => void
  } = $props()

  let listEl = $state<HTMLDivElement>()

  function highlightedParamIndex(params: FormulaParam[], activeParamIndex: number): number {
    if (params.length === 0) return -1
    if (activeParamIndex < params.length) return activeParamIndex
    return params.findIndex(param => param.name.includes('...'))
  }

  const activeParam = $derived(
    signature ? highlightedParamIndex(signature.entry.params, signature.activeParamIndex) : -1,
  )

  const visible = $derived(!!signature || (!!autocomplete && autocomplete.matches.length > 0))

  $effect(() => {
    const idx = activeIndex
    if (!listEl || !autocomplete?.matches.length) return
    const item = listEl.querySelector<HTMLElement>(`[data-option-index="${idx}"]`)
    item?.scrollIntoView({ block: 'nearest' })
  })
</script>

{#if visible}
  <div
    class="formula-assist"
    class:has-list={!!autocomplete?.matches.length}
    dir="ltr"
    lang="en"
    role="region"
    aria-label="Formula assistant"
  >
    {#if signature}
      <div class="assist-sig" class:with-divider={!!autocomplete?.matches.length}>
        <div class="sig-top">
          <code class="sig-expr">
            <span class="sig-fn">{signature.entry.name}</span><span class="sig-punct">(</span>{#each signature.entry.params as param, i (param.name + i)}{#if i > 0}<span class="sig-punct">{', '}</span>{/if}<span class="sig-param" class:active={i === activeParam}>{formatParam(param)}</span>{/each}<span class="sig-punct">)</span>
          </code>
          <span class="cat-pill">{signature.entry.category}</span>
        </div>
        <p class="sig-summary">{signature.entry.summary}</p>
      </div>
    {/if}

    {#if autocomplete && autocomplete.matches.length > 0}
      <div
        bind:this={listEl}
        class="assist-list"
        role="listbox"
        aria-label="Matching spreadsheet functions"
      >
        {#each autocomplete.matches as entry, idx (entry.name)}
          <Button variant="plain" class={['assist-item', idx === activeIndex && 'active']}
            role="option"
            aria-selected={idx === activeIndex}
            data-option-index={idx}
            onmousedown={event => {
              event.preventDefault()
              onselect(entry.name)
            }}
            onmouseenter={() => onhover?.(idx)}
          >
            <span class="assist-head">
              <span class="fn-name">{entry.name}</span>
              <span class="fn-sig">({entry.params.map(formatParam).join(', ')})</span>
              <span class="cat-pill">{entry.category}</span>
            </span>
            <span class="fn-summary">{entry.summary}</span>
          </Button>
        {/each}
      </div>
      <div class="assist-foot" aria-hidden="true">
        <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
        <span><kbd>Tab</kbd> or <kbd>Enter</kbd> insert</span>
        <span><kbd>Esc</kbd> close</span>
      </div>
    {/if}
  </div>
{/if}

<style>
  .formula-assist {
    position: absolute;
    inset-block-start: calc(100% + 4px);
    inset-inline-start: 0;
    z-index: var(--ui-popup-layer);
    display: flex;
    flex-direction: column;
    inline-size: max-content;
    min-inline-size: min(22rem, 100%);
    max-inline-size: min(38rem, calc(100cqi - 16px), 100%);
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-family: var(--ui-font);
    overflow: hidden;
  }

  .formula-assist.has-list {
    inline-size: min(34rem, 100%);
    min-inline-size: min(24rem, 100%);
  }

  .assist-sig {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 9px 12px;
  }

  .assist-sig.with-divider {
    background: var(--chrome);
    border-block-end: 1px solid var(--line);
  }

  .sig-top {
    display: flex;
    align-items: flex-start;
    flex-wrap: nowrap;
    gap: 10px;
  }

  .sig-expr {
    flex: 1 1 auto;
    min-inline-size: 0;
    font: 500 var(--fs-12)/1.55 var(--mono-font);
    color: var(--muted);
    overflow-wrap: break-word;
  }

  .sig-fn {
    color: var(--ink);
    font-weight: 700;
  }

  .sig-punct {
    color: var(--quiet);
  }

  .sig-param {
    color: var(--muted);
    transition: background-color 100ms ease, color 100ms ease;
  }

  .sig-param.active {
    display: inline;
    padding: 0 4px;
    border-radius: var(--r-option);
    background: var(--accent-tint);
    color: var(--accent);
    font-weight: 700;
  }

  .sig-summary {
    margin: 0;
    font-size: var(--fs-12);
    line-height: 1.4;
    color: var(--muted);
  }

  .assist-list {
    display: flex;
    flex-direction: column;
    gap: 1px;
    max-block-size: 264px;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px;
  }

  .assist-list :global(.assist-item) {
    flex: none;
    display: flex;
    flex-direction: column;
    align-items: stretch;
    justify-content: flex-start;
    gap: 2px;
    inline-size: 100%;
    min-block-size: 0;
    padding: 6px 9px;
    border: 0;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--ink);
    text-align: start;
    white-space: normal;
    font-weight: 400;
    line-height: 1.35;
    cursor: pointer;
  }

  .assist-list :global(.assist-item:hover) {
    background: var(--hover);
  }

  .assist-list :global(.assist-item.active),
  .assist-list :global(.assist-item.active:hover) {
    background: var(--selection);
  }

  .assist-head {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }

  .fn-name {
    flex: none;
    font: 700 var(--fs-13)/1.3 var(--mono-font);
    color: var(--ink);
    letter-spacing: -0.01em;
  }

  .assist-list :global(.assist-item.active .fn-name) {
    color: var(--accent);
  }

  .fn-sig {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font: 400 var(--fs-11)/1.3 var(--mono-font);
    color: var(--quiet);
  }

  .cat-pill {
    flex: none;
    margin-inline-start: auto;
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--pill);
    color: var(--muted);
    font-family: var(--ui-font);
    font-size: var(--fs-11);
    font-weight: 500;
    line-height: 1.45;
    white-space: nowrap;
  }

  .assist-list :global(.assist-item.active .cat-pill) {
    background: color-mix(in srgb, var(--accent-solid) 15%, transparent);
    color: var(--accent);
  }

  .fn-summary {
    display: block;
    font-size: var(--fs-12);
    line-height: 1.35;
    color: var(--muted);
  }

  .assist-foot {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 12px;
    padding: 5px 10px;
    border-block-start: 1px solid var(--line);
    background: var(--chrome);
    color: var(--quiet);
    font-size: var(--fs-11);
    line-height: 1.3;
  }

  .assist-foot kbd {
    display: inline-block;
    padding: 0 4px;
    margin-inline-end: 2px;
    border-radius: var(--r-option);
    background: var(--pill);
    color: var(--muted);
    font: 500 var(--fs-badge)/1.4 var(--mono-font);
  }
</style>

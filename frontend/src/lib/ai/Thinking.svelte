<script lang="ts">
  import { Button } from '../ui'
  import { ChevronRight, Sparkles } from '@lucide/svelte'

  let { text, live = false, duration, onmeasure }: {
    text: string
    live?: boolean
    /** Seconds spent thinking, when it was measured. */
    duration?: number
    onmeasure?: (seconds: number) => void
  } = $props()

  const id = $props.id()
  let open = $state(false)
  let startedAt: number | undefined
  let measured = $state<number>()

  // Time the live phase so a finished thought can say how long it took.
  $effect(() => {
    if (live) {
      startedAt ??= performance.now()
    } else if (startedAt !== undefined && measured === undefined) {
      const seconds = Math.max(1, Math.round((performance.now() - startedAt) / 1000))
      measured = seconds
      onmeasure?.(seconds)
    }
  })

  const seconds = $derived(duration ?? measured)
  const label = $derived(live ? 'Thinking…' : seconds ? `Thought for ${seconds}s` : 'Thought')
  const expandable = $derived(!!text.trim())
</script>

<div class="thinking" class:open class:live>
  <Button class="disclosure" aria-expanded={expandable ? open : undefined}
    aria-controls={expandable ? id : undefined} disabled={!expandable}
    title={expandable ? (open ? 'Hide reasoning' : 'Show reasoning') : undefined}
    onclick={() => { if (expandable) open = !open }}>
    <Sparkles size={13} strokeWidth={1.9} aria-hidden="true" />
    <span class="label">{label}</span>
    {#if expandable}<span class="chevron" aria-hidden="true"><ChevronRight size={12} strokeWidth={2} /></span>{/if}
  </Button>
  {#if expandable && open}
    <p {id} dir="auto">{text}</p>
  {/if}
</div>

<style>
  .thinking { display: contents; }
  .thinking :global(.disclosure) {
    min-block-size: 24px;
    gap: 6px;
    padding-block: 2px; padding-inline: 2px 6px;
    margin-inline-start: -2px;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--quiet);
    font-size: var(--fs-12);
    font-weight: 500;
  }
  .thinking :global(.disclosure:hover:not(:disabled)) { background: transparent; color: var(--muted); }
  .thinking :global(.disclosure:disabled) { color: var(--quiet); }
  .thinking :global(.disclosure:disabled) :global(svg) { opacity: 1; }
  .chevron { display: inline-flex; transition: transform 160ms var(--ease); }
  .open .chevron { transform: rotate(90deg); }
  .live :global(.disclosure) { color: var(--muted); }
  .live .label {
    background: linear-gradient(90deg, var(--quiet) 0%, var(--quiet) 35%, var(--ink) 50%, var(--quiet) 65%, var(--quiet) 100%);
    background-size: 220% 100%;
    background-clip: text;
    -webkit-background-clip: text;
    color: transparent;
    animation: thinking-shimmer 1.8s linear infinite;
  }
  .live :global(svg) { color: var(--accent); }
  p {
    order: 1;
    flex: 1 0 100%;
    min-inline-size: 0;
    margin: 4px 0 2px;
    padding-inline-start: 12px;
    border-radius: var(--r-chip);
    background: var(--hover);
    color: var(--muted);
    font-family: var(--writing-font);
    font-size: var(--fs-13);
    font-style: italic;
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-block-size: 12rem;
    overflow: auto;
  }
  p:dir(rtl) { font-style: normal; }
  @keyframes thinking-shimmer {
    from { background-position: 110% 0; }
    to { background-position: -110% 0; }
  }
  @media (prefers-reduced-motion: reduce) {
    .live .label { animation: none; color: var(--muted); background: none; }
    .chevron { transition: none; }
  }
</style>

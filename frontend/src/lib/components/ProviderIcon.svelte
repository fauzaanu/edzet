<script lang="ts">
  import { Star } from '@lucide/svelte'
  import type { HarnessId } from '../ai/providers'

  let {
    provider,
    size = 16,
    active = false,
    colored = true,
  }: {
    provider: HarnessId | 'favorites'
    size?: number
    active?: boolean
    colored?: boolean
  } = $props()

  const uid = $props.id()
  const gradientId = `${uid}-gradient`
  const maskId = `${uid}-mask`
</script>

{#if provider === 'favorites'}
  <Star {size} strokeWidth={1.9} fill={active ? 'currentColor' : 'none'} aria-hidden="true" />
{:else if provider === 'antigravity'}
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <defs>
      {#if colored}
        <linearGradient id={gradientId} x1="4" y1="20" x2="20" y2="4" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#2c64c7" />
          <stop offset="55%" stop-color="#4e8df5" />
          <stop offset="100%" stop-color="#7aaeff" />
        </linearGradient>
      {/if}
      <!-- Cut the inner arch out so the glyph sits cleanly on any surface. -->
      <mask id={maskId} maskUnits="userSpaceOnUse" x="0" y="0" width="24" height="24">
        <rect width="24" height="24" fill="#fff" />
        <path
          d="M12 9.1c-1.1 0-1.98.66-2.66 2.1l-.78 1.72c1.05-.6 2.2-.92 3.44-.92s2.39.32 3.44.92l-.78-1.72C13.98 9.76 13.1 9.1 12 9.1Z"
          fill="#000"
        />
      </mask>
    </defs>
    <path
      d="M12 3.2c.85 0 1.55.52 1.98 1.38l5.84 12.1c.58 1.2-.22 2.52-1.45 2.52-.85 0-1.58-.48-2.05-1.26-.88-1.48-2.4-2.36-4.32-2.36s-3.44.88-4.32 2.36c-.47.78-1.2 1.26-2.05 1.26-1.23 0-2.03-1.32-1.45-2.52l5.84-12.1C10.45 3.72 11.15 3.2 12 3.2Z"
      fill={colored ? `url(#${gradientId})` : 'currentColor'}
      mask={`url(#${maskId})`}
    />
  </svg>
{:else if provider === 'claude'}
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true"
    style:color={colored ? 'light-dark(#c96442, #e07c58)' : 'currentColor'}>
    <g stroke="currentColor" stroke-width="2" stroke-linecap="round">
      <line x1="12" y1="3" x2="12" y2="8.2" />
      <line x1="12" y1="15.8" x2="12" y2="21" />
      <line x1="3" y1="12" x2="8.2" y2="12" />
      <line x1="15.8" y1="12" x2="21" y2="12" />
      <line x1="5.6" y1="5.6" x2="9.3" y2="9.3" />
      <line x1="14.7" y1="14.7" x2="18.4" y2="18.4" />
      <line x1="18.4" y1="5.6" x2="14.7" y2="9.3" />
      <line x1="9.3" y1="14.7" x2="5.6" y2="18.4" />
      <line x1="8.4" y1="3.8" x2="10.5" y2="8.5" />
      <line x1="13.5" y1="15.5" x2="15.6" y2="20.2" />
      <line x1="20.2" y1="8.4" x2="15.5" y2="10.5" />
      <line x1="8.5" y1="13.5" x2="3.8" y2="15.6" />
    </g>
  </svg>
{:else if provider === 'codex'}
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <path
      d="M19.8 10.1a4.7 4.7 0 0 0-.4-3.9 4.8 4.8 0 0 0-5.2-2.3A4.7 4.7 0 0 0 10.6 2.3a4.8 4.8 0 0 0-4.6 3.3 4.7 4.7 0 0 0-3.2 2.3 4.8 4.8 0 0 0 .6 5.6 4.7 4.7 0 0 0 .4 3.9 4.8 4.8 0 0 0 5.2 2.3 4.7 4.7 0 0 0 3.6 1.6 4.8 4.8 0 0 0 4.6-3.3 4.7 4.7 0 0 0 3.2-2.3 4.8 4.8 0 0 0-.6-5.6Z"
      stroke="currentColor" stroke-width="1.65" stroke-linejoin="round"
    />
    <path
      d="M9.4 13.5V8.9l4-2.3m1.2 3.9 4 2.3-4 2.3m-5.2 1.2 4 2.3v-4.6m-4-5.1-4 2.3 4 2.3"
      stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round" opacity="0.85"
    />
  </svg>
{:else}
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <circle cx="5.5" cy="12" r="2.2" stroke="currentColor" stroke-width="1.75" />
    <circle cx="18" cy="6.5" r="2.2" stroke="currentColor" stroke-width="1.75" />
    <circle cx="18" cy="17.5" r="2.2" stroke="currentColor" stroke-width="1.75" />
    <path d="M7.7 12h3.1c1.3 0 2.1-.6 2.8-2l1-2c.4-.9 1-1.3 1.4-1.4M7.7 12h3.1c1.3 0 2.1.6 2.8 2l1 2c.4.9 1 1.3 1.4 1.4"
      stroke="currentColor" stroke-width="1.75" stroke-linecap="round" />
  </svg>
{/if}

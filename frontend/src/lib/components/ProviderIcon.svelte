<script lang="ts">
  import { Bot, Star } from '@lucide/svelte'
  import antigravityColor from '@lobehub/icons-static-svg/icons/antigravity-color.svg'
  import antigravity from '@lobehub/icons-static-svg/icons/antigravity.svg'
  import claudeColor from '@lobehub/icons-static-svg/icons/claude-color.svg'
  import claude from '@lobehub/icons-static-svg/icons/claude.svg'
  import openai from '@lobehub/icons-static-svg/icons/openai.svg'
  // OpenRouter's mark stays here only until it moves into the openrouter plugin as its iconSvg.
  import openrouter from '@lobehub/icons-static-svg/icons/openrouter.svg'
  import { providerMark, type BrandProvider } from '../ai/providerIcon'
  import { providerById, type HarnessId } from '../ai/providers'
  import { resolvePluginIcon } from '../plugins/icons'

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

  // Official brand marks. OpenAI and OpenRouter are monochrome, so they follow the text colour.
  const logos: Record<BrandProvider, { mono: string; color?: string }> = {
    antigravity: { mono: antigravity, color: antigravityColor },
    codex: { mono: openai },
    claude: { mono: claude, color: claudeColor },
    openrouter: { mono: openrouter },
  }

  const mark = $derived(provider === 'favorites' ? undefined : providerMark(provider, providerById(provider)))
  const LucideIcon = $derived(mark?.kind === 'lucide' ? resolvePluginIcon(mark.name, 'Bot') : Bot)
</script>

{#if provider === 'favorites'}
  <Star {size} strokeWidth={1.9} fill={active ? 'currentColor' : 'none'} aria-hidden="true" />
{:else if mark?.kind === 'brand'}
  {#if colored && logos[mark.brand].color}
    <img src={logos[mark.brand].color} width={size} height={size} alt="" aria-hidden="true" />
  {:else}
    <span class="mono" style:width="{size}px" style:height="{size}px"
      style:mask-image={`url("${logos[mark.brand].mono}")`} aria-hidden="true"></span>
  {/if}
{:else if mark?.kind === 'svg'}
  <!-- Sanitized static SVG: no scripts, links, styles or url() fetches. -->
  <span class="svg" style:width="{size}px" style:height="{size}px" aria-hidden="true">{@html mark.svg}</span>
{:else}
  <LucideIcon {size} strokeWidth={1.75} aria-hidden="true" />
{/if}

<style>
  img {
    display: block;
    flex: none;
  }
  .mono {
    display: inline-block;
    flex: none;
    background: currentColor;
    mask-position: center;
    mask-repeat: no-repeat;
    mask-size: contain;
  }
  .svg {
    display: inline-grid;
    flex: none;
    place-items: center;
    overflow: hidden;
  }
  .svg :global(svg) {
    inline-size: 100%;
    block-size: 100%;
  }
</style>

<script lang="ts">
  import { Star } from '@lucide/svelte'
  import antigravityColor from '@lobehub/icons-static-svg/icons/antigravity-color.svg'
  import antigravity from '@lobehub/icons-static-svg/icons/antigravity.svg'
  import claudeColor from '@lobehub/icons-static-svg/icons/claude-color.svg'
  import claude from '@lobehub/icons-static-svg/icons/claude.svg'
  import openai from '@lobehub/icons-static-svg/icons/openai.svg'
  import openrouter from '@lobehub/icons-static-svg/icons/openrouter.svg'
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

  // Official brand marks. OpenAI and OpenRouter are monochrome, so they follow the text colour.
  const logos: Record<HarnessId, { mono: string; color?: string }> = {
    antigravity: { mono: antigravity, color: antigravityColor },
    codex: { mono: openai },
    claude: { mono: claude, color: claudeColor },
    openrouter: { mono: openrouter },
  }
</script>

{#if provider === 'favorites'}
  <Star {size} strokeWidth={1.9} fill={active ? 'currentColor' : 'none'} aria-hidden="true" />
{:else if colored && logos[provider].color}
  <img src={logos[provider].color} width={size} height={size} alt="" aria-hidden="true" />
{:else}
  <span class="mono" style:width="{size}px" style:height="{size}px"
    style:mask-image={`url("${logos[provider].mono}")`} aria-hidden="true"></span>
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
</style>

<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'
  import type { Snippet } from 'svelte'
  import type { Tone } from './types'

  let { tone = 'neutral', class: classes, children, ...attrs }:
    HTMLAttributes<HTMLSpanElement> & { tone?: Tone; children: Snippet } = $props()
</script>

<span {...attrs} class={['pill', tone, classes]}>{@render children()}</span>

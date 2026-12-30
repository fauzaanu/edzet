<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'
  import type { Snippet } from 'svelte'
  import { CircleAlert, CircleCheck, Info, TriangleAlert } from '@lucide/svelte'
  import type { Tone } from './types'

  let { tone = 'neutral', actions, class: classes, children, ...attrs }:
    HTMLAttributes<HTMLDivElement> & { tone?: Tone; actions?: Snippet; children: Snippet } = $props()
  const Icon = $derived({ neutral: Info, accent: Info, success: CircleCheck, warning: TriangleAlert, danger: CircleAlert }[tone])
</script>

<div {...attrs} class={['ui-banner', classes]} data-tone={tone}>
  <Icon size={16} aria-hidden="true" />
  <div role={tone === 'danger' ? 'alert' : 'status'}>{@render children()}</div>
  {@render actions?.()}
</div>

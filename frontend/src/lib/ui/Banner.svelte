<script lang="ts">
  import type { Snippet } from 'svelte'
  import { CircleAlert, CircleCheck, Info, TriangleAlert } from '@lucide/svelte'
  import type { Tone } from './types'

  let { tone = 'neutral', actions, children }: { tone?: Tone; actions?: Snippet; children: Snippet } = $props()
  const Icon = $derived({ neutral: Info, accent: Info, success: CircleCheck, warning: TriangleAlert, danger: CircleAlert }[tone])
</script>

<div class="ui-banner" data-tone={tone}>
  <Icon size={16} aria-hidden="true" />
  <div role={tone === 'danger' ? 'alert' : 'status'}>{@render children()}</div>
  {@render actions?.()}
</div>

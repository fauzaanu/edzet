<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'

  let { label, limit = '100%', ref = $bindable(), class: classes, tabindex, children, ...attrs }:
    HTMLAttributes<HTMLDivElement> & { label: string; limit?: string; ref?: HTMLDivElement } = $props()
  let content: HTMLDivElement
  let overflows = $state(false)

  $effect(() => {
    const region = ref
    if (!region || tabindex != null) return
    const observer = new ResizeObserver(() => {
      overflows = region.scrollHeight > region.clientHeight || region.scrollWidth > region.clientWidth
    })
    observer.observe(region)
    observer.observe(content)
    return () => observer.disconnect()
  })
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex (keyboard users need to scroll overflowing regions) -->
<div bind:this={ref} role="region" aria-label={label} {...attrs} class={['ui-scroll', classes]}
  tabindex={tabindex ?? (overflows ? 0 : undefined)} style:max-block-size={limit}>
  <div bind:this={content}>{@render children?.()}</div>
</div>

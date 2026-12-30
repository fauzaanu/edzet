<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'

  let { class: classes, children, ...attrs }: HTMLButtonAttributes = $props()
</script>

<button {...attrs} class={['ui-row', 'ghost', classes]} type="button">{@render children?.()}</button>

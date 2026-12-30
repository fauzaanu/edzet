<script lang="ts">
  import type { ComponentProps } from 'svelte'
  import Button from './Button.svelte'

  let { ref = $bindable(), label, title = label, variant = 'ghost', class: classes, ...attrs }:
    ComponentProps<typeof Button> & { label: string } = $props()
</script>

<Button bind:ref {...attrs} {variant} {title} aria-label={label} class={['icon', classes]} />

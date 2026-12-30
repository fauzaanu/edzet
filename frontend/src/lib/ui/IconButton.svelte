<script lang="ts">
  import type { ComponentProps } from 'svelte'
  import Button from './Button.svelte'

  let { label, title = label, variant = 'ghost', class: classes, ...attrs }:
    ComponentProps<typeof Button> & { label: string } = $props()
</script>

<Button {...attrs} {variant} {title} aria-label={label} class={['icon', classes]} />

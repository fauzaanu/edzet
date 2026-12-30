<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements'
  import type { Snippet } from 'svelte'

  let { title, actions, class: classes, children, ...attrs }:
    HTMLAttributes<HTMLElement> & { title: string; actions?: Snippet; children: Snippet } = $props()
  const id = $props.id()
</script>

<section {...attrs} class={['ui-section', classes]} aria-labelledby={id}>
  <div class="ui-header">
    <h3 {id} dir="auto">{title}</h3>
    {@render actions?.()}
  </div>
  {@render children()}
</section>

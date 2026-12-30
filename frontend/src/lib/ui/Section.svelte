<script lang="ts">
  import type { Snippet } from 'svelte'

  let { title, actions, children }: { title: string; actions?: Snippet; children: Snippet } = $props()
  const id = $props.id()
</script>

<section class="ui-section" aria-labelledby={id}>
  <div class="ui-header">
    <h3 {id} dir="auto">{title}</h3>
    {@render actions?.()}
  </div>
  {@render children()}
</section>

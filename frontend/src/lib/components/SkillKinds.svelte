<script lang="ts">
  import { Button } from '../ui'
  let { kinds = $bindable() }: { kinds: string[] } = $props()
  const options = ['note', 'presentation', 'spreadsheet', 'canvas', 'design', 'essay', 'article']
</script>

<div class="kinds" role="group" aria-label="Default for">
  <span>Default for</span>
  {#each [...new Set([...options, ...kinds])] as kind}
    <Button aria-pressed={kinds.includes(kind)} dir="auto"
      onclick={() => { kinds = kinds.includes(kind) ? kinds.filter(k => k !== kind) : [...kinds, kind] }}>{kind}</Button>
  {/each}
</div>

<style>
  .kinds { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; font-size: var(--fs-13); color: var(--muted); }
  span { margin-inline-end: 4px; font-weight: 500; }
  .kinds :global(button) { border-radius: var(--r-full); padding: 3px 9px; min-block-size: 25px; font-size: var(--fs-12); text-transform: capitalize; white-space: normal; overflow-wrap: anywhere; }
</style>

<script lang="ts">
  let { kinds = $bindable() }: { kinds: string[] } = $props()
  const options = ['note', 'presentation', 'spreadsheet', 'canvas', 'design', 'essay', 'article']
</script>

<div class="kinds" role="group" aria-label="Default for">
  <span>Default for</span>
  {#each [...new Set([...options, ...kinds])] as kind}
    <button type="button" aria-pressed={kinds.includes(kind)} dir="auto"
      onclick={() => { kinds = kinds.includes(kind) ? kinds.filter(k => k !== kind) : [...kinds, kind] }}>{kind}</button>
  {/each}
</div>

<style>
  .kinds { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; font-size: var(--fs-13); color: var(--muted); }
  span { margin-inline-end: 4px; font-weight: 500; }
  button { border-radius: 20px; padding: 3px 9px; min-block-size: 25px; font-size: var(--fs-12); text-transform: capitalize; white-space: normal; overflow-wrap: anywhere; }
</style>

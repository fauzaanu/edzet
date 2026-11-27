<script lang="ts">
  import StarterCards from '../components/StarterCards.svelte'

  let { oncreated }: { oncreated: () => void } = $props()
</script>

<div class="template-cards">
  <StarterCards {oncreated} />
</div>

<style>
  .template-cards { container-type: inline-size; }
</style>

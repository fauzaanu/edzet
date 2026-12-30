<script lang="ts">
  let { text, reserve }: { text: string; reserve: string[] } = $props()
</script>

<!-- Size to the widest/tallest label even when the text wraps. -->
<span class="stable-text">
  <span>{text}</span>
  {#each reserve as label}
    <span aria-hidden="true" data-label={label}></span>
  {/each}
</span>

<style>
  .stable-text { display: inline-grid; min-inline-size: 0; }
  .stable-text > span { grid-area: 1 / 1; min-inline-size: 0; }
  .stable-text > [aria-hidden]::before { content: attr(data-label); visibility: hidden; }
</style>

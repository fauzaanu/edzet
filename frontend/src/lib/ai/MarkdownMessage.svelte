<script lang="ts">
  import MarkdownContent from '../MarkdownContent.svelte'

  let { text }: { text: string } = $props()
</script>

<MarkdownContent {text} direction="auto" />

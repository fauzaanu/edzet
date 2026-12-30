<script module lang="ts">
  export type UsageMode = 'sidebar' | 'compact' | 'inline'
</script>

<script lang="ts">
  import UsagePanel from './UsagePanel.svelte'

  let { mode: _mode = 'inline' }: { mode?: UsageMode } = $props()
</script>

<UsagePanel />

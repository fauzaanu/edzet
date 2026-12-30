<script lang="ts">
  import { Check, Copy } from '@lucide/svelte'
  import StableText from '../ui/StableText.svelte'

  let { copied, label = 'Copy', size = 14 }: { copied: boolean; label?: string; size?: number } = $props()
</script>

{#if copied}<Check {size} strokeWidth={2} />{:else}<Copy {size} strokeWidth={1.75} />{/if}
<StableText text={copied ? 'Copied' : label} reserve={['Copied', label]} />

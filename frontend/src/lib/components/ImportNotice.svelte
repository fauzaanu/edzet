<script lang="ts">
  import { X } from '@lucide/svelte'
  import Banner from '../ui/Banner.svelte'
  import IconButton from '../ui/IconButton.svelte'
  import { t } from '../i18n.svelte'

  let { kind, onclose }: { kind: string; onclose: () => void } = $props()
</script>

<Banner>
  {#snippet actions()}
    <IconButton label={t('close')} onclick={onclose}><X size={14} /></IconButton>
  {/snippet}
  {#if kind === 'presentation'}
    Check slide positions, fonts and charts against the original. Animations are omitted.
  {:else if kind === 'spreadsheet'}
    Check formulas, merged cells, charts and print settings against the original.
  {:else}
    Check images, tables and page breaks against the original. PDF imports keep selectable text only.
  {/if}
</Banner>

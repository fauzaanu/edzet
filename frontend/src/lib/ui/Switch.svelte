<script lang="ts">
  import { Switch } from 'bits-ui'

  let { label, checked = $bindable(false), disabled, onchange }: {
    label: string; checked?: boolean; disabled?: boolean; onchange?: (checked: boolean) => void
  } = $props()
</script>

<Switch.Root type="button" class="switch" aria-label={label} {disabled} bind:checked onCheckedChange={onchange} />

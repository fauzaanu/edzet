<script lang="ts">
  import { Switch } from 'bits-ui'

  let { label, checked = $bindable(false), class: classes, onchange, ...attrs }:
    Omit<Switch.RootProps, 'onchange' | 'onCheckedChange' | 'children' | 'child'> & {
      label: string; onchange?: (checked: boolean) => void
    } = $props()
</script>

<Switch.Root type="button" aria-label={label} {...attrs} class={['switch', classes]} bind:checked onCheckedChange={onchange} />

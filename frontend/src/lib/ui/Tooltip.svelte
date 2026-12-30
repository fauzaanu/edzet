<script lang="ts">
  import { Tooltip } from 'bits-ui'
  import { portalTarget } from './overlay.svelte'

  let { label, text, trigger, children, class: classes, ...attrs }:
    Omit<Tooltip.TriggerProps, 'child' | 'ref'> & {
      label: string
      text: string
      trigger?: Tooltip.TriggerProps['child']
    } = $props()
  let anchor = $state<HTMLElement | null>(null)
</script>

<Tooltip.Root>
  <Tooltip.Trigger bind:ref={anchor} child={trigger} type="button" aria-label={label} {...attrs}
    class={[!trigger && 'icon ghost', classes]} {children} />
  <Tooltip.Portal to={portalTarget(anchor)}>
    <Tooltip.Content role="tooltip" class="ui-tooltip" strategy="fixed" sideOffset={6} collisionPadding={12}>
      <bdi>{text}</bdi>
    </Tooltip.Content>
  </Tooltip.Portal>
</Tooltip.Root>

<script lang="ts">
  import { Tooltip } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import { useOverlay } from './overlay.svelte'

  let { label, text, onclick, children }: {
    label: string; text: string; onclick: () => void; children: Snippet
  } = $props()
  let open = $state(false)
  useOverlay(() => open)
</script>

<Tooltip.Provider delayDuration={350}>
  <Tooltip.Root bind:open>
    <Tooltip.Trigger type="button" class="icon ghost" aria-label={label} {onclick}>{@render children()}</Tooltip.Trigger>
    <Tooltip.Content role="tooltip" class="ui-tooltip" sideOffset={6} collisionPadding={12}>
      <bdi>{text}</bdi>
    </Tooltip.Content>
  </Tooltip.Root>
</Tooltip.Provider>

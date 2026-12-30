<script lang="ts" generics="T extends string">
  import { RadioGroup } from 'bits-ui'
  import type { Choice } from './types'

  let { label, options, value, disabled, onchange }: {
    label: string
    options: readonly Choice<T>[]
    value: T
    disabled?: boolean
    onchange: (value: T) => void
  } = $props()
</script>

<RadioGroup.Root class="ui-choices" orientation="horizontal" aria-label={label}
  {disabled} bind:value={() => value, next => onchange(next as T)}>
  {#each options as option (option.id)}
    <RadioGroup.Item type="button" value={option.id} disabled={option.disabled} title={option.title}>
      {#if option.icon}
        {@const Icon = option.icon}
        <Icon size={14} aria-hidden="true" />
      {/if}
      <bdi>{option.label}</bdi>
    </RadioGroup.Item>
  {/each}
</RadioGroup.Root>

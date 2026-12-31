<script module lang="ts">
  import type { Snippet } from 'svelte'
  import type { SVGAttributes } from 'svelte/elements'

  export type LucideIconNode = [tag: string, attrs: Record<string, string | number>]

  export type LucideCompatIconProps = Omit<SVGAttributes<SVGSVGElement>, 'children'> & {
    iconNode?: LucideIconNode[]
    size?: number | string
    width?: number | string
    height?: number | string
    color?: string
    strokeWidth?: number | string
    absoluteStrokeWidth?: boolean
    nonScalingStroke?: boolean
    children?: Snippet
  }
</script>

<script lang="ts">
  import { scaledIconSize } from './scaledIconSize'

  let {
    iconNode = [],
    size = 16,
    width,
    height,
    color = 'currentColor',
    strokeWidth = 1.75,
    absoluteStrokeWidth: _absoluteStrokeWidth,
    nonScalingStroke: _nonScalingStroke,
    class: className,
    'aria-hidden': ariaHiddenProp,
    children,
    ...rest
  }: LucideCompatIconProps = $props()

  const hasA11y = $derived(
    Boolean(children || rest['aria-label'] || rest['aria-labelledby'] || rest['aria-describedby'] || rest.role),
  )
  const ariaHidden = $derived(ariaHiddenProp ?? (hasA11y ? undefined : true))
</script>

<svg
  xmlns="http://www.w3.org/2000/svg"
  viewBox="0 0 24 24"
  width={width ?? size}
  height={height ?? size}
  fill="none"
  stroke={color}
  stroke-width={strokeWidth}
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden={ariaHidden}
  class={['solar-icon', className]}
  {...rest}
  style:width={scaledIconSize(width ?? size)}
  style:height={scaledIconSize(height ?? size)}
  style:flex="none"
>
  {#each iconNode as [tag, attrs]}
    <svelte:element this={tag} {...attrs} />
  {/each}
  {@render children?.()}
</svg>

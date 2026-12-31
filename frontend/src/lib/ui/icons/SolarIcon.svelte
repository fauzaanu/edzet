<script module lang="ts">
  import type { Snippet } from 'svelte'
  import type { SVGAttributes } from 'svelte/elements'
  import type { IconVariant } from '../../appearance/iconVariant.svelte'
  import type { SolarIconId } from './solarData'

  export type SolarIconProps = Omit<SVGAttributes<SVGSVGElement>, 'children'> & {
    name: SolarIconId
    size?: number | string
    width?: number | string
    height?: number | string
    color?: string
    strokeWidth?: number | string
    absoluteStrokeWidth?: boolean
    nonScalingStroke?: boolean
    variant?: IconVariant
    children?: Snippet
  }
</script>

<script lang="ts">
  import { scaledIconSize } from './scaledIconSize'

  import { iconVariantState } from '../../appearance/iconVariant.svelte'
  import { SOLAR_ICONS, SOLAR_VARIANT_INDEX } from './solarData'

  let {
    name,
    size = 16,
    width,
    height,
    color = 'currentColor',
    strokeWidth: _strokeWidth,
    absoluteStrokeWidth: _absoluteStrokeWidth,
    nonScalingStroke: _nonScalingStroke,
    variant,
    class: className,
    'aria-hidden': ariaHiddenProp,
    children,
    ...rest
  }: SolarIconProps = $props()

  const activeVariant = $derived(variant ?? iconVariantState.value)
  const body = $derived(SOLAR_ICONS[name]?.[SOLAR_VARIANT_INDEX[activeVariant]] ?? '')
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
  color={color}
  aria-hidden={ariaHidden}
  data-solar-icon={name}
  data-solar-variant={activeVariant}
  class={['solar-icon', className]}
  {...rest}
  style:width={scaledIconSize(width ?? size)}
  style:height={scaledIconSize(height ?? size)}
  style:flex="none"
>
  {@html body}
  {@render children?.()}
</svg>

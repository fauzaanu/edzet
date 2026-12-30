import { defaultAccent } from '$lib/accent'

export const usageStates = ['Normal', 'Low Quota', 'Loading', 'Empty', 'Collapsed'] as const
export const variants = ['primary', 'secondary', 'ghost', 'danger', 'danger solid', 'plain'] as const
export const tones = ['neutral', 'accent', 'success', 'warning', 'danger'] as const
export const sizes = ['xs', 'sm', 'md', 'lg'] as const
export const modalSizes = ['default', 'wide', 'xl'] as const

// Only share editable specimen props. File selections and transient UI events stay local.
export function readProps(query = new URLSearchParams()) {
  function option<T extends string>(key: string, values: readonly T[], fallback: T): T {
    return values.find(value => value === query.get(key)) ?? fallback
  }
  function number(key: string, fallback: number, min: number, max: number) {
    const value = Number(query.get(key) ?? fallback)
    return Number.isInteger(value) && value >= min && value <= max ? value : fallback
  }
  const color = query.get('color') ?? ''
  return {
    usage: option('usage', usageStates, 'Normal'),
    edit: query.get('label') ?? undefined,
    disabled: query.get('disabled') === '1',
    variant: option('variant', variants, 'primary'),
    size: option('size', sizes, 'md'),
    tone: option('tone', tones, 'success'),
    checked: query.get('checked') !== '0',
    mixed: query.get('mixed') === '1',
    selected: option('selected', ['first', 'second'], 'first'),
    search: query.get('search') ?? '',
    color: /^#[0-9a-f]{6}$/i.test(color) ? color : defaultAccent,
    opacity: number('opacity', 60, 0, 100),
    multiple: query.get('multiple') !== '0',
    compact: query.get('compact') === '1',
    modalSize: option('modalSize', modalSizes, 'default'),
    extra: query.get('extra') === '1',
    rows: number('rows', 3, 2, 8),
    empty: query.get('empty') === '1',
    auto: query.get('auto') === '1',
    agents: query.get('agents') !== '0',
  }
}
export type Props = ReturnType<typeof readProps>

export function writeProps(query: URLSearchParams, values: Props) {
  const defaults = readProps()
  for (const key of Object.keys(defaults) as (keyof Props)[]) {
    const value = values[key]
    if (value === undefined || defaults[key] === value) continue
    query.set(key === 'edit' ? 'label' : key, String(typeof value === 'boolean' ? Number(value) : value))
  }
}

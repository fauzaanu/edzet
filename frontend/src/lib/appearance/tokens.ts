export type AppearanceControl = {
  id: string
  group: string
  label: string
  defaultValue: number
  min: number
  max: number
  step: number
  unit: string
}

function token(
  id: string,
  label: string,
  defaultValue: number,
  min: number,
  max: number,
  step: number,
  unit: string,
): AppearanceControl {
  return { id, group: 'Interface', label, defaultValue, min, max, step, unit }
}

// These defaults also define the unit multipliers for the desktop and Remote scales.
const controlFont = 13.5
const controlRadius = 8

function ratio(value: number, base: number): string {
  return String(Math.round((value / base) * 10000) / 10000)
}

/**
 * Hand-curated semantic UI design tokens.
 * Each control updates `--appearance-<id>` and its semantic CSS custom
 * properties on `:root`, which drive `app.css` without build-time AST passes.
 */
export const semanticTokens: AppearanceControl[] = [
  token('ui-scale', 'Interface scale', 100, 80, 140, 5, '%'),
  token('ui-font-size', 'Interface font size', controlFont, 11, 18, 0.5, 'px'),
  token('ui-icon-size', 'Icon size', 16, 12, 22, 1, 'px'),
  token('mono-font-size', 'Code font size', 13, 10, 22, 0.5, 'px'),
  token('heading-scale', 'Heading scale', 100, 80, 150, 5, '%'),
  token('ui-radius', 'Corner radius', controlRadius, 0, 16, 1, 'px'),
  token('ui-density', 'Control density', 100, 80, 130, 5, '%'),
  token('ui-spacing', 'Interface spacing', 8, 4, 16, 1, 'px'),
]

export function appearanceSearchText(control: Pick<AppearanceControl, 'id' | 'group' | 'label'>): string {
  const { id, group, label } = control
  const aliases = id === 'ui-font-size' ? 'text size' : id === 'ui-icon-size' ? 'icons' : ''
  return [group, label, id, primaryCssVar(id), aliases].join(' ').toLowerCase()
}

type SemanticCssMapping = {
  primary: string
  properties: readonly string[]
  format: (value: number) => Record<string, string>
}

const cssMappings = new Map<string, SemanticCssMapping>([
  ['ui-scale', {
    primary: '--ui-scale',
    properties: ['--ui-scale'],
    format: value => ({ '--ui-scale': ratio(value, 100) }),
  }],
  ['ui-font-size', {
    primary: '--font-size-ui',
    properties: ['--font-size-ui', '--ui-font-scale'],
    format: value => ({
      '--font-size-ui': value + 'px',
      '--ui-font-scale': ratio(value, controlFont),
    }),
  }],
  ['ui-icon-size', {
    primary: '--ui-icon-size',
    properties: ['--ui-icon-size', '--ui-icon-scale'],
    format: value => ({
      '--ui-icon-size': value + 'px',
      '--ui-icon-scale': ratio(value, 16),
    }),
  }],
  ['mono-font-size', {
    primary: '--font-size-mono',
    properties: ['--font-size-mono'],
    format: value => ({ '--font-size-mono': value + 'px' }),
  }],
  ['heading-scale', {
    primary: '--font-size-heading',
    properties: ['--font-size-heading'],
    format: value => ({ '--font-size-heading': ratio(value, 100) }),
  }],
  ['ui-radius', {
    primary: '--ui-radius',
    properties: ['--ui-radius', '--ui-radius-scale'],
    format: value => ({
      '--ui-radius': value + 'px',
      '--ui-radius-scale': ratio(value, controlRadius),
    }),
  }],
  ['ui-density', {
    primary: '--ui-density',
    properties: ['--ui-density'],
    format: value => ({ '--ui-density': ratio(value, 100) }),
  }],
  ['ui-spacing', {
    primary: '--ui-spacing',
    properties: ['--ui-spacing'],
    format: value => ({ '--ui-spacing': value + 'px' }),
  }],
  ['files-width', {
    primary: '--sidebar-width',
    properties: ['--sidebar-width'],
    format: value => ({ '--sidebar-width': value + 'px' }),
  }],
])

export function semanticCssProperties(id: string): readonly string[] {
  return cssMappings.get(id)?.properties ?? []
}

export function semanticCssValues(id: string, value: number): Record<string, string> {
  return cssMappings.get(id)?.format(value) ?? {}
}

export function primaryCssVar(id: string): string {
  return cssMappings.get(id)?.primary ?? '--appearance-' + id
}

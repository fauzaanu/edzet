import { readProps, writeProps } from './props'
import manifest from './android/manifest.json'
import { accentPresets, defaultAccent } from '$lib/accent'
import { semanticTokens } from '$lib/appearance/tokens'

export const primitives = {
  Actions: ['Button', 'IconButton'],
  Fields: ['Input', 'SearchInput', 'Textarea', 'Select', 'ColorInput', 'FileInput', 'Slider'],
  Choices: ['SegmentedControl', 'Switch', 'Checkbox', 'Radio', 'Tabs'],
  Feedback: ['Badge', 'Banner', 'EmptyState'],
  Structure: ['PanelFrame', 'PanelHeader', 'Section', 'ListRow', 'ScrollArea'],
  Overlays: ['Modal', 'Popover', 'DropdownMenu', 'Tooltip'],
} as const

type Primitive = (typeof primitives)[keyof typeof primitives][number]
type BlockSpec = { controls: Primitive[]; desktop: string[]; designs?: string[] }

export const blocks = {
  UsagePanel: {
    controls: ['PanelHeader', 'Badge', 'IconButton', 'Section', 'PanelFrame', 'Button', 'EmptyState', 'SegmentedControl'],
    desktop: ['components/SidebarUsage'],
  },
  ProjectsExplorer: {
    controls: ['PanelHeader', 'SearchInput', 'SegmentedControl', 'ListRow', 'IconButton', 'Popover', 'PanelFrame', 'EmptyState'],
    desktop: ['components/DocumentTree'],
  },
  AiChatPanel: {
    controls: ['PanelHeader', 'Badge', 'IconButton', 'Button', 'ListRow', 'Popover', 'Textarea', 'FileInput', 'Select', 'EmptyState', 'PanelFrame',
      'Modal', 'Section', 'SegmentedControl', 'SearchInput', 'ScrollArea'],
    desktop: ['ai/BottomChat'],
  },
  SubagentsPanel: {
    controls: ['PanelHeader', 'Badge', 'ListRow', 'PanelFrame'],
    desktop: ['ai/SubagentCard'],
  },
  ChatOptions: {
    controls: ['Modal', 'PanelHeader', 'IconButton', 'Section', 'SegmentedControl', 'SearchInput', 'ListRow', 'Badge', 'ScrollArea', 'EmptyState', 'Button'],
    desktop: ['components/ChatOptionsModal'], designs: ['ChatOptionsModal', 'AndroidChatOptionsSheet'],
  },
  BrowserPanel: {
    controls: ['PanelHeader', 'IconButton', 'SegmentedControl', 'Input', 'EmptyState', 'Button', 'PanelFrame'],
    desktop: ['browser/BrowserToolbar'],
  },
  RevisionHistory: {
    controls: ['PanelHeader', 'Input', 'Button', 'IconButton', 'ListRow', 'PanelFrame'],
    desktop: ['popovers/HistoryOptions'], designs: ['HistorySidebar'],
  },
  CitationsPanel: {
    controls: ['PanelHeader', 'Select', 'Tabs', 'Badge', 'ListRow', 'PanelFrame'],
    desktop: ['components/CitationsPanel'],
  },
  ExportAndAppearance: {
    controls: ['PanelHeader', 'SegmentedControl', 'Button', 'ListRow', 'Input', 'IconButton', 'Select', 'Slider', 'ColorInput', 'PanelFrame'],
    desktop: ['popovers/ExportOptions', 'components/AppearanceSection'], designs: ['ExportPanel', 'AppearancePanel'],
  },
  WorkspaceChrome: {
    controls: ['PanelHeader', 'IconButton', 'Button', 'Select', 'SegmentedControl', 'PanelFrame'],
    desktop: ['components/Masthead', 'components/Status'], designs: ['WorkspaceHeader'],
  },
} satisfies Record<string, BlockSpec>
export type Block = keyof typeof blocks
export const groups = {
  'High-level blocks': Object.keys(blocks) as Block[],
  ...primitives,
  'Foundations & tokens': ['Tokens', 'Spacing', 'Radii', 'Typography', 'Matrix'],
} as const

export type Page = (typeof groups)[keyof typeof groups][number]
export function blockSpec(page: Page): BlockSpec | undefined {
  return Object.hasOwn(blocks, page) ? blocks[page as Block] : undefined
}
export const pages: Page[] = Object.values(groups).flat()
export const overview: Partial<Record<Page, string>> = {
  Tokens: 'Color ladder', Spacing: 'Spacing & heights', Radii: 'Radii', Typography: 'Type scale', Matrix: 'Parity matrix',
}
export const native = new Map(manifest.components.map(item => [item.id, item]))
const shots = import.meta.glob<string>('./android/*.png', { eager: true, query: '?url', import: 'default' })
export const imageUrl = (file: string) => shots['./android/' + file]

export const accents = [
  { id: 'emerald', label: 'Chemical Light', seed: defaultAccent },
  ...accentPresets.filter(([name]) => ['Teal', 'Violet', 'Rose', 'Orange'].includes(name))
    .map(([name, seed]) => ({ id: name.toLowerCase(), label: name === 'Teal' ? 'Lagoon Teal' : name, seed })),
  { id: 'slate', label: 'Slate', seed: null },
]
export const sliders = semanticTokens.filter(token => ['ui-scale', 'ui-density', 'ui-radius'].includes(token.id))
export const modes = ['parity', 'desktop', 'mobile']
export function choices(values: readonly string[]) {
  return values.map(id => ({ id, label: id[0].toUpperCase() + id.slice(1) }))
}

export function readRoute() {
  const query = new URLSearchParams(location.search)
  const page = pages.find(item => item.toLowerCase() === location.hash.slice(1).toLowerCase()) ?? 'UsagePanel'
  const appearance: Record<string, number> = {}
  for (const { id, min, max, step, defaultValue } of sliders) {
    const value = Number(query.get(id) ?? defaultValue)
    appearance[id] = value >= min && value <= max && (value - min) % step === 0 ? value : defaultValue
  }
  return {
    page, appearance, props: readProps(query),
    theme: query.get('theme') === 'dark' ? 'dark' as const : 'light' as const,
    rtl: query.has('rtl') && query.get('rtl') !== '0',
    view: modes.find(mode => query.get('view') === mode) ?? 'parity',
    accent: accents.find(option => query.get('accent') === option.id)?.id ?? accents[0].id,
  }
}
export type Route = ReturnType<typeof readRoute>

export function routeUrl(route: Route) {
  const url = new URL(location.href)
  url.hash = route.page
  url.search = ''
  if (route.theme !== 'light') url.searchParams.set('theme', route.theme)
  if (route.rtl) url.searchParams.set('rtl', '1')
  if (route.view !== 'parity') url.searchParams.set('view', route.view)
  if (route.accent !== accents[0].id) url.searchParams.set('accent', route.accent)
  for (const { id, defaultValue } of sliders) {
    if (route.appearance[id] !== defaultValue) url.searchParams.set(id, String(route.appearance[id]))
  }
  writeProps(url.searchParams, route.props)
  return url
}

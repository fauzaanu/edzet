import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { metric, notice, themeColor, tokens } from './sync-android-ui.mjs'

const root = fileURLToPath(new URL('../../', import.meta.url))
// Run the npm bin with Node directly. Windows installs a .cmd wrapper instead of a symlink.
export const elyxCli = resolve(root, 'frontend/node_modules', process.platform === 'win32'
  ? '@elyx-design/cli/dist/cli.js' : '.bin/elyx')
const read = path => readFileSync(resolve(root, path), 'utf8').replaceAll('\r\n', '\n')

const colorGroups = {
  surfaces: ['frame', 'chrome', 'paper', 'surface', 'elevated', 'masthead', 'pill', 'glass',
    'active-project', 'tree-active', 'overlay'],
  ink: ['ink', 'muted', 'quiet'],
  lines: ['line', 'bezel', 'field-line', 'hover', 'pressed'],
  accent: ['accent', 'accent-solid', 'accent-tint', 'selection', 'primary', 'on-accent'],
  semantic: ['success', 'warning', 'danger', 'danger-solid', 'success-tint', 'warning-tint', 'danger-tint', 'highlight'],
  brand: ['ai-lime', 'ai-green', 'ai-teal', 'ai-halo'],
  metal: ['chrome-bezel', 'chrome-ridge', 'chrome-glint', 'chrome-graze', 'chrome-phosphor', 'chrome-acid'],
  controls: ['ui-choice-bg', 'ui-choice-selected', 'control-white', 'shade',
    'rail-active-bg', 'rail-active-ink', 'rail-active-hover'],
}

const catalog = {
  title: 'Edzet Design System',
  english: 'Island field notes',
  dhivehi: 'ދިވެހި ލިޔުން',
  controls: 'Controls',
  blocks: 'Blocks',
  screens: 'Screens',
  defaultState: 'Default',
  hover: 'Hover',
  pressed: 'Pressed',
  selected: 'Selected',
  disabled: 'Disabled',
  save: 'Save',
  cancel: 'Cancel',
  search: 'Search',
}

function group(name, values, base = '') {
  const lines = Object.entries(values).map(([key, value]) => '  ' + key + ': ' + value)
  return 'export ' + name + ' = tokens' + base + ' {\n' + lines.join(',\n') + '\n}'
}

function document(...sections) {
  return '// ' + notice + '\n' + sections.join('\n\n') + '\n'
}

function color({ hex, alpha = 100 }) {
  if (!(alpha >= 0 && alpha <= 100)) throw Error('Invalid alpha percentage')
  if (alpha === 100 && hex.toLowerCase() === '#ffffff') return '.white'
  if (alpha === 100 && hex === '#000000') return '.black'
  const channels = hex.slice(1).match(/../g).map(byte => Number((parseInt(byte, 16) * 100 / 255).toFixed(4)))
  if (alpha !== 100) channels.push(alpha)
  return 'rgb(' + channels.join('%, ') + '%)'
}

function colors(get, dark) {
  const groups = Object.entries(colorGroups).map(([name, keys]) => {
    const variant = 'dark' + name[0].toUpperCase() + name.slice(1)
    const values = Object.fromEntries(keys.map(key => {
      const token = key.replace(/^ui-/, '').replace(/-(.)/g, (_, c) => c.toUpperCase())
      return [token, color(themeColor(get, key, dark))]
    }))
    return dark ? group(variant, values, ' : colors.' + name)
      : '@variants(dark.' + variant + ')\n' + group(name, values)
  })
  return dark
    ? 'import "design/tokens/colors.elyx" as colors\n\n' + document('@context(appearance="dark")\nfile {}', ...groups)
    : 'import "design/tokens/colors.dark.elyx" as dark\n\n' + document('file {}', ...groups)
}

// Only resolve the alias, fallback and calc forms used by the design system.
function dimension(get, name, seen = []) {
  if (seen.includes(name)) throw Error('Recursive --' + name)
  const px = key => dimension(get, key, [...seen, name])
  const value = get(name)
  const alias = /^var\(--([\w-]+)\)$/.exec(value)
  if (alias) return px(alias[1])
  const fallback = /^var\(--[\w-]+, (\d+(?:\.\d+)?)px\)$/.exec(value)
  if (fallback) return Number(fallback[1])
  const scaled = /^calc\(var\(--([\w-]+)\) \* (\d*\.?\d+)\)$/.exec(value)
  if (scaled) return px(scaled[1]) * Number(scaled[2])
  const sum = /^calc\(var\(--([\w-]+)\) \+ var\(--([\w-]+)\) \/ (\d+)\)$/.exec(value)
  if (sum && Number(sum[3])) return px(sum[1]) + px(sum[2]) / Number(sum[3])
  return metric(get, name)
}

function literals(values) {
  return Object.fromEntries(Object.entries(values).map(([key, value]) => {
    if (!/^[a-zA-Z_]\w*$/.test(key) || !['string', 'number', 'boolean'].includes(typeof value)) {
      throw Error('Invalid Elyx token ' + key)
    }
    return [key, JSON.stringify(value)]
  }))
}

export function elyxFiles(css, copy) {
  const get = tokens(css)
  const px = key => dimension(get, key)
  const spacing = {
    tight: px('space-tight'), base: px('ui-spacing'), md: px('ui-spacing') * 1.5,
    section: px('space-section'), rowPadding: px('ui-row-padding'),
  }
  const height = {
    choice: px('ui-choice-height'), compact: px('h-compact'), control: px('h-control'),
    primary: px('h-primary'), workspaceHeader: px('h-workspace-header'), androidTouch: 48,
  }
  const radius = {}
  for (const key of ['mark', 'link', 'paper', 'option', 'chip', 'small', 'control', 'title', 'popup', 'card', 'modal', 'full']) {
    radius[key] = px(key === 'popup' ? 'ui-popup-radius' : 'r-' + key)
  }
  const fontSize = {}
  for (const size of ['10', 'badge', '11', '11-5', '12', '12-5', '13', 'control', '14', '15', '16', '17', '18', '20', '22', '28', 'icon']) {
    fontSize[/^\d/.test(size) ? 'fs' + size.replace('-', '') : size] = px('fs-' + size)
  }
  fontSize.body = px('font-size-body')
  return {
    'colors.elyx': colors(get, false),
    'colors.dark.elyx': colors(get, true),
    'spacing.elyx': document(group('spacing', spacing), group('height', height)),
    'radius.elyx': document(group('radius', radius)),
    'typography.elyx': document(group('fontSize', fontSize)),
    'strings.elyx': document(group('chatOptions', literals(copy)), group('catalog', literals(catalog))),
  }
}

export function syncElyx(write = false) {
  const outputs = elyxFiles(read('frontend/src/app.css'), JSON.parse(read('frontend/src/lib/ui/chatOptions.json')))
  const directory = resolve(root, 'design/tokens')
  if (write) mkdirSync(directory, { recursive: true })
  for (const [file, content] of Object.entries(outputs)) {
    const path = resolve(directory, file)
    if (write) writeFileSync(path, content)
    else if (!existsSync(path) || read(path) !== content) {
      throw Error('Edzet Elyx UI drift in design/tokens/' + file + '. Run npm run sync:ui --prefix frontend')
    }
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const { values } = parseArgs({ options: { check: { type: 'boolean' } } })
  syncElyx(!values.check)
}

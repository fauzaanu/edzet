import { readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'
import postcss from 'postcss'

const frontend = fileURLToPath(new URL('../', import.meta.url))
const android = resolve(frontend, '../android/app/src/main')
const read = path => readFileSync(path, 'utf8').replaceAll('\r\n', '\n')
const notice = 'Edzet Design System · run npm run sync:ui from frontend to regenerate.'

// Accept only the formats used by Edzet. Unknown CSS must fail the build instead
// of silently leaving a stale value in one of the native themes.
function byte(value) {
  if (!Number.isInteger(value) || value < 0 || value > 255) throw Error('Invalid color channel')
  return value.toString(16).padStart(2, '0')
}

export function androidColor(value) {
  if (/^#[\da-f]{6}$/i.test(value)) return value
  if (/^#[\da-f]{3}$/i.test(value)) return '#' + [...value.slice(1)].map(c => c + c).join('')
  const rgb = /^rgb\((\d+) (\d+) (\d+) \/ ([\d.]+)%\)$/.exec(value)
  if (!rgb) throw Error('Unsupported Android color ' + value)
  return '#' + byte(Math.round(Number(rgb[4]) * 255 / 100)) + rgb.slice(1, 4).map(n => byte(Number(n))).join('')
}

function tokens(css) {
  const values = new Map()
  postcss.parse(css).walkDecls(/^--/, decl => {
    if (['.app', ':root'].includes(decl.parent.selector)) values.set(decl.prop.slice(2), decl.value)
  })
  return name => {
    if (!values.has(name)) throw Error('Missing Edzet token --' + name)
    return values.get(name)
  }
}

function palette(get, dark) {
  const resolveColor = name => {
    const value = get(name).replace(/var\(--accent-[\w-]+, (#[\da-f]+)\)/g, '$1')
    const pair = /^light-dark\((.+), (.+)\)$/.exec(value)
    if (pair) return androidColor(pair[dark ? 2 : 1])
    const tint = /^color-mix\(in srgb, var\(--accent-solid\) (\d+)%, transparent\)$/.exec(value)
    if (tint) return '#' + byte(Math.round(Number(tint[1]) * 255 / 100)) + resolveColor('accent-solid').slice(1)
    throw Error('Unsupported palette expression for --' + name)
  }
  const names = ['frame', 'warning', 'ai-lime', 'ai-green', 'ai-teal', 'ai-halo', 'accent-tint',
    'chrome', 'paper', 'ink', 'muted', 'accent', 'accent-solid', 'on-accent', 'selection', 'surface',
    'elevated', 'line', 'danger', 'success', 'quiet', 'bezel', 'field-line', 'hover', 'pressed', 'pill',
    'danger-solid', 'success-tint', 'warning-tint', 'danger-tint', 'tree-active', 'overlay']
  const aliases = { chrome: 'canvas', 'accent-solid': 'solid', selection: 'tint', surface: 'container' }
  const colors = names.map(name => {
    const id = aliases[name] ?? name.replaceAll('-', '_')
    return `    <color name="${id}">${resolveColor(name)}</color>`
  })
  for (const name of ['ui-choice-bg', 'ui-choice-selected']) {
    const reference = /^var\(--([\w-]+)\)$/.exec(get(name))?.[1]
    if (!names.includes(reference)) throw Error('Unmapped Android component color --' + name)
    const target = aliases[reference] ?? reference.replaceAll('-', '_')
    colors.push(`    <color name="${name.replaceAll('-', '_')}">@color/${target}</color>`)
  }
  const dim = /\/ ([\d.]+)%\)/.exec(get('overlay').split(', ')[dark ? 1 : 0])
  return `<!-- ${notice} -->
<resources>
${colors.join('\n')}
    <color name="on_tint">@color/accent</color>
    <item name="dialog_dim" type="dimen" format="float">${Number(dim[1]) / 100}</item>
    <bool name="light_chrome">${!dark}</bool>
</resources>
`
}

function kotlin(get, copy) {
  const metrics = ['ui-spacing', 'ui-radius', 'radius-chip', 'radius-card', 'radius-modal', 'radius-paper',
    'h-compact', 'h-control', 'h-primary', 'ui-choice-height', 'fs-11', 'fs-12', 'fs-13', 'fs-control',
    'fs-15', 'fs-17', 'fs-22', 'fs-28']
  const dimensions = metrics.map(name => {
    const value = get(name)
    const match = /^(?:calc\()?([\d.]+)px(?: \* var\(--[\w-]+\))*\)?$/.exec(value)
    if (!match || (!name.startsWith('fs-') && !Number.isInteger(Number(match[1])))) {
      throw Error('Unsupported Android metric --' + name)
    }
    for (const [, scale] of value.matchAll(/var\(--([\w-]+)\)/g)) {
      if (get(scale) !== '1') throw Error('Expected unit scale for --' + scale)
    }
    return '    const val ' + name.toUpperCase().replaceAll('-', '_') + ' = ' + match[1] + (name.startsWith('fs-') ? 'f' : '')
  })
  const labels = Object.entries(copy).map(([name, value]) =>
    '    const val ' + name + ' = ' + JSON.stringify(value).replaceAll('$', '\\$'))
  return `// ${notice}
package com.edzet.remote

// Base dp and sp before device density and accessibility scaling.
internal object EdzetUi {
${dimensions.join('\n')}
}

internal object ChatOptionsCopy {
${labels.join('\n')}
}
`
}

export function androidFiles(css, copy) {
  const get = tokens(css)
  return {
    'res/values/colors.xml': palette(get, false),
    'res/values-night/colors.xml': palette(get, true),
    'java/com/edzet/remote/EdzetUi.kt': kotlin(get, copy),
  }
}

export function syncAndroid(write = false) {
  const outputs = androidFiles(read(resolve(frontend, 'src/app.css')), JSON.parse(read(resolve(frontend, 'src/lib/ui/chatOptions.json'))))
  for (const [file, content] of Object.entries(outputs)) {
    const path = resolve(android, file)
    if (write) writeFileSync(path, content)
    else if (read(path) !== content) throw Error('Edzet Remote UI drift in ' + file + '. Run npm run sync:ui --prefix frontend')
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) syncAndroid(true)

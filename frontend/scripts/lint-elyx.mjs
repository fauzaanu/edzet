import { spawnSync } from 'node:child_process'
import { globSync, lstatSync, readdirSync, readFileSync, realpathSync, statSync } from 'node:fs'
import { isAbsolute, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { crc32, inflateSync } from 'node:zlib'
import ts from 'typescript'
import { elyxCli, syncElyx } from './sync-elyx-ui.mjs'

const root = fileURLToPath(new URL('../../', import.meta.url))

function diagnostics() {
  const result = spawnSync(process.execPath, [elyxCli, 'diagnostics'],
    { cwd: root, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 })
  if (result.error) throw result.error
  if (result.stderr) process.stderr.write(result.stderr)
  let report
  try {
    report = JSON.parse(result.stdout)
  } catch {
    throw Error('Invalid Elyx diagnostics report\n' + result.stdout)
  }
  if (result.status !== 0 || report.summary?.errors !== 0 || report.summary?.warnings !== 0) {
    throw Error('Elyx diagnostics failed\n' + result.stdout)
  }
}

// Elyx meta maps are flat. Keep quoted strings intact so comments, example
// markup in text, and other properties named "code" cannot create links.
function* links(source) {
  const tokens = source.match(/"(?:\\.|[^"\\])*"|\/\/[^\n]*|[\w-]+|[^\s]/g)?.filter(t => !t.startsWith('//')) ?? []
  for (let i = 0; i < tokens.length; i++) {
    if (tokens[i] !== 'meta' || tokens[i + 1] !== ':' || tokens[i + 2] !== '{') continue
    for (i += 3; i < tokens.length && tokens[i] !== '}'; i++) {
      if (['code', 'android'].includes(tokens[i]) && tokens[i + 1] === ':') {
        const value = tokens[i + 2]
        yield [tokens[i], value?.startsWith('"') ? JSON.parse(value) : '']
      }
    }
  }
}

export function checkLinks(repo = root) {
  const errors = []
  for (const file of globSync('design/**/*.elyx', { cwd: repo })) {
    const source = readFileSync(resolve(repo, file), 'utf8')
    for (const [key, link] of links(source)) {
      const path = link.split('#', 1)[0]
      const target = resolve(repo, path)
      if (path && !isAbsolute(path) && !path.split(/[\\/]/).includes('..') &&
          statSync(target, { throwIfNoEntry: false })?.isFile() &&
          realpathSync(target).startsWith(realpathSync(repo) + sep)) continue
      errors.push(file + ' · invalid meta.' + key + ' link ' + JSON.stringify(link))
    }
  }
  if (errors.length) throw Error(errors.join('\n'))
}

export function checkCoverage(repo = root) {
  const file = resolve(repo, 'frontend/src/lib/ui/index.ts')
  const source = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest)
  const controls = new Set(globSync('*.elyx', { cwd: resolve(repo, 'design/controls'), withFileTypes: true })
    .filter(entry => entry.isFile()).map(entry => entry.name))
  let count = 0
  const missing = []
  for (const statement of source.statements) {
    if (!ts.isExportDeclaration(statement) || statement.isTypeOnly ||
        !statement.moduleSpecifier?.text.endsWith('.svelte') || !statement.exportClause ||
        !ts.isNamedExports(statement.exportClause)) continue
    for (const specifier of statement.exportClause.elements) {
      if (specifier.propertyName?.text !== 'default' || specifier.isTypeOnly) continue
      count++
      const name = specifier.name.text + '.elyx'
      if (!controls.has(name)) missing.push(name)
    }
  }
  if (missing.length) throw Error('Missing Elyx controls in design/controls/ · ' + missing.join(', '))
  return count
}

// Check the captured PNGs offline, including the integrity of the pixel data.
function validPng(bytes) {
  if (bytes.subarray(0, 8).toString('hex') !== '89504e470d0a1a0a' ||
      bytes.length < 45 || bytes.readUInt32BE(8) !== 13 || bytes.toString('latin1', 12, 16) !== 'IHDR') return false
  const width = bytes.readUInt32BE(16), height = bytes.readUInt32BE(20)
  const channels = [1, 0, 3, 1, 2, 0, 4][bytes[25]]
  if (!width || !height || !channels || bytes[24] !== 8 || bytes.readUIntBE(26, 3) !== 0) return false
  const stride = 1 + width * channels
  const size = stride * height
  if (size > 80 * 1024 * 1024) return false
  const data = []
  for (let start = 8; start + 12 <= bytes.length;) {
    const end = start + 8 + bytes.readUInt32BE(start)
    if (end + 4 > bytes.length || crc32(bytes.subarray(start + 4, end)) !== bytes.readUInt32BE(end)) return false
    const type = bytes.toString('latin1', start + 4, start + 8)
    if (type === 'IDAT') data.push(bytes.subarray(start + 8, end))
    if (type === 'IEND') {
      if (end !== start + 8 || end + 4 !== bytes.length || !data.length) return false
      try {
        const pixels = inflateSync(Buffer.concat(data), { maxOutputLength: size })
        for (let i = 0; i < pixels.length; i += stride) if (pixels[i] > 4) return false
        return pixels.length === size
      } catch {
        return false
      }
    }
    start = end + 4
  }
  return false
}

export function checkAndroidManifest(repo = root) {
  const directory = resolve(repo, 'frontend/catalog/android')
  const manifest = resolve(directory, 'manifest.json')
  const file = lstatSync(manifest, { throwIfNoEntry: false })
  if (!file) return
  if (!file.isFile() || realpathSync(directory) !== resolve(realpathSync(repo), 'frontend/catalog/android')) {
    throw Error('Expected a local frontend/catalog/android/manifest.json')
  }
  const components = JSON.parse(readFileSync(manifest, 'utf8'))?.components
  if (!Array.isArray(components) || !components.length) throw Error('Invalid Android manifest.json components')
  // Match the catalog's non-recursive Vite glob exactly, even on case-insensitive filesystems.
  const files = new Set(readdirSync(directory, { withFileTypes: true })
    .filter(entry => entry.isFile() && entry.name.endsWith('.png')).map(entry => entry.name))
  for (const component of components) {
    for (const theme of ['light', 'dark']) {
      const name = component?.[theme]
      if (!files.has(name) || !validPng(readFileSync(resolve(directory, name)))) {
        throw Error(`Invalid Android PNG in manifest.json · ${component?.id} · ${theme} · ${JSON.stringify(name)}`)
      }
    }
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  // Older callers still pass --require-coverage. Coverage is now unconditional.
  parseArgs({ options: { 'require-coverage': { type: 'boolean' } } })
  try {
    const count = checkCoverage()
    checkAndroidManifest()
    syncElyx(false)
    diagnostics()
    checkLinks()
    console.log(`Elyx lint · ${count}/${count} controls · tokens and code links verified · 0 errors · 0 warnings`)
  } catch (error) {
    console.error(error.message)
    process.exitCode = 1
  }
}

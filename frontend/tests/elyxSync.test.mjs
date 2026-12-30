import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { checkAndroidManifest, checkCoverage, checkLinks } from '../scripts/lint-elyx.mjs'
import { elyxCli, elyxFiles } from '../scripts/sync-elyx-ui.mjs'

const root = fileURLToPath(new URL('../../', import.meta.url))
const read = path => readFileSync(join(root, path), 'utf8').replaceAll('\r\n', '\n')
const css = read('frontend/src/app.css')
const copy = JSON.parse(read('frontend/src/lib/ui/chatOptions.json'))
const elyx = (command, file) => execFileSync(process.execPath, [elyxCli, command, 'design/tokens/' + file],
  { cwd: root, encoding: 'utf8' })

test('all generated files match the checkout and Elyx normalization', () => {
  const files = elyxFiles(css, copy)
  assert.deepEqual(Object.keys(files).sort(), ['colors.dark', 'colors', 'radius', 'spacing', 'strings', 'typography']
    .map(name => name + '.elyx'))
  for (const [file, content] of Object.entries(files)) {
    assert.equal(content, read('design/tokens/' + file))
    assert.equal(elyx('normalize', file), content)
  }
  const { tokens } = JSON.parse(elyx('tokens', 'strings.elyx'))
  const chatOptions = tokens.filter(t => t.scope[0] === 'chatOptions')
  assert.deepEqual(Object.fromEntries(chatOptions.map(t => [t.name, t.value])), copy)
})

test('colors resolve in both appearances, including aliases and fractional alpha', () => {
  const { tokens } = JSON.parse(elyx('tokens', 'colors.elyx'))
  const names = dark => tokens.filter(t => (t.context.appearance === 'dark') === dark)
    .map(t => t.rootScope[0] + '.' + t.name).sort()
  assert.deepEqual(names(true), names(false))
  assert.ok(names(false).includes('surfaces.frame'))
  for (const suffix of ['Bg', 'Ink', 'Hover']) {
    assert.ok(names(false).includes('controls.railActive' + suffix))
  }
  const files = elyxFiles(css.replace('#ebedf2, #141518', '#f00, #0ff')
    .replace('--accent-fill, #087450', '--accent-fill, #00ff00').replace('--ui-choice-bg: var(--surface)', '--ui-choice-bg: var(--frame)'), copy)
  assert.match(files['colors.elyx'], /frame: rgb\(100%, 0%, 0%\)/)
  assert.match(files['colors.dark.elyx'], /choiceBg: rgb\(0%, 100%, 100%\)/)
  assert.match(files['colors.elyx'], /accentTint: rgb\(0%, 100%, 0%, 10%\)/)
  assert.match(files['colors.elyx'], /hover: rgb\(.*?, 5\.5%\)/)
  assert.throws(() => elyxFiles(css.replace('--glass:', '--missing:'), copy), /Missing Edzet token --glass/)
})

test('dimensions and copy follow the sources', () => {
  const files = elyxFiles(css.replace('--ui-spacing: 8px', '--ui-spacing: 12px')
    .replace('--ui-radius: 8px', '--ui-radius: 10px').replace('calc(13.5px', 'calc(14.5px'), { title: 'A "quote"' })
  assert.match(files['spacing.elyx'], /tight: 6,\n  base: 12,\n  md: 18,\n  section: 24,\n  rowPadding: 12/)
  assert.match(files['radius.elyx'], /popup: 13/)
  assert.match(files['typography.elyx'], /control: 14\.5/)
  assert.ok(files['strings.elyx'].includes('title: "A \\"quote\\""'))
})

// Keep CLI writes isolated while allowing the scripts to resolve PostCSS.
function sandbox(t) {
  const repo = mkdtempSync(join(root, 'frontend/node_modules/.elyx-test-'))
  t.after(() => rmSync(repo, { recursive: true, force: true }))
  return repo
}

test('sync --check fails on missing or edited tokens without writing to them', t => {
  const repo = sandbox(t)
  for (const path of ['scripts/sync-android-ui.mjs', 'scripts/sync-elyx-ui.mjs', 'src/app.css', 'src/lib/ui/chatOptions.json']) {
    const target = join(repo, 'frontend', path)
    mkdirSync(dirname(target), { recursive: true })
    copyFileSync(join(root, 'frontend', path), target)
  }
  const sync = (...args) => spawnSync(process.execPath, ['frontend/scripts/sync-elyx-ui.mjs', ...args],
    { cwd: repo, encoding: 'utf8' })
  const path = join(repo, 'design/tokens/spacing.elyx')
  assert.equal(sync('--check').status, 1)
  assert.equal(sync().status, 0)
  assert.equal(sync('--check').status, 0)
  writeFileSync(path, 'drift')
  const result = sync('--check')
  assert.equal(result.status, 1)
  assert.match(result.stderr, /drift in design\/tokens\/spacing.elyx/)
  assert.equal(readFileSync(path, 'utf8'), 'drift')
  assert.equal(sync().status, 0)
  assert.equal(sync('--check').status, 0)
})

test('link checks scan nested designs and distinguish meta from comments and text', t => {
  const repo = sandbox(t)
  const file = join(repo, 'design/screens/chat/Chat.elyx')
  mkdirSync(dirname(file), { recursive: true })
  writeFileSync(join(repo, 'Chat.svelte'), '')
  writeFileSync(join(repo, 'Chat.kt'), '')
  writeFileSync(file, [
    '// meta: {code: "example.ts"}',
    'screen = frame {meta: {code: "Chat.svelte#Chat", android: "Chat.kt#Chat"},',
    '  doc: "meta: {code: \\"example.ts\\"}", props: {code: "example.ts"}}',
  ].join('\n'))
  checkLinks(repo)
  for (const [key, link] of [['code', 'absent.svelte#View'], ['android', 'absent.kt'], ['code', 'design'], ['code', '../outside']]) {
    writeFileSync(file, 'screen = frame {meta: {' + key + ': "' + link + '"}}')
    assert.throws(() => checkLinks(repo), new RegExp('Chat.elyx .*invalid meta.' + key))
  }
})

test('coverage counts Svelte component exports and ignores helpers and types', t => {
  const repo = sandbox(t)
  const index = join(repo, 'frontend/src/lib/ui/index.ts')
  mkdirSync(dirname(index), { recursive: true })
  writeFileSync(index, "export {default as Modal, useModal} from '../components/Modal.svelte'\nexport type { Tone } from './types'")
  assert.throws(() => checkCoverage(repo), /Modal\.elyx/)
  mkdirSync(join(repo, 'design/controls'), { recursive: true })
  writeFileSync(join(repo, 'design/controls/Modal.elyx'), '')
  assert.equal(checkCoverage(repo), 1)
})

test('lint fails on missing controls by default and accepts the legacy flag', t => {
  const repo = sandbox(t)
  const scripts = join(repo, 'frontend/scripts')
  mkdirSync(scripts, { recursive: true })
  for (const name of ['lint-elyx.mjs', 'sync-elyx-ui.mjs', 'sync-android-ui.mjs']) {
    copyFileSync(join(root, 'frontend/scripts', name), join(scripts, name))
  }
  const index = join(repo, 'frontend/src/lib/ui/index.ts')
  mkdirSync(dirname(index), { recursive: true })
  writeFileSync(index, "export { default as PanelFrame } from './PanelFrame.svelte'")
  for (const flags of [[], ['--require-coverage']]) {
    const result = spawnSync(process.execPath, ['frontend/scripts/lint-elyx.mjs', ...flags],
      { cwd: repo, encoding: 'utf8' })
    assert.equal(result.status, 1)
    assert.match(result.stderr, /Missing Elyx controls .*PanelFrame\.elyx/)
  }
})

test('an optional Android manifest must reference local PNG files for both themes', t => {
  const repo = sandbox(t)
  const directory = join(repo, 'frontend/catalog/android')
  checkAndroidManifest(repo)
  mkdirSync(directory, { recursive: true })
  const write = components => writeFileSync(join(directory, 'manifest.json'), JSON.stringify({ components }))
  const entry = { id: 'Button', light: 'Button-light.png', dark: 'Button-dark.png' }
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64')
  for (const name of [entry.light, entry.dark, 'renamed.jpg', '../outside.png']) {
    writeFileSync(join(directory, name), png)
  }
  write([entry])
  checkAndroidManifest(repo)
  for (const invalid of [null, [], {}, [null]]) {
    write(invalid)
    assert.throws(() => checkAndroidManifest(repo), /manifest\.json/)
  }
  mkdirSync(join(directory, 'directory.png'))
  for (const dark of [undefined, 'missing.png', 'renamed.jpg', 'directory.png', '../outside.png', join(directory, entry.dark)]) {
    write([{ ...entry, dark }])
    assert.throws(() => checkAndroidManifest(repo), /Invalid Android PNG .*Button .*dark/)
  }
  write([entry])
  const corrupt = Buffer.from(png)
  corrupt[45] ^= 1
  for (const bytes of ['fake', png.subarray(0, -1), corrupt]) {
    writeFileSync(join(directory, entry.light), bytes)
    assert.throws(() => checkAndroidManifest(repo), /Invalid Android PNG .*Button .*light/)
  }
})

import { execFileSync } from 'node:child_process'
import { existsSync, globSync, mkdirSync } from 'node:fs'
import { basename, dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { elyxCli } from './sync-elyx-ui.mjs'

const root = fileURLToPath(new URL('../../', import.meta.url))
const inputs = process.argv.slice(2)
const files = inputs.length
  ? inputs.map(path => existsSync(path) ? resolve(path) : resolve(root, path))
  : globSync(['design/screens/*.elyx', 'design/blocks/*.elyx'], { cwd: root }).sort().map(path => resolve(root, path))

if (!files.length) console.log('No Elyx screens or blocks to render.')
for (const file of files) {
  if (!file.endsWith('.elyx')) throw Error('Expected an .elyx file · ' + file)
  const directory = resolve(root, 'agentdocs/_verify_elyx', basename(dirname(file)))
  mkdirSync(directory, { recursive: true })
  for (const appearance of ['light', 'dark']) {
    const output = resolve(directory, basename(file, '.elyx') + '.' + appearance + '.png')
    execFileSync(process.execPath, [
      elyxCli, 'render', file,
      '--context', 'appearance=' + appearance, '--scale', '2', '--max-size', '1600', '--output', output,
    ], { cwd: root, stdio: 'inherit' })
  }
}

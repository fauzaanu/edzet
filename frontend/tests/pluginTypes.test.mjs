// Verifies packages/plugin-types/index.d.ts stays in sync with
// frontend/src/lib/plugins/types.ts and exports the core public interfaces.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const repoRoot = resolve(__dirname, '..', '..')
const syncScript = resolve(repoRoot, 'packages/plugin-types/scripts/sync.mjs')
const dtsPath = resolve(repoRoot, 'packages/plugin-types/index.d.ts')

test('packages/plugin-types/index.d.ts is in sync with types.ts', () => {
  const out = execFileSync(process.execPath, [syncScript, '--check'], { encoding: 'utf8' })
  assert.match(out, /in sync/)
})

test('packages/plugin-types/index.d.ts is standalone and exports key interfaces', () => {
  const dts = readFileSync(dtsPath, 'utf8')
  assert.doesNotMatch(dts, /^\s*import\s+.*from\s+['"]\.\//m, 'index.d.ts must not contain relative imports')

  const requiredExports = [
    'EdzetPluginAPI',
    'PluginModule',
    'PluginPermission',
    'DocumentViewDefinition',
    'FileFormatSpec', 'PluginFileHandle', 'PluginFileEditorContext', 'PluginFileEditorInstance',
    'PluginFileEditorRegistration', 'PluginFileSaveResult',
    'InlineActionDefinition',
    'StatusItemDefinition',
    'ImporterDefinition',
    'PublisherDefinition',
    'BlockRenderer',
    'BlockRendererDefinition',
  ]

  for (const name of requiredExports) {
    assert.match(
      dts,
      new RegExp(`export\\s+(interface|type)\\s+${name}\\b`),
      `expected ${name} to be exported in index.d.ts`,
    )
  }
})

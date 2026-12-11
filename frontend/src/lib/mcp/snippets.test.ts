// @ts-nocheck
// Headless unit tests for MCP setup snippet generation.
// Run with: node --test src/lib/mcp/snippets.test.ts
import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  buildAllClientGuides,
  buildClientGuide,
  escapeTomlString,
  fallbackExecutablePath,
  formatCodexToml,
  formatMcpServersJson,
  formatOpenCodeJson,
  MCP_CLIENTS,
  mcpArgs,
  normalizePlatform,
  quoteForShell,
  resolveExecutablePath,
} from './snippets.ts'

describe('MCP snippet generator', () => {
  it('normalizes platforms and provides sensible fallbacks when executablePath is empty', () => {
    assert.equal(normalizePlatform('darwin'), 'darwin')
    assert.equal(normalizePlatform('Windows'), 'windows')
    assert.equal(normalizePlatform('linux'), 'linux')
    assert.equal(normalizePlatform(''), 'linux')

    assert.equal(resolveExecutablePath('', 'darwin'), '/Applications/Edzet.app/Contents/MacOS/Edzet')
    assert.equal(resolveExecutablePath('   ', 'windows'), 'C:\\Program Files\\Edzet\\Edzet.exe')
    assert.equal(resolveExecutablePath('', 'linux'), 'edzet')
    assert.match(fallbackExecutablePath('darwin'), /Edzet\.app/)
  })

  it('switches args cleanly between search and full catalog modes', () => {
    assert.deepEqual(mcpArgs('search'), ['mcp'])
    assert.deepEqual(mcpArgs('full'), ['mcp', '--full'])
  })

  it('quotes POSIX and Windows paths with spaces safely', () => {
    assert.equal(
      quoteForShell('/Applications/Edzet.app/Contents/MacOS/Edzet', 'darwin'),
      '/Applications/Edzet.app/Contents/MacOS/Edzet',
    )
    assert.equal(
      quoteForShell('/Applications/My Edzet.app/Contents/MacOS/Edzet', 'darwin'),
      '"/Applications/My Edzet.app/Contents/MacOS/Edzet"',
    )
    assert.equal(
      quoteForShell('C:\\Program Files\\Edzet\\Edzet.exe', 'windows'),
      '"C:\\Program Files\\Edzet\\Edzet.exe"',
    )
  })

  it('escapes TOML strings and produces valid JSON for Windows paths', () => {
    const winExe = 'C:\\Program Files\\Edzet\\Edzet.exe'
    assert.equal(escapeTomlString(winExe), 'C:\\\\Program Files\\\\Edzet\\\\Edzet.exe')

    const toml = formatCodexToml(winExe, ['mcp', '--full'])
    assert.match(toml, /\[mcp_servers\.edzet\]/)
    assert.ok(toml.includes('command = "C:\\\\Program Files\\\\Edzet\\\\Edzet.exe"'))
    assert.ok(toml.includes('args = ["mcp", "--full"]'))

    const serversJson = JSON.parse(formatMcpServersJson(winExe, ['mcp']))
    assert.equal(serversJson.mcpServers.edzet.command, winExe)
    assert.deepEqual(serversJson.mcpServers.edzet.args, ['mcp'])

    const openCodeJson = JSON.parse(formatOpenCodeJson(winExe, ['mcp', '--full']))
    assert.deepEqual(openCodeJson.mcp.edzet, {
      type: 'local',
      command: [winExe, 'mcp', '--full'],
      enabled: true,
    })
  })

  it('generates guides for all 7 clients with valid JSON/TOML blocks', () => {
    const guides = buildAllClientGuides({
      executablePath: '/Applications/Edzet.app/Contents/MacOS/Edzet',
      platform: 'darwin',
      catalogMode: 'search',
    })

    assert.deepEqual(Object.keys(guides), MCP_CLIENTS.map(c => c.id))
    assert.equal(MCP_CLIENTS.length, 7)

    for (const client of MCP_CLIENTS) {
      const guide = guides[client.id]
      assert.ok(guide.steps.length > 0)
      assert.ok(guide.blocks.length > 0)
      for (const block of guide.blocks) {
        if (block.language === 'json') {
          assert.doesNotThrow(() => JSON.parse(block.code))
        }
        if (block.language === 'toml') {
          assert.ok(block.code.includes('[mcp_servers.edzet]'))
        }
      }
    }
  })

  it('includes --full across client commands and configs when catalogMode is full', () => {
    const exe = '/Applications/My Edzet.app/Contents/MacOS/Edzet'
    const codex = buildClientGuide('codex', { executablePath: exe, platform: 'darwin', catalogMode: 'full' })
    assert.equal(codex.blocks[0].code, `codex mcp add edzet -- "${exe}" mcp --full`)
    assert.ok(codex.blocks[1].code.includes('args = ["mcp", "--full"]'))

    const claude = buildClientGuide('claude', { executablePath: exe, platform: 'darwin', catalogMode: 'full' })
    assert.equal(claude.blocks[0].code, `claude mcp add --scope user edzet -- "${exe}" mcp --full`)

    const generic = buildClientGuide('generic', { executablePath: exe, platform: 'darwin', catalogMode: 'full' })
    assert.equal(generic.blocks[1].code, `"${exe}" mcp check --full`)
    assert.ok(generic.note?.includes('--full'))
  })
})

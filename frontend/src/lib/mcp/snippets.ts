export type MCPPlatform = 'darwin' | 'linux' | 'windows'
export type MCPCatalogMode = 'search' | 'full'
export type MCPClientId = 'codex' | 'claude' | 'antigravity' | 't3code' | 'opencode' | 'pi' | 'generic'

export interface MCPSnippetBlock {
  id: string
  label: string
  language: 'bash' | 'json' | 'toml'
  code: string
  note?: string
}

export interface MCPClientGuide {
  id: MCPClientId
  label: string
  shortLabel: string
  steps: string[]
  blocks: MCPSnippetBlock[]
  note?: string
}

export interface MCPGuideOptions {
  executablePath: string
  platform: MCPPlatform
  catalogMode: MCPCatalogMode
}

export const MCP_CLIENTS: readonly { id: MCPClientId; label: string; shortLabel: string }[] = [
  { id: 'codex', label: 'Codex', shortLabel: 'Codex' },
  { id: 'claude', label: 'Claude Code', shortLabel: 'Claude' },
  { id: 'antigravity', label: 'Antigravity (agy)', shortLabel: 'Antigravity' },
  { id: 't3code', label: 'T3 Code', shortLabel: 'T3 Code' },
  { id: 'opencode', label: 'OpenCode', shortLabel: 'OpenCode' },
  { id: 'pi', label: 'Pi', shortLabel: 'Pi' },
  { id: 'generic', label: 'Generic', shortLabel: 'Generic' },
] as const

export function normalizePlatform(raw?: string): MCPPlatform {
  const value = (raw ?? '').trim().toLowerCase()
  if (value === 'darwin' || value === 'macos' || value === 'mac') return 'darwin'
  if (value === 'windows' || value === 'win32' || value === 'win') return 'windows'
  return 'linux'
}

export function fallbackExecutablePath(platform: MCPPlatform): string {
  switch (platform) {
    case 'darwin':
      return '/Applications/Edzet.app/Contents/MacOS/Edzet'
    case 'windows':
      return 'C:\\Program Files\\Edzet\\Edzet.exe'
    case 'linux':
      return 'edzet'
  }
}

export function resolveExecutablePath(executablePath: string, platform: MCPPlatform): string {
  const trimmed = executablePath.trim()
  return trimmed || fallbackExecutablePath(platform)
}

export function mcpArgs(catalogMode: MCPCatalogMode): string[] {
  return catalogMode === 'full' ? ['mcp', '--full'] : ['mcp']
}

/** Quotes a command or path for POSIX shells when it contains whitespace or shell metacharacters. */
export function quotePosix(value: string): string {
  if (/^[A-Za-z0-9_./:@%+=,-]+$/.test(value)) return value
  const escaped = value.replace(/([\\"`$])/g, '\\$1')
  return `"${escaped}"`
}

/** Quotes a command or path for Windows cmd/PowerShell when it contains whitespace or special characters. */
export function quoteWindows(value: string): string {
  if (/^[A-Za-z0-9_./:\\-]+$/.test(value)) return value
  const escaped = value.replace(/"/g, '\\"')
  return `"${escaped}"`
}

export function quoteForShell(value: string, platform: MCPPlatform): string {
  return platform === 'windows' ? quoteWindows(value) : quotePosix(value)
}

/** Escapes a string for a TOML basic string ("..."). */
export function escapeTomlString(value: string): string {
  return value
    .replace(/\\/g, '\\\\')
    .replace(/"/g, '\\"')
    .replace(/\u0008/g, '\\b')
    .replace(/\t/g, '\\t')
    .replace(/\n/g, '\\n')
    .replace(/\f/g, '\\f')
    .replace(/\r/g, '\\r')
}

export function formatMcpServersJson(executablePath: string, args: string[]): string {
  return JSON.stringify(
    {
      mcpServers: {
        edzet: {
          command: executablePath,
          args,
        },
      },
    },
    null,
    2,
  )
}

export function formatCodexToml(executablePath: string, args: string[]): string {
  const renderedArgs = args.map(arg => `"${escapeTomlString(arg)}"`).join(', ')
  return [
    '[mcp_servers.edzet]',
    `command = "${escapeTomlString(executablePath)}"`,
    `args = [${renderedArgs}]`,
  ].join('\n')
}

export function formatOpenCodeJson(executablePath: string, args: string[]): string {
  return JSON.stringify(
    {
      $schema: 'https://opencode.ai/config.json',
      mcp: {
        edzet: {
          type: 'local',
          command: [executablePath, ...args],
          enabled: true,
        },
      },
    },
    null,
    2,
  )
}

export function buildClientGuide(client: MCPClientId, options: MCPGuideOptions): MCPClientGuide {
  const exe = resolveExecutablePath(options.executablePath, options.platform)
  const args = mcpArgs(options.catalogMode)
  const quotedExe = quoteForShell(exe, options.platform)
  const argsStr = args.join(' ')
  const mcpServersJson = formatMcpServersJson(exe, args)
  const checkCmd = `${quotedExe} mcp check${options.catalogMode === 'full' ? ' --full' : ''}`

  switch (client) {
    case 'codex':
      return {
        id: 'codex',
        label: 'Codex',
        shortLabel: 'Codex',
        steps: [
          'Register Edzet with the Codex CLI, or add the TOML block to ~/.codex/config.toml.',
          'Run codex mcp list to confirm edzet is registered.',
        ],
        blocks: [
          {
            id: 'codex-cli',
            label: 'Add via CLI',
            language: 'bash',
            code: `codex mcp add edzet -- ${quotedExe} ${argsStr}`,
          },
          {
            id: 'codex-toml',
            label: '~/.codex/config.toml',
            language: 'toml',
            code: formatCodexToml(exe, args),
          },
          {
            id: 'codex-verify',
            label: 'Verify',
            language: 'bash',
            code: 'codex mcp list',
          },
        ],
      }

    case 'claude':
      return {
        id: 'claude',
        label: 'Claude Code',
        shortLabel: 'Claude',
        steps: [
          'Add Edzet globally with the Claude Code CLI, or drop .mcp.json into a project folder.',
          'Run claude mcp list to confirm edzet is connected.',
        ],
        blocks: [
          {
            id: 'claude-cli',
            label: 'Add via CLI (user scope)',
            language: 'bash',
            code: `claude mcp add --scope user edzet -- ${quotedExe} ${argsStr}`,
          },
          {
            id: 'claude-json',
            label: 'Project .mcp.json',
            language: 'json',
            code: mcpServersJson,
          },
          {
            id: 'claude-verify',
            label: 'Verify',
            language: 'bash',
            code: 'claude mcp list',
          },
        ],
      }

    case 'antigravity':
      return {
        id: 'antigravity',
        label: 'Antigravity (agy)',
        shortLabel: 'Antigravity',
        steps: [
          'Open Antigravity MCP configuration (mcp_config.json) from the MCP Servers menu.',
          'Add the edzet server entry under mcpServers and reload MCP servers.',
        ],
        blocks: [
          {
            id: 'antigravity-json',
            label: 'mcp_config.json',
            language: 'json',
            code: mcpServersJson,
          },
        ],
      }

    case 't3code':
      return {
        id: 't3code',
        label: 'T3 Code',
        shortLabel: 'T3 Code',
        steps: [
          'Open Settings → MCP Servers → Add server.',
          `Set Transport to stdio, Name to edzet, Command to ${exe}, and Args to ${argsStr}.`,
          'Or paste the JSON configuration below if importing directly.',
        ],
        blocks: [
          {
            id: 't3code-json',
            label: 'MCP Server JSON',
            language: 'json',
            code: mcpServersJson,
          },
        ],
      }

    case 'opencode':
      return {
        id: 'opencode',
        label: 'OpenCode',
        shortLabel: 'OpenCode',
        steps: [
          'Add the edzet entry to ~/.config/opencode/opencode.json or your project opencode.json.',
          'Restart OpenCode or reload MCP servers so edzet tools appear.',
        ],
        blocks: [
          {
            id: 'opencode-json',
            label: 'opencode.json',
            language: 'json',
            code: formatOpenCodeJson(exe, args),
          },
        ],
      }

    case 'pi':
      return {
        id: 'pi',
        label: 'Pi',
        shortLabel: 'Pi',
        steps: [
          'Add Edzet to ~/.pi/agent/mcp.json, or register it via mcporter.',
          'Start a new Pi session to load Edzet tools.',
        ],
        blocks: [
          {
            id: 'pi-json',
            label: '~/.pi/agent/mcp.json',
            language: 'json',
            code: mcpServersJson,
          },
          {
            id: 'pi-cli',
            label: 'Add via mcporter',
            language: 'bash',
            code: `mcporter config add edzet --stdio ${quoteForShell(`${exe} ${argsStr}`, options.platform)}`,
          },
        ],
      }

    case 'generic':
      return {
        id: 'generic',
        label: 'Generic',
        shortLabel: 'Generic',
        steps: [
          'Add this stdio server entry to any MCP-compatible client configuration.',
          'Run the terminal check command to verify Edzet launches and responds over MCP.',
        ],
        blocks: [
          {
            id: 'generic-json',
            label: 'Standard mcpServers JSON',
            language: 'json',
            code: mcpServersJson,
          },
          {
            id: 'generic-check',
            label: 'Terminal connection check',
            language: 'bash',
            code: checkCmd,
          },
        ],
        note: 'Pass --full if your client prefers every Edzet tool listed up front instead of Search mode (core tools + edzet_search_tools).',
      }
  }
}

export function buildAllClientGuides(options: MCPGuideOptions): Record<MCPClientId, MCPClientGuide> {
  return {
    codex: buildClientGuide('codex', options),
    claude: buildClientGuide('claude', options),
    antigravity: buildClientGuide('antigravity', options),
    t3code: buildClientGuide('t3code', options),
    opencode: buildClientGuide('opencode', options),
    pi: buildClientGuide('pi', options),
    generic: buildClientGuide('generic', options),
  }
}

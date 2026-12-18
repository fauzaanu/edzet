export const DEFAULT_CLOUDFLARE_LOCAL_PORT = 18787
export const MIN_LOCAL_PORT = 1024
export const MAX_LOCAL_PORT = 65535

const MAX_ORIGIN_LENGTH = 512

function hasControlOrWhitespace(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code <= 0x20 || code === 0x7f) return true
  }
  return false
}

function parseAuthorityPort(authority: string): { ok: boolean; port: string } {
  if (!authority || authority.includes('@')) return { ok: false, port: '' }
  let hostPart = authority
  let portPart = ''
  if (authority.startsWith('[')) {
    const endBracket = authority.indexOf(']')
    if (endBracket === -1) return { ok: false, port: '' }
    hostPart = authority.slice(0, endBracket + 1)
    const rest = authority.slice(endBracket + 1)
    if (rest !== '') {
      if (!rest.startsWith(':')) return { ok: false, port: '' }
      portPart = rest.slice(1)
      if (portPart === '') return { ok: false, port: '' }
    }
  } else {
    const colon = authority.indexOf(':')
    if (colon !== -1) {
      if (authority.indexOf(':', colon + 1) !== -1) return { ok: false, port: '' }
      hostPart = authority.slice(0, colon)
      portPart = authority.slice(colon + 1)
      if (portPart === '') return { ok: false, port: '' }
    }
  }
  if (!hostPart) return { ok: false, port: '' }
  if (portPart !== '') {
    if (!/^[0-9]+$/.test(portPart)) return { ok: false, port: '' }
    const num = Number(portPart)
    if (!Number.isInteger(num) || num < 1 || num > 65535) return { ok: false, port: '' }
  }
  return { ok: true, port: portPart }
}

/**
 * Validates a wss:// relay origin with strict parity to Go's transport.ValidRelayURL.
 * Rejects paths (including /a/..), queries, fragments, userinfo, trailing ':', ':0',
 * out-of-range ports, whitespace, and lengths above 512 characters.
 */
export function validRelayUrl(raw: string): boolean {
  if (!raw || raw.length > MAX_ORIGIN_LENGTH || hasControlOrWhitespace(raw)) return false
  if (!raw.startsWith('wss://')) return false
  if (raw.includes('?') || raw.includes('#')) return false

  const rest = raw.slice('wss://'.length)
  if (!rest) return false
  const slash = rest.indexOf('/')
  if (slash !== -1 && slash !== rest.length - 1) return false

  const authority = slash === -1 ? rest : rest.slice(0, slash)
  if (!parseAuthorityPort(authority).ok) return false

  try {
    const url = new URL(raw)
    if (url.protocol !== 'wss:') return false
    if (!url.hostname) return false
    if (url.username || url.password || url.search || url.hash) return false
    if (url.pathname !== '/') return false
    return true
  } catch {
    return false
  }
}

/**
 * Normalizes a Cloudflare Tunnel hostname or origin ("edzet.example.com",
 * "https://edzet.example.com", or "wss://edzet.example.com") to a canonical
 * "wss://<host>" origin, or returns null if invalid.
 */
export function normalizeCloudflareHostname(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > MAX_ORIGIN_LENGTH || hasControlOrWhitespace(trimmed)) return null
  if (trimmed.includes('?') || trimmed.includes('#')) return null

  const lower = trimmed.toLowerCase()
  let candidate: string
  if (lower.startsWith('wss://')) {
    candidate = 'wss://' + trimmed.slice('wss://'.length)
  } else if (lower.startsWith('https://')) {
    candidate = 'wss://' + trimmed.slice('https://'.length)
  } else if (trimmed.includes('://')) {
    return null
  } else {
    candidate = 'wss://' + trimmed
  }

  if (!validRelayUrl(candidate)) return null

  const url = new URL(candidate)
  if (!url.hostname.includes('.')) return null

  const rest = candidate.slice('wss://'.length)
  const slash = rest.indexOf('/')
  const authority = slash === -1 ? rest : rest.slice(0, slash)
  const { port } = parseAuthorityPort(authority)
  const host = url.hostname.toLowerCase()
  return port ? `wss://${host}:${port}` : `wss://${host}`
}

export function validLocalPort(port: number): boolean {
  return Number.isInteger(port) && port >= MIN_LOCAL_PORT && port <= MAX_LOCAL_PORT
}

export function formatEndpointHost(endpoint: string): string {
  if (!endpoint) return ''
  try {
    const url = new URL(endpoint)
    return url.host || endpoint
  } catch {
    return endpoint
  }
}
